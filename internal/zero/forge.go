package zero

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/forge/gitlab"
	"github.com/Breee/z3r0/internal/sandbox/openshell"
	"github.com/Breee/z3r0/internal/workspace"
)

// renewBefore is how long before expiry zero up re-mints the token.
const renewBefore = 12 * time.Hour

// legacyLabel is the token name <sandbox>@<hostname>. It is used only by the
// model proxy's key alias (modelproxy.go), never to revoke a token (ADR 0076).
func legacyLabel(sandbox string) string {
	h, _ := os.Hostname()
	return sandbox + "@" + h
}

// labelSuffix is the part @<hostname>/<machine id> of every token name this
// machine mints. It is for people to read: zero shows such tokens in zero ps
// but never acts on a name by its suffix (ADR 0076).
func labelSuffix() (string, error) {
	id, err := core.MachineID()
	if err != nil {
		return "", err
	}
	h, _ := os.Hostname()
	return "@" + h + "/" + id, nil
}

// label is the exact name recorded with the token of kind ("forge" or "mcp"),
// or "" when none is recorded. zero never guesses a name: Revoke refuses ""
// (ADR 0076 rule 5).
func (s *Sandbox) label(kind string) string {
	return s.read(kind + ".label")
}

// beginMint names a token about to be minted and writes the name into the
// marker forge.minting first, so revokeUnrecorded finds exactly that token
// if zero stops before its id is recorded. The name ends in a random part,
// new for every mint: a name zero did not record cannot be guessed
// (ADR 0076).
func (s *Sandbox) beginMint() (string, error) {
	suffix, err := labelSuffix()
	if err != nil {
		return "", err
	}
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("token name: %w", err)
	}
	name := s.Name + suffix + "/" + hex.EncodeToString(b)
	return name, s.write("forge.minting", name, 0o600)
}

// forgeFor picks the forge of an origin URL: gitlab.com, or any other host
// glab is logged in to. Other hosts have no forge.
func forgeFor(remote string) (core.ForgeHost, string) {
	host, path, ok := gitlab.ParseRemote(strings.TrimSpace(remote))
	if !ok {
		return nil, ""
	}
	if g := (gitlab.Forge{HostName: host}); host == gitlab.Com || g.LoggedIn() == nil {
		return g, path
	}
	return nil, ""
}

// forgeOf is the forge recorded in a sandbox's state dir.
func forgeOf(dir string) core.ForgeHost {
	if readState(dir, "forge") != "gitlab" {
		return nil
	}
	host := readState(dir, "forge.host")
	if host == "" {
		host = gitlab.Com
	}
	return gitlab.Forge{HostName: host}
}

func (s *Sandbox) forge() core.ForgeHost { return forgeOf(s.State) }

// forgePaths are the project paths the token covers (state forge.path, one
// per line).
func (s *Sandbox) forgePaths() []string { return strings.Fields(s.read("forge.path")) }

// dirForge finds the forge and the project path of every directory; a directory
// on no forge has path "". One workspace has one forge host.
func (s *Sandbox) dirForge() (core.ForgeHost, map[string]string, error) {
	var forge core.ForgeHost
	paths := map[string]string{}
	for _, top := range s.Directories {
		origin, _ := core.Sh("git", "-C", top, "remote", "get-url", "origin")
		f, path := forgeFor(origin)
		if f == nil {
			continue
		}
		if forge != nil && f.Host() != forge.Host() {
			return nil, nil, fmt.Errorf("directories are on %s and %s; a workspace has one forge host: move one directory to its own workspace (zero workspace drop NAME PATH, zero workspace create NAME PATH)", forge.Host(), f.Host())
		}
		forge, paths[top] = f, path
	}
	return forge, paths, nil
}

