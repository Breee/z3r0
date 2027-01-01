package zero

import (
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Breee/z3r0/internal/agent/claude"
	"github.com/Breee/z3r0/internal/agent/copilot"
	"github.com/Breee/z3r0/internal/agent/opencode"
	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/guidance/hostfiles"
	"github.com/Breee/z3r0/internal/model/litellm"
)

// copilotEndpoints are added to the sandbox policy on first `zero vscode` use;
// Copilot endpoints only apply to binaries under the VS Code server dir (F05).
var copilotEndpoints = []string{
	"*.githubcopilot.com",
	"api.enterprise.githubcopilot.com",
	"api.github.com",
	"copilot-proxy.githubusercontent.com",
}

// Up creates or reuses the sandbox, clones the repo in on first use, starts
// `opencode serve` and the local forward, and prints the ready line. It
// returns the forward port. The state lock is held only for its duration.
// Up is the sandbox up of the CLI and the editor and agent paths. A test
// replaces the sandbox work (sandboxUp) and keeps the rest of the path real.
func (s *Sandbox) Up(out io.Writer) (int, error) {
	lk, err := s.acquireLock()
	if err != nil {
		return 0, err
	}
	defer lk.release()
	if err := checkRepoCommits(s.repos()); err != nil {
		return 0, err
	}
	if err := s.resolveRuntime(); err != nil {
		return 0, err
	}
	return sandboxUp(s, out)
}

func (s *Sandbox) up(out io.Writer) (int, error) {
	out = stepWriter{p: s.sink(), w: out}
	lap("")
	s.fresh = false
	exists := s.checkSandbox()
	// A new team input, instruction or skill is a question before anything is
	// copied into the stage the sandbox mounts (ADR 0096).
	if err := s.approveInputs(); err != nil {
		return 0, err
	}
	if err := s.syncInputs(out); err != nil {
		return 0, err
	}
	lap("inputs")
	if !exists {
		if err := s.createSandbox(); err != nil {
			return 0, err
		}
	} else if err := s.syncPolicy(out); err != nil {
		return 0, err
	}
	if err := s.syncIdentity(); err != nil {
		return 0, err
	}
	lap("rules, GitLab access")
	if err := s.syncModelHosts(); err != nil {
		return 0, err
	}
	if err := s.syncCopilot(); err != nil {
		return 0, err
	}
	lap("model host rules")
	if err := s.syncMCPRule(); err != nil {
		return 0, err
	}
	lap("mcp relay rule")
	if err := s.connect(); err != nil {
		return 0, err
	}
	lap("ssh config, zero-cp")
	if err := s.checkoutRepos(out); err != nil {
		return 0, err
	}
	lap("checkout")
	if err := s.setupModels(out); err != nil {
		return 0, err
	}
	port, err := s.forward()
	if err != nil {
		return 0, err
	}
	lap("forward")
	if err := s.startWeb(port); err != nil {
		return 0, err
	}
	s.finish(out, port)
	return port, nil
}

// checkSandbox reports whether the sandbox already exists.
func (s *Sandbox) checkSandbox() bool {
	checked := s.step("checking the sandbox")
	exists := s.exists()
	checked(nil)
	return exists
}

// createSandbox makes a fresh sandbox and clears the sandbox-scoped markers.
func (s *Sandbox) createSandbox() error {
	s.fresh = true
	if err := s.create(); err != nil {
		return err
	}
	// Policy markers are sandbox-scoped: a fresh sandbox needs them again.
	os.Remove(s.path("zen.done"))
	os.Remove(s.path("copilot.done"))
	os.Remove(s.path("copilot-auth.done"))
	os.Remove(s.path("copilot-cli.rule"))
	if s.read("models.provider") != "" {
		if err := s.rt().UnbindCredential(s.modelCredential()); err != nil {
			return fmt.Errorf("%w; check: zero doctor, then zero rm && zero up", err)
		}
		os.Remove(s.path("models.provider"))
	}
	return nil
}

// syncPolicy reconciles an existing sandbox with its approved policy.
func (s *Sandbox) syncPolicy(out io.Writer) error {
	pol, err := s.loadPolicy()
	if err != nil {
		return err
	}
	ch, err := s.approvePolicy(pol)
	if err != nil {
		return err
	}
	if err := s.write("caps", strings.Join(pol.Capabilities, " "), 0o600); err != nil {
		return err
	}
	repaths, err := s.syncForgePaths()
	if err != nil {
		return err
	}
	retools, err := s.syncTools()
	if err != nil {
		return err
	}
	rerule := repaths
	if s.rt().Stopped(s.Name) {
		resumes := s.read("forge.id") == ""
		if err := s.resumeForge(pol.Capabilities); err != nil {
			return err
		}
		if resumes {
			s.forgeSynced() // minted for the new paths
			repaths, retools = false, false
		}
		done := s.step("starting the sandbox")
		s.fresh = true
		err := s.rt().Start(s.Name)
		done(err)
		if err != nil {
			return fmt.Errorf("start sandbox: %w", err)
		}
		// Placeholders get a new version on start; the one stored in
		// opencode's credential db is stale.
		os.Remove(s.path("copilot-auth.done"))
	}
	// Rules before token: a failure in between leaves the narrower side.
	if rerule {
		if err := s.syncForgeRule(); err != nil {
			return err
		}
	}
	if len(ch.newHosts) > 0 || ch.goneHosts {
		if err := s.syncProjectPolicy(pol); err != nil {
			return err
		}
	}
	if err := s.syncForgeBinding(); err != nil {
		return err
	}
	revoked := s.forge() != nil && s.read("forge.id") == ""
	if err := s.renewForge(pol.Capabilities, ch.caps || repaths || retools || revoked); err != nil {
		return err
	}
	if repaths || retools {
		s.forgeSynced()
		if f := s.forge(); f != nil {
			tools := ""
			if len(s.Tools) > 0 {
				tools = "; tools: " + strings.Join(s.Tools, ", ")
			}
			fmt.Fprintf(out, "%s access: rotated (%s%s)\n", f.Name(), strings.Join(s.forgePaths(), ", "), tools)
		}
	}
	if s.forge() != nil && !s.forgeGrant() && !core.FileExists(s.path("forge.rule")) {
		fmt.Fprintln(out, "GitLab: this sandbox can reach the whole GitLab host, not only its projects, until: zero rm && zero up")
	}
	if err := s.saveApproved(pol); err != nil {
		return err
	}
	if err := s.syncRelayToken(); err != nil {
		return err
	}
	return s.recordPolicy()
}

