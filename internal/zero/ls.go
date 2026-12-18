package zero

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/policy"
	"github.com/Breee/z3r0/internal/sandbox/openshell"
	"github.com/Breee/z3r0/internal/workspace"
)

// wsRow is one workspace with its live state.
type wsRow struct {
	Name, Status, Runtime, Token, Policy string
	Directories                          int
	Current                              bool // remembered choice for this directory (legacy field name)
}

// overview is the live state behind `zero ls` and `zero switch`.
type overview struct {
	c          *workspace.Config
	rows       []wsRow
	tokens     map[string][]core.Token
	liveTokens map[string]bool
	sandboxes  map[string][]string
	reachable  map[string]bool // gateway -> sandbox service answered, learned while listing
	dirs       []string
	warn       []string
	forges     map[string]core.ForgeHost
}

func loadOverview() (*overview, error) {
	c, err := loadConfig()
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(c.Workspaces))
	for n := range c.Workspaces {
		names = append(names, n)
	}
	sort.Strings(names)

	// Forges in use: recorded in a state dir, or the remote of a directory.
	forges := map[string]core.ForgeHost{}
	dirs := workspace.StateDirs(core.StateRoot())
	for _, d := range dirs {
		if f := forgeOf(d); f != nil {
			forges[f.Name()+"@"+f.Host()] = f
		}
	}
	for _, n := range names {
		if f, _, err := (&Sandbox{Directories: c.Workspaces[n].Directories}).dirForge(); err == nil && f != nil {
			forges[f.Name()+"@"+f.Host()] = f
		}
	}
	// The forges are asked while the gateways are: they take the longest.
	type listed struct {
		toks []core.Token
		err  error
	}
	asked := map[string]chan listed{}
	for k, f := range forges {
		ch := make(chan listed, 1)
		asked[k] = ch
		go func() {
			toks, err := f.Tokens()
			ch <- listed{toks, err}
		}()
	}
	var warn []string
	if len(installedRuntimes()) == 0 {
		warn = append(warn, "no container tool is set up; run: sudo zero install")
	}

	// Sandboxes per gateway, every installed runtime plus the VM gateway.
	// The reachability answers are kept for the top block of the screen.
	sandboxes := map[string][]string{}
	reachable := map[string]bool{}
	for _, gw := range installedGateways() {
		rt := openshell.For(gw)
		reachable[gw] = rt.Reachable()
		if !reachable[gw] {
			if gw == primaryGateway() {
				warn = append(warn, "sandbox service does not answer: sandbox status unknown; check: zero doctor")
			}
			continue
		}
		l, err := rt.List()
		if err != nil {
			warn = append(warn, err.Error())
			continue
		}
		sandboxes[gw] = l
	}

	tokens := map[string][]core.Token{}
	for _, k := range slices.Sorted(mapKeys(asked)) {
		l := <-asked[k]
		if l.err != nil {
			warn = append(warn, fmt.Sprintf("%s sign-in not checked: %v; check: zero doctor", k, l.err))
			continue
		}
		tokens[k] = l.toks
	}

	cwd, _ := os.Getwd()
	if p, err := core.RealPath(cwd); err == nil {
		cwd = p
	}
	if top := gitTop(); top != "" {
		cwd = top
	}
	here := c.At(cwd)
	choice, err := workspace.DirectoryChoice(cwd)
	if err != nil {
		return nil, err
	}
	var rows []wsRow
	liveTokens := map[string]bool{}
	for _, n := range names {
		sb := c.IDs[n]
		dir := ""
		if sb != "" {
			dir = filepath.Join(core.StateRoot(), sb)
		}
		gw := openshell.GatewayName(readState(dir, "gateway"))
		runtime := readState(dir, "runtime")
		if runtime == "" {
			runtime = c.Workspaces[n].Runtime
		}
		if isVM(gw) {
			runtime = "" // a MicroVM sandbox has no container runtime
		}
		status := sandboxStatus(sb, dir, gw, sandboxes)
		if status == "running" {
			if openshell.For(gw).Stopped(sb) {
				status = "paused"
			}
		}
		token := "-"
		if f := forgeOf(dir); f != nil {
			token = f.Name() + " none"
			k := f.Name() + "@" + f.Host()
			if _, ok := tokens[k]; !ok {
				token = f.Name() + " no answer"
			}
			for _, t := range tokens[k] {
				if t.ID == readState(dir, "forge.id") {
					token = f.Name() + " " + until(t.Expires)
					liveTokens[k+"/"+t.ID] = true
				}
			}
		}
		policy := "-"
		if core.FileExists(filepath.Join(dir, "policy.sha")) {
			policy = sandboxOf(c, n).policyState()
		}
		rows = append(rows, wsRow{Name: n, Status: status, Runtime: runtime, Token: token, Policy: policy,
			Directories: len(c.Workspaces[n].Directories), Current: n == choice && slices.Contains(here, n)})
	}
	return &overview{c: c, rows: rows, tokens: tokens, liveTokens: liveTokens, sandboxes: sandboxes, reachable: reachable, dirs: dirs, warn: warn, forges: forges}, nil
}