// orderedPaths lists the project paths in directory order.
func (s *Sandbox) orderedPaths(paths map[string]string) []string {
	var out []string
	for _, top := range s.Directories {
		if p := paths[top]; p != "" && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// syncForgePaths records the workspace's project paths and reports whether
// the token must be minted anew for them. The marker forge.stale stays until
// forgeSynced, so a failed mint is retried on the next zero up.
func (s *Sandbox) syncForgePaths() (bool, error) {
	f, byTop, err := s.dirForge()
	if err != nil {
		if s.forge() != nil {
			err = fmt.Errorf("%w; %s", err, s.dropToken())
		}
		return false, err
	}
	paths, old := s.orderedPaths(byTop), s.forgePaths()
	if slices.Equal(paths, old) {
		return core.FileExists(s.path("forge.stale")), nil
	}
	cur := s.forge()
	if cur == nil || len(paths) == 0 || f.Host() != cur.Host() {
		return false, fmt.Errorf("the repositories of %s changed (was %s, now %s); %s; restore the directories and run zero up, or recreate: zero rm && zero up",
			s.Name, pathList(old), pathList(paths), s.dropToken())
	}
	if err := s.write("forge.stale", "1", 0o600); err != nil {
		return false, err
	}
	return true, s.write("forge.path", strings.Join(paths, "\n"), 0o600)
}

// dropToken revokes the token of a sandbox whose workspace no longer fits it
// and says what happened. forge.id goes in every case the forge is known:
// without it zero-cp does not renew the token, and revokes it as an orphan if
// the revoke failed here.
func (s *Sandbox) dropToken() string {
	id := s.read("forge.id")
	if id == "" {
		return "it holds no token"
	}
	f := s.forge()
	if f == nil {
		return "its token " + id + " is not revoked, the forge is not recorded: revoke it on the forge"
	}
	if err := s.pauseForge(); err != nil {
		os.Remove(s.path("forge.id"))
		return fmt.Sprintf("its token could not be revoked (%v), zero-cp tries again", err)
	}
	return "its token is revoked"
}

func pathList(paths []string) string {
	if len(paths) == 0 {
		return "none"
	}
	return strings.Join(paths, ", ")
}

// mcpTools expands a workspace's tool list: "default" stands for the default
// list, duplicates are dropped, a tool without an entry in the forge's table
// is an error. Only GitLab has MCP tools so far.
func mcpTools(list []string) ([]string, error) {
	var out []string
	for _, t := range list {
		names := []string{t}
		if t == "default" {
			names = gitlab.DefaultTools
		} else if gitlab.Tools[t] == nil {
			return nil, fmt.Errorf("unknown tool %q (default or one of: %s)", t, strings.Join(gitlab.DefaultTools, ", "))
		}
		for _, n := range names {
			if !slices.Contains(out, n) {
				out = append(out, n)
			}
		}
	}
	return out, nil
}

// syncTools records the workspace's tool list for token minting and reports
// whether the token must be minted anew for it. Like syncForgePaths it leaves
// forge.stale until forgeSynced.
func (s *Sandbox) syncTools() (bool, error) {
	list := strings.Join(s.Tools, " ")
	if list == s.read("tools") {
		return core.FileExists(s.path("forge.stale")), nil
	}
	if err := s.write("forge.stale", "1", 0o600); err != nil {
		return false, err
	}
	return true, s.write("tools", list, 0o600)
}

// forgeSynced marks the token as minted for the recorded paths and tools.
func (s *Sandbox) forgeSynced() { os.Remove(s.path("forge.stale")) }

func (s *Sandbox) forgeProvider(f core.ForgeHost) string { return s.Name + "-" + f.Name() }

func (s *Sandbox) forgeGrant() bool { return identityOn() && !isVM(s.gw) }

func forgeGrantType(f core.ForgeHost, paths []string) (core.CredentialType, error) {
	allow, _, err := f.Egress(paths)
	if err != nil {
		return core.CredentialType{}, err
	}
	endpoints := []core.GrantEndpoint{{
		Host: gateHost, Port: gatePort,
		Rules: []core.EgressRule{{Method: "GET", Path: "/**"}, {Method: "POST", Path: "/**"}},
	}}
	api := make([]core.EgressRule, 0, len(allow))
	for _, r := range allow {
		if strings.HasPrefix(r.Path, "/api/") {
			api = append(api, r)
		}
	}
	if len(api) > 0 {
		endpoints = append(endpoints, core.GrantEndpoint{Host: f.Host(), Port: 443, Rules: api, EncodedSlash: true})
	}
	h := sha256.New()
	for _, e := range endpoints {
		fmt.Fprintf(h, "%s\n%d\n%v\n", e.Host, e.Port, e.EncodedSlash)
		for _, r := range e.Rules {
			fmt.Fprintf(h, "%s %s %v\n", r.Method, r.Path, r.Query)
		}
	}
	return core.CredentialType{
		ID:                    "zero-" + f.Name() + "-grant-" + hex.EncodeToString(h.Sum(nil)[:8]),
		DisplayName:           "zero " + f.Name() + " token by identity",
		Description:           "Per-sandbox " + f.Name() + " token granted to the sandbox's identity",
		Category:              "source_control",
		Name:                  "access_token",
		CredentialDescription: "token minted for this workspace and granted per request",
		Auth:                  "bearer",
		Header:                "Authorization",
		Binaries:              forgeBinaries,
		Grant: &core.TokenGrant{TokenEndpoint: fmt.Sprintf("http://127.0.0.1:%d/token/forge", gatePort), Audience: tokenAudience,
			Endpoints: endpoints},
	}, nil
}

// setupForge mints a token for origin's forge and stores it as an OpenShell
// provider. It returns the provider name, or "" when origin is on no known forge.
func (s *Sandbox) setupForge(caps []string) (string, error) {
	f, byTop, err := s.dirForge()
	if err != nil {
		return "", err
	}
	if f == nil {
		return "", nil
	}
	paths := s.orderedPaths(byTop)
	if err := f.LoggedIn(); err != nil {
		return "", err
	}
	if admin, err := f.AdminRights(); admin {
		fmt.Fprintln(os.Stderr, "warning: "+f.AdminWarning())
		if err != nil {
			fmt.Fprintln(os.Stderr, "warning: "+err.Error())
		}
	}
	if !s.forgeGrant() {
		if err := importProfile(s.rt(), f); err != nil {
			return "", err
		}
	}
	// A leftover token from a failed create is revoked before minting anew.
	if err := s.revokeForge(); err != nil {
		return "", err
	}
	if err := revokeOrphans(f); err != nil {
		return "", err
	}
	perms, err := f.Permissions(caps, s.tokenTools())
	if err != nil {
		return "", err
	}
	for k, v := range map[string]string{"forge": f.Name(), "forge.host": f.Host()} {
		if err := s.write(k, v, 0o600); err != nil {
			return "", err
		}
	}
	tok, err := s.mint(f, paths, perms)
	if err != nil {
		return "", fmt.Errorf("%s: %w", f.Name(), err)
	}
	if err := s.recordToken(tok.ID, tok.Name); err != nil {
		f.Revoke(tok.ID, tok.Name)
		return "", err
	}
	if err := s.write("forge.path", strings.Join(paths, "\n"), 0o600); err != nil {
		return "", err
	}
	prov := s.forgeProvider(f)
	if s.forgeGrant() {
		if err := s.write(forgeSecret, tok.Secret, 0o600); err != nil {
			return "", err
		}
		gt, err := forgeGrantType(f, paths)
		if err != nil {
			return "", err
		}
		if err := s.rt().ImportCredentialType(gt); err != nil {
			return "", err
		}
		if err := s.rt().BindGrant(prov, gt.ID); err != nil {
			return "", err
		}
		if err := s.write("forge.grant", gt.ID, 0o600); err != nil {
			return "", err
		}
		return prov, nil
	}
	if err := s.rt().BindCredential(prov, f.CredentialType().ID, f.TokenEnv(), tok.Secret); err != nil {
		return "", err
	}
	return prov, nil
}

// forgePolicyFile writes the sandbox policy file with the forge rule.
func (s *Sandbox) forgePolicyFile(base []byte, prov string) error {
	rule, err := forgePolicy(s.forge(), prov, s.forgePaths())
	if err != nil {
		return err
	}
	b, err := openshell.PolicyWith(base, forgeRule, rule)
	if err != nil {
		return err
	}
	return s.write("policy.yaml", string(b), 0o600)
}

// syncForgeRule replaces the forge rule of the running sandbox after the
// workspace's projects changed.
func (s *Sandbox) syncForgeRule() error {
	f := s.forge()
	if f == nil || !core.FileExists(s.path("forge.rule")) {
		return nil
	}
	rule, err := forgePolicy(f, s.forgeProvider(f), s.forgePaths())
	if err != nil {
		return err
	}
	if err := s.rt().SetRule(s.Name, forgeRule, rule); err != nil {
		return fmt.Errorf("forge rule (%w); check: zero doctor, then zero up", err)
	}
	return nil
}

// importProfile imports the forge's profile on the sandbox's own gateway, the
// one BindCredential/BindGrant use. A VM sandbox has its own gateway (#220).
func importProfile(rt core.Runtime, f core.ForgeHost) error {
	if err := rt.ImportCredentialType(f.CredentialType()); err != nil {
		return fmt.Errorf("import %s profile: %w", f.Name(), err)
	}
	return nil
}

// revokeForge revokes the stored token and deletes the provider.
func (s *Sandbox) revokeForge() error {
	f, id := s.forge(), s.read("forge.id")
	if f == nil {
		if id != "" {
			return fmt.Errorf("token %s is recorded but its forge is not (state file forge missing); revoke it on the forge, then delete %s", id, s.path("forge.id"))
		}
		return nil
	}
	if id != "" {
		if err := f.Revoke(id, s.label("forge")); err != nil {
			return fmt.Errorf("revoke %s token %s: %w", f.Name(), id, err)
		}
	}
	if err := s.revokeUnrecorded(f); err != nil {
		return err
	}
	if err := s.rt().UnbindCredential(s.forgeProvider(f)); err != nil {
		return fmt.Errorf("%w (state kept for retry)", err)
	}
	os.Remove(s.path("forge.id"))
	os.Remove(s.path("forge.label"))
	os.Remove(s.path("forge.grant"))
	if err := os.Remove(s.path(forgeSecret)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// mint creates the token. The marker forge.minting stays until its id is
// recorded, so a token of a mint that stopped half way is found by its label.
func (s *Sandbox) mint(f core.ForgeHost, paths, perms []string) (core.MintedToken, error) {
	name, err := s.beginMint()
	if err != nil {
		return core.MintedToken{}, err
	}
	return f.Mint(name, paths, perms)
}

// recordToken writes the token's id and the name it was minted with; every
// revoke of it checks that name (ADR 0075).
func (s *Sandbox) recordToken(id, name string) error {
	if err := s.write("forge.label", name, 0o600); err != nil {
		return err
	}
	if err := s.write("forge.id", id, 0o600); err != nil {
		return err
	}
	return os.Remove(s.path("forge.minting"))
}

// revokeUnrecorded revokes tokens with this sandbox's label after a mint whose
// id was not written (state marker forge.minting).
func (s *Sandbox) revokeUnrecorded(f core.ForgeHost) error {
	if !core.FileExists(s.path("forge.minting")) {
		return nil
	}
	// The marker holds the name of the mint that stopped; an empty one is
	// from before ADR 0075. Its name has no machine id, so it could be a
	// token of another machine: zero leaves it, it expires on its own.
	name := s.read("forge.minting")
	if name == "" {
		return os.Remove(s.path("forge.minting"))
	}
	toks, err := f.Tokens()
	if err != nil {
		return err
	}
	id := s.read("forge.id")
	var stopped []core.Token
	for _, t := range toks {
		if t.Name == name && t.ID != id && t.ID != s.read("mcp.id") {
			stopped = append(stopped, t)
		}
	}
	// The name has a random part: two tokens with it mean the name was not
	// only zero's. Then zero cannot tell which is its own and touches none.
	if len(stopped) > 1 {
		return fmt.Errorf("%d tokens on %s carry the name of a stopped mint (%s), so zero revokes none; revoke them in GitLab under Access tokens, then: rm %s", len(stopped), f.Host(), name, s.path("forge.minting"))
	}
	for _, t := range stopped {
		if err := f.Revoke(t.ID, t.Name); err != nil {
			return fmt.Errorf("revoke %s token %s: %w", f.Name(), t.ID, err)
		}
	}
	return os.Remove(s.path("forge.minting"))
}

// pauseForge revokes the token and keeps the binding: the stopped sandbox
// still refers to it, resumeForge fills it again.
func (s *Sandbox) pauseForge() error {
	f, id := s.forge(), s.read("forge.id")
	if f == nil {
		return nil
	}
	if err := s.revokeUnrecorded(f); err != nil {
		return err
	}
	if id == "" {
		if err := os.Remove(s.path(forgeSecret)); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if err := f.Revoke(id, s.label("forge")); err != nil {
		return fmt.Errorf("revoke %s token %s: %w", f.Name(), id, err)
	}
	if err := os.Remove(s.path(forgeSecret)); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.Remove(s.path("forge.id")); err != nil {
		return err
	}
	os.Remove(s.path("forge.label"))
	return nil
}

// resumeForge mints a token for a paused sandbox. It runs before the sandbox
// starts, so every process sees the new token (no C44).
func (s *Sandbox) resumeForge(caps []string) error {
	f, paths := s.forge(), s.forgePaths()
	if f == nil || s.read("forge.id") != "" {
		return nil
	}
	perms, err := f.Permissions(caps, s.tokenTools())
	if err != nil {
		return err
	}
	tok, err := s.mint(f, paths, perms)
	if err != nil {
		return fmt.Errorf("%s: %w", f.Name(), err)
	}
	if s.forgeGrant() || s.read("forge.grant") != "" {
		if err := s.write(forgeSecret, tok.Secret, 0o600); err != nil {
			f.Revoke(tok.ID, tok.Name)
			return err
		}
		return s.recordToken(tok.ID, tok.Name)
	}
	if err := s.rt().RotateCredential(s.forgeProvider(f), f.TokenEnv(), tok.Secret); err != nil {
		f.Revoke(tok.ID, tok.Name)
		return err
	}
	return s.recordToken(tok.ID, tok.Name)
}

// renewForge re-mints the token of a running sandbox when it expires within
// renewBefore. New processes get the new token; running ones keep the old (C44).
func (s *Sandbox) renewForge(caps []string, force bool) error {
	f, id, paths := s.forge(), s.read("forge.id"), s.forgePaths()
	// The old token keeps the name it was minted with; read it before the
	// new token's name replaces it.
	oldName := s.label("forge")
	// Without a token only zero up (force) mints one; upkeep does not.
	if f == nil || id == "" && !force {
		return nil
	}
	toks, err := f.Tokens()
	if err != nil {
		return err
	}
	for _, t := range toks {
		if !force && t.ID == id && time.Until(t.Expires) > renewBefore {
			return nil
		}
	}
	perms, err := f.Permissions(caps, s.tokenTools())
	if err != nil {
		return err
	}
	tok, err := s.mint(f, paths, perms)
	if err != nil {
		return fmt.Errorf("%s: %w", f.Name(), err)
	}
	if s.forgeGrant() {
		if err := s.write(forgeSecret, tok.Secret, 0o600); err != nil {
			f.Revoke(tok.ID, tok.Name)
			return err
		}
		if err := s.recordToken(tok.ID, tok.Name); err != nil {
			return err
		}
		if id == "" {
			return nil
		}
		if err := f.Revoke(id, oldName); err != nil {
			return fmt.Errorf("revoke old %s token %s: %w", f.Name(), id, err)
		}
		return nil
	}
	probe := "printf %s \"$" + f.TokenEnv() + "\""
	before, err := s.ssh(probe)
	if err != nil {
		f.Revoke(tok.ID, tok.Name)
		return err
	}
	if err := s.rt().RotateCredential(s.forgeProvider(f), f.TokenEnv(), tok.Secret); err != nil {
		f.Revoke(tok.ID, tok.Name)
		return err
	}
	if err := s.recordToken(tok.ID, tok.Name); err != nil {
		return err
	}
	for i := 0; ; i++ {
		if now, err := s.ssh(probe); err == nil && now != before {
			break
		}
		if i == 60 {
			if id == "" {
				return fmt.Errorf("sandbox did not pick up new %s token in 60s; check: zero logs, then zero up", f.Name())
			}
			return fmt.Errorf("sandbox did not pick up new %s token in 60s; old token %s kept; check: zero logs, then zero up", f.Name(), id)
		}
		time.Sleep(time.Second)
	}
	if id == "" {
		return nil
	}
	if err := f.Revoke(id, oldName); err != nil {
		return fmt.Errorf("revoke old %s token %s: %w", f.Name(), id, err)
	}
	return nil
}

// revokeOrphans revokes tokens zero recorded on this machine whose sandbox
// is gone, e.g. deleted outside zero. A token is zero's only by its exact
// recorded name and id (ADR 0076): one that merely looks like zero's is left
// to expire; zero ps shows it.
func revokeOrphans(f core.ForgeHost) error {
	toks, err := f.Tokens()
	if err != nil {
		return err
	}
	for _, t := range toks {
		sb, _, ok := strings.Cut(t.Name, "@")
		if !ok || !workspace.IDRe.MatchString(sb) {
			continue
		}
		dir := filepath.Join(core.StateRoot(), sb)
		if _, err := os.Stat(dir); err != nil {
			continue
		}
		s := &Sandbox{Name: sb, State: dir}
		// A sandbox being created or renewed holds its lock: not an orphan.
		l, err := s.acquireLock()
		if err != nil {
			continue
		}
		rec := s.relayState()
		recorded := (s.read("forge.id") == t.ID && s.label("forge") == t.Name) ||
			(s.read("mcp.id") == t.ID && s.label("mcp") == t.Name) ||
			(rec.ID == t.ID && s.relayLabelOf(rec) == t.Name)
		live := false
		if recorded {
			rt := openshell.For(s.read("gateway"))
			// An unreachable gateway says nothing about the sandbox: keep the token.
			live = rt.Exists(sb) || !rt.Reachable()
		}
		l.release()
		if !recorded || live {
			continue
		}
		if err := f.Revoke(t.ID, t.Name); err != nil {
			return fmt.Errorf("revoke orphan %s token %s (%s): %w", f.Name(), t.ID, t.Name, err)
		}
	}
	return nil
}

// syncForgeBinding switches a running sandbox between a stored forge
// credential and a grant (ADR 0070) when the identity part is toggled.
func (s *Sandbox) syncForgeBinding() error {
	if s.forge() == nil {
		return nil
	}
	if s.forgeGrant() {
		return s.bindForgeGrant()
	}
	if s.read("forge.grant") == "" {
		return nil
	}
	return s.bindForgeStored()
}

func (s *Sandbox) bindForgeGrant() error {
	f := s.forge()
	if f == nil {
		return nil
	}
	if core.FileExists(s.path("forge.rule")) {
		if err := s.rt().SetRule(s.Name, forgeRule, nil); err != nil {
			return err
		}
		os.Remove(s.path("forge.rule"))
	}
	if s.read(forgeSecret) == "" {
		if err := s.renewForge(strings.Fields(s.read("caps")), true); err != nil {
			return err
		}
	}
	gt, err := forgeGrantType(f, s.forgePaths())
	if err != nil {
		return err
	}
	prov := s.forgeProvider(f)
	if s.read("forge.grant") == gt.ID && s.rt().CredentialReady(s.Name, prov) == nil {
		return nil
	}
	s.rt().DetachCredential(s.Name, prov)
	if err := s.rt().ImportCredentialType(gt); err != nil {
		return err
	}
	if err := s.rt().BindGrant(prov, gt.ID); err != nil {
		return err
	}
	if err := s.rt().AttachCredential(s.Name, prov); err != nil {
		return err
	}
	if err := s.write("forge.grant", gt.ID, 0o600); err != nil {
		return err
	}
	if err := s.rt().CredentialReady(s.Name, prov); err != nil {
		return err
	}
	if err := s.forgeDummyEnv(); err != nil {
		return err
	}
	return s.reconfigureRemotes()
}

func (s *Sandbox) bindForgeStored() error {
	f := s.forge()
	tok := s.read(forgeSecret)
	if f == nil || tok == "" {
		return fmt.Errorf("cannot leave identity grant: no forge token in state; recreate: zero rm && zero up")
	}
	prov := s.forgeProvider(f)
	s.rt().DetachCredential(s.Name, prov)
	if err := s.rt().UnbindCredential(prov); err != nil {
		return fmt.Errorf("%w; check: zero doctor, then zero up", err)
	}
	os.Remove(s.path("forge.grant"))
	if err := importProfile(s.rt(), f); err != nil {
		return err
	}
	if err := s.rt().BindCredential(prov, f.CredentialType().ID, f.TokenEnv(), tok); err != nil {
		return err
	}
	if err := s.rt().AttachCredential(s.Name, prov); err != nil {
		return err
	}
	rule, err := forgePolicy(f, prov, s.forgePaths())
	if err != nil {
		return err
	}
	if err := s.rt().SetRule(s.Name, forgeRule, rule); err != nil {
		return err
	}
	if err := s.write("forge.rule", "1", 0o600); err != nil {
		return err
	}
	os.Remove(s.path(forgeSecret))
	if err := s.rt().CredentialReady(s.Name, prov); err != nil {
		return err
	}
	return s.reconfigureRemotes()
}

func (s *Sandbox) forgeDummyEnv() error {
	f := s.forge()
	if f == nil {
		return nil
	}
	line := "export " + f.TokenEnv() + "=" + modelGrantWord
	_, err := s.ssh("grep -qxF " + core.ShellQuote(line) + " \"$HOME/.profile\" 2>/dev/null || echo " + core.ShellQuote(line) + " >> \"$HOME/.profile\"")
	return err
}

func (s *Sandbox) reconfigureRemotes() error {
	_, byTop, err := s.dirForge()
	if err != nil {
		return err
	}
	for _, top := range s.repos() {
		path := byTop[top]
		if path == "" {
			continue
		}
		if _, err := s.ssh("test -d " + core.ShellQuote(sandboxDir(top))); err != nil {
			continue
		}
		if err := s.configureRemote(top, path); err != nil {
			return err
		}
	}
	return nil
}

// configureRemote points origin of the checkout of top at https and makes git
// send the placeholder from the token env; the proxy substitutes the token.
func (s *Sandbox) configureRemote(top, path string) error {
	f := s.forge()
	if f == nil || path == "" {
		return nil
	}
	push, err := s.gateURL(path)
	if err != nil {
		return err
	}
	if s.forgeGrant() {
		script := "cd " + core.ShellQuote(sandboxDir(top)) + " && " +
			"git remote set-url origin " + core.ShellQuote(push) + " && " +
			"git config --unset-all remote.origin.pushurl || true && " +
			"git config --unset-all credential.helper || true"
		for _, k := range []string{"user.name", "user.email"} {
			if v, err := core.Sh("git", "-C", top, "config", k); err == nil && strings.TrimSpace(v) != "" {
				script += " && git config " + k + " " + core.ShellQuote(strings.TrimSpace(v))
			}
		}
		if _, err := s.ssh(script); err != nil {
			return fmt.Errorf("configure %s remote: %w", f.Name(), err)
		}
		return nil
	}
	helper := fmt.Sprintf(`!f() { echo username=%s; echo "password=$%s"; }; f`, f.GitUser(), f.TokenEnv())
	script := "cd " + core.ShellQuote(sandboxDir(top)) + " && " +
		"git remote set-url origin " + core.ShellQuote("https://"+f.Host()+"/"+path+".git") + " && " +
		"git config remote.origin.pushurl " + core.ShellQuote(push) + " && " +
		"git config credential.helper " + core.ShellQuote(helper)
	for _, k := range []string{"user.name", "user.email"} {
		if v, err := core.Sh("git", "-C", top, "config", k); err == nil && strings.TrimSpace(v) != "" {
			script += " && git config " + k + " " + core.ShellQuote(strings.TrimSpace(v))
		}
	}
	if _, err := s.ssh(script); err != nil {
		return fmt.Errorf("configure %s remote: %w", f.Name(), err)
	}
	return nil
}

// tokenTools are the tools whose permissions the sandbox's own token
// carries: none when the tools go through the model proxy, which holds a
// token of its own for them (ADR 0055).
func (s *Sandbox) tokenTools() []string {
	if s.usesProxy() {
		return nil
	}
	return strings.Fields(s.read("tools"))
}

// workspace is the name of the sandbox's workspace, or its ID when the name
// is not known here.
func (s *Sandbox) workspace() string {
	if s.Workspace != "" {
		return s.Workspace
	}
	return s.Name
}

// idOf is the recorded ID of workspace name, "" when it has none yet. Only
// zero's own mapping counts; there is no pre-release name to read (ADR 0077).
func idOf(name string) string {
	ids, _ := workspace.IDs()
	return workspace.Lookup(ids, name)
}