// syncModelHosts leaves only the model proxy open when the sandbox uses LiteLLM,
// and applies the zen policy (opencode.ai) only without it. A workspace with
// models: [] under LiteLLM has no models but still has no other model host:
// opencode's own free model must not reach opencode.ai (ADR 0105).
func (s *Sandbox) syncModelHosts() error {
	if s.usesProxy() || s.LiteLLM != "" {
		// Models come through the proxy only: no other model host stays open.
		if core.FileExists(s.path("zen.done")) || core.FileExists(s.path("copilot.done")) {
			if err := s.rt().SetRule(s.Name, "zen", nil); err != nil {
				return err
			}
			if err := s.rt().SetRule(s.Name, "copilot", nil); err != nil {
				return err
			}
			os.Remove(s.path("zen.done"))
			os.Remove(s.path("copilot.done"))
		}
	} else if !core.FileExists(s.path("zen.done")) {
		if err := s.applyZenPolicy(); err != nil {
			return err
		}
		if err := s.write("zen.done", "1", 0o600); err != nil {
			return err
		}
	}
	return nil
}

// syncCopilot takes the Copilot access away where litellm (ADR 0105) is the
// way out: the copilot-cli egress rule when the sandbox uses the proxy, and the
// host Copilot token bound before litellm was set. Both widen access, so a
// failure is an error that names the command to recreate the sandbox.
func (s *Sandbox) syncCopilot() error {
	if s.copilotAllowed() {
		return nil
	}
	// Clearing a rule that is not there is a no-op, so this runs whether or
	// not the marker survived (a lost marker must not leave the rule open).
	if err := s.rt().SetRule(s.Name, copilot.Rule, nil); err != nil {
		return fmt.Errorf("copilot: cannot remove %s from %s (%w); check: zero doctor, then run zero up again", copilot.Rule, s.Name, err)
	}
	os.Remove(s.path("copilot-cli.rule"))
	// The binding is asked for, not read from the marker: a lost marker must
	// not leave the host token bound while up succeeds.
	bound, err := s.rt().CredentialBound(s.copilotProvider())
	if err != nil {
		return fmt.Errorf("copilot: cannot tell whether the host Copilot token is bound to %s (%w); the sandbox is kept: zero doctor, then zero up again", s.Name, err)
	}
	if bound {
		s.rt().DetachCredential(s.Name, s.copilotProvider())
		if err := s.rt().UnbindCredential(s.copilotProvider()); err != nil {
			return fmt.Errorf("copilot: the host Copilot token is still bound to %s (%w); the sandbox is kept: zero rm && zero up", s.Name, err)
		}
	}
	os.Remove(s.path("copilot"))
	return nil
}

// connect writes the SSH config and starts zero-cp when forge is in use.
func (s *Sandbox) connect() error {
	done := s.step("connecting to the sandbox")
	err := s.writeSSHConfig()
	if err == nil && s.read("forge") != "" {
		err = ensureServe()
	}
	done(err)
	return err
}

// checkoutRepos copies the repositories into the sandbox.
func (s *Sandbox) checkoutRepos(out io.Writer) error {
	done := s.step("copying the repositories in")
	err := s.ensureCheckout(out)
	done(err)
	return err
}

// setupModels syncs models and instructions, and imports the Copilot login once.
func (s *Sandbox) setupModels(out io.Writer) error {
	done := s.step("setting up models and instructions")
	models, err := s.syncModels(out)
	lap("models")
	if err == nil {
		err = s.syncGuidance(out, models)
	}
	lap("instructions")
	done(err)
	if err != nil {
		return err
	}
	if s.read("copilot") != "" && s.copilotAllowed() && !core.FileExists(s.path("copilot-auth.done")) {
		if err := s.importCopilotAuth(); err != nil {
			return err
		}
		if err := s.write("copilot-auth.done", "1", 0o600); err != nil {
			return err
		}
	}
	os.Remove(s.path("password")) // left by versions that ran serve with a password
	return nil
}

// forward returns the port of the current forward, starting one if needed.
func (s *Sandbox) forward() (int, error) {
	if f := s.currentForward(); f != nil {
		return f.port, nil
	}
	port, err := s.port()
	if err != nil {
		return 0, err
	}
	if err := s.startForward(port); err != nil {
		return 0, err
	}
	return port, nil
}