// sandboxStatus reads the gateway's sandbox list. A gateway that did not
// answer is unknown only where state was written: a workspace with no sandbox
// has none.
func sandboxStatus(sb, dir, gw string, sandboxes map[string][]string) string {
	l, ok := sandboxes[gw]
	if !ok {
		if core.FileExists(dir) {
			return "unknown"
		}
		return "none"
	}
	if slices.Contains(l, sb) {
		return "running"
	}
	return "none"
}

// policyState compares the policy in the workspace's directories with the one
// the sandbox runs with: "ok", or "changed" until the next zero up applies it
// (also when the policy cannot be read; zero up says why).
func (s *Sandbox) policyState() string {
	p, err := s.loadPolicy()
	if err != nil {
		return "changed"
	}
	old := &policy.Policy{Capabilities: policy.DefaultCaps}
	if b, err := os.ReadFile(s.path("policy.approved")); err == nil {
		if old, err = policy.Parse(b); err != nil {
			return "changed"
		}
	}
	same := func(a, b []string) bool {
		return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
	}
	if same(old.Capabilities, p.Capabilities) && same(old.Network.Allow, p.Network.Allow) {
		return "ok"
	}
	return "changed"
}

// lsLegend explains the table; it goes to stderr, the rows stay as they are
// for scripts. One short line per column: a single 350-character line is not
// readable in a terminal.
const lsLegend = `legend: * marks the directory's remembered workspace
  STATUS: running, paused, none (no sandbox), unknown (sandbox service did not answer; check: zero doctor)
  TOOL: the container tool the sandbox uses; empty for a MicroVM or a new workspace
  DIRS: how many directories the workspace holds
  ACCESS: GitLab sign-in and time left; no answer: GitLab did not answer; none: no access
  RULES: ok, or changed: the .zero/policy.yaml files differ from the sandbox's rules; zero up applies them or says why not`

// writeRows prints the workspace table.
func writeRows(out io.Writer, rows []wsRow) error {
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "  WORKSPACE\tSTATUS\tTOOL\tDIRS\tACCESS\tRULES")
	for _, r := range rows {
		mark := " "
		if r.Current {
			mark = "*"
		}
		fmt.Fprintf(tw, "%s %s\t%s\t%s\t%d\t%s\t%s\n", mark, r.Name, r.Status, r.Runtime, r.Directories, r.Token, r.Policy)
	}
	return tw.Flush()
}

// Ls prints every workspace with its live state, and what is left over
// without a workspace: tokens, sandboxes, state dirs and input copies.
func Ls(out io.Writer) error {
	o, err := loadOverview()
	if err != nil {
		return err
	}
	var table bytes.Buffer
	if err := writeRows(&table, o.rows); err != nil {
		return err
	}
	t := table.String()
	if Fancy(out) {
		t = styleRows(t, o.rows)
	}
	if _, err := io.WriteString(out, t); err != nil {
		return err
	}
	c, tokens, liveTokens, sandboxes, dirs, warn := o.c, o.tokens, o.liveTokens, o.sandboxes, o.dirs, o.warn
	// Only here, not in the overview the workspace screen reloads: the
	// screen asks about an administrator login when it starts (ADR 0076).
	for _, k := range slices.Sorted(mapKeys(o.forges)) {
		f := o.forges[k]
		if admin, err := f.AdminRights(); admin {
			warn = append(warn, f.AdminWarning())
			if err != nil {
				warn = append(warn, err.Error())
			}
		}
	}

	known := func(sb string) bool {
		for n, id := range c.IDs {
			if id == sb && c.Workspaces[n] != nil {
				return true
			}
		}
		return false
	}
	adopt := func(sb string) string {
		return "; to remove it: zero ctx rm " + leftoverName(sb)
	}
	var orphans []string
	// Without the machine id no name can be shown as this machine's; the
	// recorded ones still are.
	suffix, err := labelSuffix()
	if err != nil {
		warn = append(warn, "cannot tell this machine's tokens: "+err.Error())
	}
	for _, k := range slices.Sorted(mapKeys(tokens)) {
		for _, t := range tokens[k] {
			if liveTokens[k+"/"+t.ID] {
				continue
			}
			if why, ok := tokenLeftover(t, suffix); ok {
				orphans = append(orphans, fmt.Sprintf("access %s %s (%s", t.ID, t.Name, why))
			}
		}
	}
	for _, gw := range installedGateways() {
		for _, sb := range sandboxes[gw] {
			if workspace.IDRe.MatchString(sb) && !known(sb) {
				orphans = append(orphans, fmt.Sprintf("sandbox %s (no workspace)%s", sb, adopt(sb)))
			}
		}
	}
	for _, d := range dirs {
		if fi, err := os.Stat(d); err == nil && fi.IsDir() && !known(filepath.Base(d)) {
			orphans = append(orphans, fmt.Sprintf("state %s (no workspace)%s", d, adopt(filepath.Base(d))))
		}
	}
	staged := workspace.StateDirs(inputRoot)
	for _, d := range staged {
		if !known(filepath.Base(d)) {
			orphans = append(orphans, fmt.Sprintf("input copy %s (no workspace)%s", d, adopt(filepath.Base(d))))
		}
	}
	if left, err := identityOrphans(dirs); err != nil {
		warn = append(warn, err.Error())
	} else {
		orphans = append(orphans, left...)
	}
	for _, o := range orphans {
		fmt.Fprintf(out, "leftover: %s\n", o)
	}
	for _, w := range warn {
		fmt.Fprintf(out, "warning: %s\n", w)
	}
	fmt.Fprintln(os.Stderr, lsLegend)
	return nil
}