// startWeb starts opencode in the sandbox if it is not running and waits until it is ready.
func (s *Sandbox) startWeb(port int) error {
	running, err := s.serveRunning()
	if err != nil {
		return err
	}
	lap("web service running?")
	done := s.step("starting opencode in the sandbox")
	var startErr error
	if !running {
		startErr = s.startServe()
	}
	err = s.waitReady(port, startErr)
	done(err)
	lap("web service ready")
	return err
}

// finish prints the ready line and any access notices.
func (s *Sandbox) finish(out io.Writer, port int) {
	fmt.Fprintf(out, "%s ready: %s dir %s\n", s.Name, link(out, s.url(port)), strings.Join(s.dirs(), " "))
	if s.forge() == nil {
		fmt.Fprintln(out, s.noForgeLine())
	}
	s.finishHints(out)
}

// finishHints prints the model notices of a sandbox at up. A sandbox with the
// external LiteLLM (ADR 0105) has no use for the Copilot login: the Copilot
// hint is for a sandbox that has neither.
func (s *Sandbox) finishHints(out io.Writer) {
	if s.LiteLLM == "" && s.read("copilot") == "" && !s.usesProxy() {
		fmt.Fprintln(out, noModelLine())
	}
}

// create makes the sandbox from the dev image with the embedded filesystem
// policy (ADR 0046: no override by environment).
func (s *Sandbox) create() error {
	if err := s.write("gateway", s.gw, 0o600); err != nil {
		return err
	}
	if !isVM(s.gw) {
		if err := s.write("runtime", s.Runtime, 0o600); err != nil {
			return err
		}
	}
	policy := s.path("policy.yaml")
	if err := os.WriteFile(policy, policyYAML, 0o600); err != nil {
		return fmt.Errorf("write rules file: %w", err)
	}
	pol, err := s.loadPolicy()
	if err != nil {
		return err
	}
	if _, err := s.approvePolicy(pol); err != nil {
		return err
	}
	var creds, env []string
	if err := s.write("caps", strings.Join(pol.Capabilities, " "), 0o600); err != nil {
		return err
	}
	if _, err := s.syncTools(); err != nil {
		return err
	}
	prov, err := s.setupForge(pol.Capabilities)
	if err != nil {
		return err
	}
	s.forgeSynced()
	// The relay token is minted here too, so the first zero up works (ADR 0104).
	if err := s.createRelay(); err != nil {
		return err
	}
	if prov != "" {
		creds = append(creds, prov)
		env = s.forge().Env()
		if s.forgeGrant() {
			env = append(env, s.forge().TokenEnv()+"="+modelGrantWord)
		} else {
			if err := s.forgePolicyFile(policyYAML, prov); err != nil {
				return err
			}
			if err := s.write("forge.rule", "1", 0o600); err != nil {
				return err
			}
		}
	}
	// With the model proxy the sandbox gets no provider login of its own.
	// With litellm set the sandbox never gets the host's Copilot token: its
	// models come from the external LiteLLM only (ADR 0105).
	cp := ""
	if s.copilotAllowed() {
		c, err := s.setupCopilot()
		if err != nil {
			return err
		}
		cp = c
	}
	if cp != "" {
		creds = append(creds, cp)
	}
	// The staging directory is mounted even when it is empty, so input
	// directories can be added later without a new sandbox. The VM driver has
	// no input mount (ADR 0039).
	mount := ""
	if !isVM(s.gw) && core.FileExists(s.stage()) {
		mount = s.stage()
	}
	baseRef, err := s.baseImage()
	if err != nil {
		return err
	}
	done := s.step("creating the sandbox (the first time downloads its base system)")
	err = s.rt().Create(s.Name, baseRef, policy, creds, env, mount, inputMount)
	done(err)
	if err != nil {
		return fmt.Errorf("create sandbox (base system %s): %w; check: zero doctor", baseRef, err)
	}
	if mount != "" {
		if err := s.write("input.mount", mount, 0o600); err != nil {
			return err
		}
	}
	if err := s.applyProjectPolicy(pol); err != nil {
		return err
	}
	if err := s.saveApproved(pol); err != nil {
		return err
	}
	return s.recordPolicy()
}

// applyZenPolicy allows opencode inside the sandbox to reach its API. Runs
// until the zen.done marker exists, so a failed attempt is retried.
func (s *Sandbox) applyZenPolicy() error {
	if err := s.rt().AllowEgress(s.Name, "zen", opencode.Bin, "read-write", []string{"opencode.ai", "models.opencode.ai"}); err != nil {
		return fmt.Errorf("apply opencode rules: %w", err)
	}
	return nil
}

func (s *Sandbox) writeSSHConfig() error {
	conf, err := s.rt().SSHConfig(s.Name)
	if err != nil {
		return fmt.Errorf("ssh config: %w", err)
	}
	return s.write("ssh.conf", conf+"\n", 0o600)
}

// dirs are the checkout paths of all directories inside the sandbox.
func (s *Sandbox) dirs() []string {
	var out []string
	for _, top := range s.Directories {
		out = append(out, sandboxDir(top))
	}
	return out
}

// ensureCheckout clones every directory that is not in the sandbox yet from a
// git bundle (bundles avoid copying a raw .git from the host trust domain).
// A directory removed from the workspace keeps its checkout in the sandbox.
// uncommitted counts changed and untracked files of a host repo; ignored files do not count.
func uncommitted(top string) int {
	out, err := core.Sh("git", "-C", top, "status", "--porcelain")
	if err != nil || out == "" {
		return 0
	}
	return strings.Count(out, "\n") + 1
}

func (s *Sandbox) ensureCheckout(w io.Writer) error {
	var paths map[string]string
	for _, top := range s.repos() {
		dir := sandboxDir(top)
		out, err := s.ssh("if test -d " + core.ShellQuote(dir) + "; then echo yes; else echo no; fi")
		if err != nil {
			return fmt.Errorf("sandbox unreachable: %w", err)
		}
		if out == "yes" {
			continue
		}
		if paths == nil {
			if _, paths, err = s.dirForge(); err != nil {
				return err
			}
		}
		if err := s.checkout(top, dir, paths[top]); err != nil {
			return err
		}
		if n := uncommitted(top); n > 0 {
			fmt.Fprintf(w, "note: %s has %d uncommitted or untracked files; they are not in %s (the sandbox gets commits only)\n", top, n, dir)
		}
	}
	return nil
}

// bundleRepo writes branches, tags and HEAD of a host repo into a bundle.
// Not --all: that would also carry refs/stash, which can hold untracked
// files, and other private refs.
func bundleRepo(top, file string) error {
	if _, err := core.Sh("git", "-C", top, "bundle", "create", file, "--branches", "--tags", "HEAD"); err != nil {
		return fmt.Errorf("git bundle %s: %w", top, err)
	}
	return nil
}

func (s *Sandbox) checkout(top, dir, path string) error {
	bundle := s.path("repo.bundle")
	if err := bundleRepo(top, bundle); err != nil {
		return err
	}
	defer os.Remove(bundle)
	if err := s.rt().Upload(s.Name, bundle, "/tmp/.zero.bundle"); err != nil {
		return fmt.Errorf("upload bundle: %w", err)
	}
	script := "mkdir -p /tmp/zero && git clone -q /tmp/.zero.bundle " + core.ShellQuote(dir) + " && rm -f /tmp/.zero.bundle"
	if _, err := s.ssh(script); err != nil {
		return fmt.Errorf("clone in sandbox: %w", err)
	}
	return s.configureRemote(top, path)
}

func (s *Sandbox) serveRunning() (bool, error) {
	out, err := s.ssh("opencode service status")
	if err != nil {
		return false, fmt.Errorf("sandbox unreachable: %w", err)
	}
	// opencode starts the service by itself on a random port (e.g. on
	// "opencode auth import"); only the forwarded port counts as running.
	return out == fmt.Sprintf("http://127.0.0.1:%d", servePort), nil
}

// startServe starts the opencode background service inside the sandbox on
// the forwarded port. It has no password: browsers get in with a one-time
// pairing link (zero opencode --web). A leftover password-mode serve is stopped first.
func (s *Sandbox) startServe() error {
	_, err := s.ssh("pkill -f '[s]erve --hostname' ; mkdir -p /tmp/zero; cd " + core.ShellQuote(s.Dir) + " || exit 1; " +
		"opencode service set hostname 127.0.0.1 >/dev/null && " +
		"opencode service set port " + fmt.Sprint(servePort) + " >/dev/null && " +
		"{ opencode service stop >/dev/null 2>&1; opencode service start >/dev/null; }")
	return err
}

// waitReady polls the API through the forward until the service answers.
func (s *Sandbox) waitReady(port int, startErr error) error {
	url := s.url(port)
	last := "connection refused"
	for i := 0; i < 30; i++ {
		err := probeServe(port)
		if err == nil {
			return nil
		}
		last = err.Error()
		time.Sleep(time.Second)
	}
	msg := fmt.Sprintf("the opencode web service did not answer at %s (%s)", url, last)
	if startErr != nil {
		msg += fmt.Sprintf("; start: %v", startErr)
	}
	return fmt.Errorf("%s; check: zero logs", msg)
}

var pairLink = regexp.MustCompile(`http://127\.0\.0\.1:\d+/auth/connect/\S+`)

// agentUp is the agent commands' sandbox step. They never create or widen a
// sandbox: the API's up (with its question, default No) runs before them
// (cmd/zero apiUpFirst). It refuses a sandbox that is not up, so a caller that
// skips that step cannot make one here. It returns the forward port.
func (s *Sandbox) agentUp() (int, error) {
	if !s.exists() || s.rt().Stopped(s.Name) {
		return 0, fmt.Errorf("sandbox %s is not up; zero up makes it (with its question)", s.Name)
	}
	if f := s.currentForward(); f != nil {
		return f.port, nil
	}
	return 0, fmt.Errorf("sandbox %s has no forward; run zero up, then the command again", s.Name)
}

// Web is up + the opencode web UI in the browser, opened with a one-time
// pairing link from the sandbox service.
func (s *Sandbox) Web(out io.Writer) error {
	port, err := s.agentUp()
	if err != nil {
		return err
	}
	if err := s.webSession(); err != nil {
		fmt.Fprintf(out, "web: no session prepared (%v); in the browser: Add project, %s\n", err, core.Clean(s.Dir))
	}
	text, err := s.ssh("opencode pair --url " + core.ShellQuote(s.url(port)))
	if err != nil {
		return fmt.Errorf("pairing link: %w", err)
	}
	pair := pairLink.FindString(text)
	if pair == "" {
		return fmt.Errorf("no pairing link in opencode pair output: %s; run zero opencode --web again", text)
	}
	fmt.Fprintf(out, "open (works once, 5 minutes): %s\n", link(out, pair))
	return exec.Command("xdg-open", pair).Run()
}