func mapKeys[V any](m map[string]V) func(yield func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// until formats the time left: hours below two days, days above.
func until(t time.Time) string {
	d := time.Until(t)
	switch {
	case d <= 0:
		return "expired"
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

// unpushedScript prints one line per thing that exists only in the checkout:
// branches with commits on no remote branch, and uncommitted files.
const unpushedScript = `git for-each-ref --format='%(refname:short)' refs/heads | while read -r b; do ` +
	`n=$(git rev-list --count "$b" --not --remotes); ` +
	`[ "$n" = 0 ] || echo "$b ($n commits)"; done; ` +
	`n=$(git status --porcelain | wc -l); [ "$n" = 0 ] || echo "uncommitted changes ($n files)"`

// unpushedIn reports what only the sandbox checkout of top holds; "none" if
// nothing. Remote branches are as of the last fetch or push in the sandbox.
func (s *Sandbox) unpushedIn(top string) string {
	if !s.exists() {
		return "no sandbox"
	}
	if s.rt().Stopped(s.Name) {
		return "unknown (sandbox paused)"
	}
	dir := sandboxDir(top)
	res, err := s.ssh("cd " + core.ShellQuote(dir) + " 2>/dev/null || { echo 'no checkout'; exit 0; }; " + unpushedScript)
	if err != nil {
		return "unknown (sandbox not reachable)"
	}
	if res = strings.TrimSpace(res); res == "" {
		return "none"
	}
	return strings.Join(strings.Split(res, "\n"), ", ")
}

// unpushed is the summary over all repo directories, as printed before a delete.
func (s *Sandbox) unpushed() string {
	var parts []string
	for _, top := range s.repos() {
		parts = append(parts, filepath.Base(top)+": "+s.unpushedIn(top))
	}
	if len(parts) == 0 {
		return "no repo directories"
	}
	return strings.Join(parts, "; ")
}

// confirmName asks the user to type name; anything else aborts.
func confirmName(name string) error {
	fmt.Fprintf(os.Stderr, "type workspace name to delete: ")
	ans, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	if strings.TrimSpace(ans) != name {
		return fmt.Errorf("not removed: the name typed is not %q (zero rm -y skips the question)", name)
	}
	return nil
}

// unpushedOf is what zero rm prints for a workspace before it asks; it reads
// and changes nothing, and leaves the gateway of the process as it was.
func unpushedOf(name string) (string, error) {
	c, err := loadConfig()
	if err != nil {
		return "", err
	}
	if c.Workspaces[name] == nil {
		return "", fmt.Errorf("no workspace %q (zero ls lists them)", name)
	}
	return sandboxOf(c, name).unpushed(), nil
}

// tokenLeftover says why a token without a live sandbox is listed, or false
// when it is not zero's on this machine. A token is shown if a state here
// records it, or if its name carries this machine's suffix (display only:
// zero touches only recorded tokens, ADR 0076). A name that is not a
// workspace name is never read as a path.
func tokenLeftover(t core.Token, suffix string) (string, bool) {
	sb, _, ok := strings.Cut(t.Name, "@")
	if !ok || !workspace.IDRe.MatchString(sb) {
		return "", false
	}
	s := &Sandbox{Name: sb, State: filepath.Join(core.StateRoot(), sb)}
	switch {
	case s.read("forge.id") == t.ID && s.label("forge") == t.Name,
		s.read("mcp.id") == t.ID && s.label("mcp") == t.Name:
		return "no workspace); to remove it: zero ctx rm " + leftoverName(sb), true
	case s.read("forge.minting") == t.Name:
		return "stopped mint; the next zero up of " + leftoverName(sb) + " revokes it)", true
	case suffix != "" && strings.HasPrefix(t.Name, sb+suffix+"/"):
		why := "recorded nowhere on this machine; zero does not touch it, it expires"
		if !t.Expires.IsZero() {
			why += " on " + t.Expires.Format("2006-01-02")
		}
		return why + ")", true
	}
	return "", false
}

// leftoverName is how the user names the workspace of ID id: its name in
// the mapping or the one it left with, else the ID.
func leftoverName(id string) string {
	if ids, err := workspace.IDs(); err == nil {
		for n, v := range ids {
			if v == id {
				return strconv.Quote(n)
			}
		}
	}
	// An ID from before IDs is zero-<name>.
	if n, ok := strings.CutPrefix(id, "zero-"); ok {
		return strconv.Quote(n)
	}
	return id
}