// webSession makes sure the service has a session in the workspace's first
// directory. The web UI opens on a page that lists sessions, and a pairing link
// cannot name a directory (C56).
func (s *Sandbox) webSession() error {
	list, err := s.ssh("opencode api get " + core.ShellQuote("/api/session?limit=1&directory="+url.QueryEscape(s.Dir)))
	if err != nil {
		return err
	}
	has, err := hasSession(list)
	if err != nil || has {
		return err
	}
	body, _ := json.Marshal(map[string]any{"location": map[string]string{"directory": s.Dir}})
	_, err = s.ssh("opencode api post /api/session --data " + core.ShellQuote(string(body)))
	return err
}

// hasSession reads the answer of the session list.
func hasSession(list string) (bool, error) {
	var r struct {
		Data *[]json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal([]byte(list), &r); err != nil || r.Data == nil {
		return false, fmt.Errorf("session list not readable")
	}
	return len(*r.Data) > 0, nil
}

// Attach is up + the opencode TUI, started inside the sandbox over ssh with
// this terminal (ADR 0048): the host's opencode cannot open a directory that
// exists only in the sandbox (C38).
// NeedTerminal is the check of `zero opencode`, exported so that the command
// can refuse before a workspace is made.
func NeedTerminal() error {
	if !core.IsTerminal(os.Stdin) || !core.IsTerminal(os.Stdout) {
		return fmt.Errorf("zero opencode needs a terminal; without one: zero run PROMPT, or zero opencode --web")
	}
	return nil
}

func (s *Sandbox) Attach(out io.Writer) error {
	if err := NeedTerminal(); err != nil {
		return err
	}
	if _, err := s.agentUp(); err != nil {
		return err
	}
	argv := attachArgv(s)
	return core.Passthrough(argv[0], argv[1:]...)
}

// attachArgv is the ssh command of zero opencode: a terminal over the
// sandbox's own ssh config, in the checkout, running opencode.
func attachArgv(s *Sandbox) []string {
	return []string{"ssh", "-t", "-F", s.path("ssh.conf"), s.Host, "cd " + core.ShellQuote(s.Dir) + " && " + opencodeCmd("")}
}

// opencodeCmd is the sandbox opencode command line. OPENCODE_DISABLE_PROJECT_CONFIG
// stops opencode from loading the checkout's opencode.json and .opencode/ (repo
// config is untrusted: it can start MCP servers, PoC for #153/#297). Verified
// against the pinned opencode 2.2.6: a repo mcp block starts without it, not with it.
func opencodeCmd(args string) string {
	return "OPENCODE_DISABLE_PROJECT_CONFIG=1 exec opencode" + args
}

// copilotHost is the Copilot API, reached only by the Copilot CLI (ADR 0050).
const copilotHost = "api.githubcopilot.com"

// CopilotNeedsTerminal is the check of `zero copilot` without arguments, for
// main to refuse before a workspace is made.
func CopilotNeedsTerminal(args []string) error {
	if len(args) == 0 && (!core.IsTerminal(os.Stdin) || !core.IsTerminal(os.Stdout)) {
		return fmt.Errorf("zero copilot needs a terminal; without one: zero copilot -p PROMPT")
	}
	return nil
}

// Copilot is up + the GitHub Copilot CLI inside the sandbox over ssh
// (ADR 0050). It uses the Copilot login zero brought in at create: the
// sandbox holds a placeholder, the token is put in outside of it. Arguments
// go to the tool; without arguments it needs a terminal.
func (s *Sandbox) Copilot(out io.Writer, args []string) error {
	tty := core.IsTerminal(os.Stdin) && core.IsTerminal(os.Stdout)
	if err := CopilotNeedsTerminal(args); err != nil {
		return err
	}
	proxy := s.usesProxy()
	if proxy {
		args = s.withModel(args)
	}
	if proxy && !core.HasModelArg(args) {
		return fmt.Errorf("zero copilot in this workspace needs a model: zero copilot --model MODEL ..., or model: for the workspace in zero's config (models of the workspace: %s)", strings.Join(s.Models, ", "))
	}
	if _, err := s.agentUp(); err != nil {
		return err
	}
	if !proxy && s.read("copilot") == "" {
		return fmt.Errorf("%s", noModelLine())
	}
	if _, err := s.ssh("test -x " + copilot.Bin); err != nil {
		return fmt.Errorf("the base system of %s has no Copilot CLI; recreate it: zero rm && zero up", s.Name)
	}
	if proxy {
		// The models rule of the sandbox names the binary (PoC 23).
		root, err := s.modelRelayRoot()
		if err != nil {
			return err
		}
		ssh := []string{"-F", s.path("ssh.conf"), s.Host, copilot.ProxyScript(s.Dir, root+"/v1", litellm.KeyEnv, args)}
		if tty {
			ssh = append([]string{"-t"}, ssh...)
		}
		return core.Passthrough("ssh", ssh...)
	}
	if !core.FileExists(s.path("copilot-cli.rule")) {
		if err := s.rt().AllowEgress(s.Name, copilot.Rule, copilot.Bin, "read-write", []string{copilotHost}); err != nil {
			return fmt.Errorf("%w; check: zero doctor, then run zero copilot again", err)
		}
		if err := s.write("copilot-cli.rule", copilotHost, 0o600); err != nil {
			return err
		}
		fmt.Fprintf(out, "copilot: %s may reach %s\n", copilot.Bin, copilotHost)
	}
	ssh := []string{"-F", s.path("ssh.conf"), s.Host, copilot.Script(s.Dir, args)}
	if tty {
		ssh = append([]string{"-t"}, ssh...)
	}
	return core.Passthrough("ssh", ssh...)
}

// ClaudeNeedsTerminal is the check of `zero claude` without arguments, for
// main to refuse before a workspace is made.
func ClaudeNeedsTerminal(args []string) error {
	if len(args) == 0 && (!core.IsTerminal(os.Stdin) || !core.IsTerminal(os.Stdout)) {
		return fmt.Errorf("zero claude needs a terminal; without one: zero claude --model MODEL -p PROMPT")
	}
	return nil
}

// withModel puts the workspace's default model in front of the arguments
// when they name none (ADR 0054).
func (s *Sandbox) withModel(args []string) []string {
	if s.Model == "" || core.HasModelArg(args) {
		return args
	}
	return append([]string{"--model", s.Model}, args...)
}

// Claude is up + Claude Code inside the sandbox over ssh (ADR 0052). It
// talks to the model proxy only, so the workspace has to use the proxy.
// Arguments go to the tool; without arguments it needs a terminal.
func (s *Sandbox) Claude(out io.Writer, args []string) error {
	if err := ClaudeNeedsTerminal(args); err != nil {
		return err
	}
	if !s.usesProxy() {
		return fmt.Errorf("zero claude needs the AI model service: set litellm (zero config set --global litellm URL) and models for this workspace")
	}
	args = s.withModel(args)
	if !core.HasModelArg(args) {
		return fmt.Errorf("zero claude needs a model: zero claude --model MODEL ..., or model: for the workspace in zero's config (models of the workspace: %s)", strings.Join(s.Models, ", "))
	}
	if _, err := s.agentUp(); err != nil {
		return err
	}
	if _, err := s.ssh("test -x " + claude.Bin); err != nil {
		return fmt.Errorf("the base system of %s has no Claude Code; recreate it: zero rm && zero up", s.Name)
	}
	root, err := s.modelRelayRoot()
	if err != nil {
		return err
	}
	ssh := []string{"-F", s.path("ssh.conf"), s.Host, claude.Script(s.Dir, root, litellm.KeyEnv, args)}
	if core.IsTerminal(os.Stdin) && core.IsTerminal(os.Stdout) {
		ssh = append([]string{"-t"}, ssh...)
	}
	return core.Passthrough("ssh", ssh...)
}

// Run is up (silent) + a one-shot opencode run inside the sandbox.
func (s *Sandbox) Run(out io.Writer, prompt []string) error {
	if s.Model == "" && s.LiteLLM != "" {
		// Without a model zero names, opencode runs its own default, a free model
		// of opencode.ai, which is not the model proxy's (ADR 0105). Refuse here.
		return fmt.Errorf("zero run: workspace %q has no model (models: [] or none listed); set models: and model: for it in zero's config", s.Workspace)
	}
	if _, err := s.agentUp(); err != nil {
		return err
	}
	script := "cd " + core.ShellQuote(s.Dir) + " && " + opencodeCmd(" run --")
	for _, p := range prompt {
		script += " " + core.ShellQuote(p)
	}
	return core.Passthrough("ssh", "-F", s.path("ssh.conf"), s.Host, script)
}

// noForgeLine says the sign-in state of the workspace's forge. The GitLab
// sign-in is named only for a GitLab folder. A folder on another host (GitHub)
// is not a forge zero pushes to, so the line says that, not "GitLab sign-in: none"
// (#402, item 9). The directories come from the state, not from the cwd.
func (s *Sandbox) noForgeLine() string {
	for _, d := range s.Directories {
		origin, _ := core.Sh("git", "-C", d, "remote", "get-url", "origin")
		if f, _ := forgeFor(origin); f != nil {
			return noForge
		}
	}
	return "no GitLab folder in this workspace: the agent has no push access here (zero pushes to GitLab only)"
}

// noForge is the line for a workspace whose repositories are on no GitLab
// host: there is no access and no push gate.
const noForge = "GitLab sign-in: none, the agent cannot push; sign in first: zero auth login --hostname HOST, then: zero rm && zero up"

// errNoSandbox is the error of a command that needs an existing sandbox.
func (s *Sandbox) errNoSandbox() error {
	return fmt.Errorf("sandbox %s does not exist; start it: zero up", s.Name)
}

// Status is what zero workspace inspect says: the sandbox, its forward, access, rules and
// services, one line each. The CLI prints the lines; the API answers them.
func (s *Sandbox) Status() []string {
	var out []string
	add := func(format string, a ...any) { out = append(out, fmt.Sprintf(format, a...)) }
	up := s.exists()
	if up && s.rt().Stopped(s.Name) {
		add("sandbox %s: paused (zero up continues)", s.Name)
		return out
	}
	if up {
		add("sandbox %s: up", s.Name)
	} else {
		add("sandbox %s: none", s.Name)
		add("next: zero up")
		return out
	}
	if f := s.currentForward(); f != nil {
		add("forward: %s", s.url(f.port))
	} else {
		add("forward: off")
	}
	if f := s.forge(); f != nil && s.read("forge.id") != "" {
		add("%s access: %s; rules: %s", f.Name(), strings.Join(s.forgePaths(), ", "), strings.Join(strings.Fields(s.read("caps")), ", "))
		if t := strings.Fields(s.read("tools")); len(t) > 0 {
			add("%s tools: %s", f.Name(), strings.Join(t, ", "))
		}
	} else if f != nil {
		add("%s access: none; zero up makes a new one", f.Name())
	} else {
		add("%s", s.noForgeLine())
	}
	if len(s.Instructions) > 0 {
		add("instructions: %s", hostfiles.BaseNames(s.Instructions))
	}
	if len(s.Skills) > 0 {
		add("skills: %s", hostfiles.BaseNames(s.Skills))
	}
	if s.usesProxy() {
		if s.Model != "" {
			add("model: %s (default; --model wins, and for opencode a repository's opencode.json)", s.Model)
		}
		add("copilot: %s may reach the AI model service only (zero copilot --model MODEL, or the workspace's model)", copilot.Bin)
		add("claude: %s may reach the AI model service only (zero claude --model MODEL, or the workspace's model)", claude.Bin)
	} else if core.FileExists(s.path("copilot-cli.rule")) {
		add("copilot: %s may reach %s", copilot.Bin, copilotHost)
	}
	if s.read("gate.key") != "" {
		if gateUp() {
			add("push gate: on (refs/heads/zero/<topic>: create a new branch per merge request, update only the ones this workspace created)")
		} else {
			add("push gate: off (zero-cp not running; pushes fail until the next zero up)")
		}
	}
	if up {
		running, err := s.serveRunning()
		switch {
		case err != nil:
			add("web service: does not answer; check: zero logs")
		case running:
			add("web service: running")
		default:
			add("web service: stopped")
		}
	}
	return out
}

// Pause closes the forward, stops the sandbox and revokes its forge token.
// Files stay; `zero up` starts it again with a new token.
func (s *Sandbox) Pause(out io.Writer) error {
	lk, err := s.acquireLock()
	if err != nil {
		return err
	}
	defer lk.release()
	if !s.exists() {
		return s.errNoSandbox()
	}
	if isVM(s.gw) {
		// The VM driver loses /tmp, and with it the checkout, on stop (C50).
		return fmt.Errorf("pause is not supported with --vm: the checkout would be lost; zero rm removes the sandbox")
	}
	// Each phase is one step line, so the screen can show it while it runs.
	done := s.step("closing the forward")
	err = s.stopForward(io.Discard)
	done(err)
	if err != nil {
		return err
	}
	// The tool token and the model key go first: with the forge or the proxy
	// down the pause stops here and neither outlives a stopped sandbox.
	done = s.step("revoking the tool token")
	err = s.revokeMCP()
	done(err)
	if err != nil {
		return err
	}
	done = s.step("revoking the relay token")
	err = s.revokeRelayToken()
	done(err)
	if err != nil {
		return err
	}
	done = s.step("revoking the model key")
	err = s.revokeModelKey()
	done(err)
	if err != nil {
		return err
	}
	done = s.step("dropping the identity")
	err = s.dropIdentity()
	done(err)
	if err != nil {
		return err
	}
	if !s.rt().Stopped(s.Name) {
		done = s.step("stopping the sandbox")
		err = s.rt().Stop(s.Name)
		done(err)
		if err != nil {
			return fmt.Errorf("stop sandbox: %w", err)
		}
	}
	done = s.step("pausing the forge")
	err = s.pauseForge()
	done(err)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "paused %s\n", s.Name)
	return nil
}

// Rm stops the forward and deletes the sandbox, after it printed what only
// the sandbox holds and the user answers y (yes skips that; the default is No). If the delete fails the state
// dir is kept so the command can be retried.
func (s *Sandbox) Rm(out io.Writer, yes bool) error {
	lk, err := s.acquireLock()
	if err != nil {
		return err
	}
	defer lk.release()
	if !yes {
		fmt.Fprintf(out, "unpushed: %s\n", s.unpushed())
		if err := confirmRemove(s.workspace()); err != nil {
			return err
		}
	}
	if err := s.stopForward(io.Discard); err != nil {
		return err
	}
	if s.exists() {
		if err := s.rt().Delete(s.Name); err != nil {
			if strings.Contains(err.Error(), "driver operation is still pending") {
				return fmt.Errorf("delete sandbox: the sandbox service was stopped while it worked on %s and OpenShell keeps it locked (caveat C62, NVIDIA/OpenShell#4409); state kept; check: zero doctor: %w", s.Name, err)
			}
			return fmt.Errorf("delete sandbox (state kept for retry): %w", err)
		}
	}
	if err := s.dropIdentity(); err != nil {
		return fmt.Errorf("%w (state kept for retry)", err)
	}
	// The host token is unbound whether or not the marker survived: the runtime
	// is asked. A binding that is still there and cannot be deleted stops rm.
	bound, err := s.rt().CredentialBound(s.copilotProvider())
	if err != nil {
		return fmt.Errorf("%w (state kept for retry)", err)
	}
	if bound {
		if err := s.rt().UnbindCredential(s.copilotProvider()); err != nil {
			return fmt.Errorf("%w (state kept for retry; check: zero doctor, then zero rm again)", err)
		}
	}
	os.Remove(s.path("copilot"))
	// The binding holds the only copy of the model key. Once it is gone the
	// key cannot be used, also when the proxy is down and cannot delete it.
	// It goes before the forge is asked, so a forge that is down leaves no
	// usable key behind.
	if err := s.dropModelProvider(); err != nil {
		return fmt.Errorf("%w (state kept for retry)", err)
	}
	if err := s.revokeMCP(); err != nil {
		return fmt.Errorf("%w (state kept for retry)", err)
	}
	if err := s.revokeRelayToken(); err != nil {
		return fmt.Errorf("%w (state kept for retry)", err)
	}
	if err := s.revokeForge(); err != nil {
		return fmt.Errorf("%w (state kept for retry)", err)
	}
	if err := s.revokeModelKey(); err != nil {
		return fmt.Errorf("%w (state kept for retry)", err)
	}
	if err := os.RemoveAll(s.stage()); err != nil {
		return fmt.Errorf("remove input copy: %w", err)
	}
	if err := os.RemoveAll(s.State); err != nil {
		return fmt.Errorf("remove state: %w", err)
	}
	fmt.Fprintf(out, "removed sandbox %s\n", s.Name)
	return nil
}

// Code is up + VS Code Remote-SSH on the same sandbox (Copilot runs inside).
func (s *Sandbox) Code(out io.Writer) error {
	if _, err := s.agentUp(); err != nil {
		return err
	}
	if s.usesProxy() || s.LiteLLM != "" {
		fmt.Fprintln(out, "models: this workspace uses the AI model service; Copilot inside VS Code has no sign-in and no way out here")
	} else if !core.FileExists(s.path("copilot.done")) {
		if err := s.rt().AllowEgress(s.Name, "copilot", "/go/.vscode-server/**", "read-write", copilotEndpoints); err != nil {
			return fmt.Errorf("Copilot rules: %w", err)
		}
		if err := s.write("copilot.done", "1", 0o600); err != nil {
			return err
		}
	}
	if err := s.ensureHostSSHConfig(); err != nil {
		return err
	}
	remote := "vscode-remote://ssh-remote+" + s.Host
	if len(s.Directories) == 1 {
		return core.Passthrough("code", "--folder-uri", remote+sandboxDir(s.Directories[0]))
	}
	// Several directories open as a multi-root workspace (spec F11).
	type folder struct {
		Path string `json:"path"`
	}
	var ws struct {
		Folders []folder `json:"folders"`
	}
	for _, d := range s.dirs() {
		ws.Folders = append(ws.Folders, folder{d})
	}
	b, _ := json.Marshal(ws)
	const file = "/tmp/zero/zero.code-workspace"
	if _, err := s.ssh("printf '%s' " + core.ShellQuote(string(b)) + " > " + file); err != nil {
		return fmt.Errorf("write %s: %w", file, err)
	}
	return core.Passthrough("code", "--file-uri", remote+file)
}

// ensureHostSSHConfig puts our Host entry into the openshell ssh_config the
// same way `sandbox connect --editor vscode` writes it (connect itself opens
// a second window that races, so we write the entry directly). An entry of
// the same host is replaced: it may name another sandbox service or an
// older openshell.
func (s *Sandbox) ensureHostSSHConfig() error {
	cfg := filepath.Join(os.Getenv("HOME"), ".config", "openshell", "ssh_config")
	conf, err := os.ReadFile(s.path("ssh.conf"))
	if err != nil {
		return err
	}
	old, _ := os.ReadFile(cfg)
	out := hostSSHConfig(string(old), s.Host, string(conf))
	if out == string(old) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(cfg), 0o700); err != nil {
		return err
	}
	return os.WriteFile(cfg, []byte(out), 0o600)
}

// hostSSHConfig returns old without the entries matching host, with conf at the end.
func hostSSHConfig(old, host, conf string) string {
	var keep []string
	skip := false
	for _, line := range strings.Split(strings.TrimRight(old, "\n"), "\n") {
		if f := strings.Fields(line); len(f) > 0 {
			switch strings.ToLower(f[0]) {
			case "host":
				skip = slices.Contains(f[1:], host)
			case "match":
				skip = false
			}
		}
		if !skip && !(line == "" && len(keep) == 0) {
			keep = append(keep, line)
		}
	}
	out := strings.Join(keep, "\n")
	if out != "" {
		out += "\n"
	}
	return out + strings.TrimRight(conf, "\n") + "\n"
}

// logLines is the web service log as lines, the last 200 are what the API
// pages through (the cursor is the count of lines seen).
func (s *Sandbox) logLines() ([]string, error) {
	if !s.exists() {
		return nil, s.errNoSandbox()
	}
	text, err := s.ssh("if test -f ~/.local/share/opencode/log/opencode.log; then cat ~/.local/share/opencode/log/opencode.log; " +
		"else echo 'no web service log (service not started; start it: zero up)'; fi")
	if err != nil {
		return nil, err
	}
	return strings.Split(strings.TrimRight(text, "\n"), "\n"), nil
}

// approveInputs asks about the team-sourced host paths of an existing sandbox
// (directories, instructions, skills) before syncInputs copies them: the
// policy question runs first, and syncPolicy later finds it answered.
var approveInputsHook func()

func (s *Sandbox) approveInputs() error {
	if approveInputsHook != nil {
		approveInputsHook()
	}
	pol, err := s.loadPolicy()
	if err != nil {
		return err
	}
	_, err = s.approvePolicy(pol)
	return err
}
