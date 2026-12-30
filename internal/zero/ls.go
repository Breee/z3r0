package zero

import (
	"bufio"
	"encoding/json"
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
	ID, Name, Status, Runtime, Token, Policy string
	Directories                              int
	gateway                                  string // the openshell gateway of the sandbox ("" when none)
	usage                                    Usage  // from zero-cp's overview: the agent, CPU and MEM of the sandbox
	info                                     wsInfo // the detail view's facts, read with the row
}

// overview is the live state behind `zero ps`.
type overview struct {
	c           *workspace.Config
	views       map[string]*wsView // the screen's view of each workspace
	vmAvailable bool               // the MicroVM gateway answered (from the server, or from reachable)
	rows        []wsRow
	tokens      map[string][]core.Token
	liveTokens  map[string]bool
	sandboxes   map[string][]string
	reachable   map[string]bool // gateway -> sandbox service answered, learned while listing
	dirs        []string
	warn        []string
	forges      map[string]core.ForgeHost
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
			runtime = c.Workspaces[n].SandboxBackend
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
		info := rowInfo(dir, runtime, gw)
		if dir != "" && len(info.mrs) > 0 {
			// only the open ones that need the user (ADR 0103); the read is on the host
			var w []string
			info.mrs, w = needsYou(dir, info.mrs)
			warn = append(warn, w...)
		}
		rows = append(rows, wsRow{ID: workspace.Lookup(c.IDs, n), Name: n, Status: status, Runtime: runtime, Token: token, Policy: policy,
			Directories: len(c.Workspaces[n].Directories), gateway: gw, info: info})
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
	if same(old.Capabilities, p.Capabilities) && same(old.Network.Allow, p.Network.Allow) &&
		same(old.Tools, p.Tools) && old.Image == p.Image {
		return "ok"
	}
	return "changed"
}

// lsLegend explains the table; the CLI prints it to stderr.
const lsLegend = `legend:
  STATUS: running, paused, none (no sandbox), unknown (sandbox service did not answer; check: zero doctor)
  TOOL: the container tool the sandbox uses; empty for a MicroVM or a new workspace
  DIRS: how many directories the workspace holds
  ACCESS: GitLab sign-in and time left; no answer: GitLab did not answer; none: no access
  RULES: ok, or changed: the workspace policy differs from the sandbox's rules; zero up applies them or says why not`

// writeRows prints the workspace table.
func writeRows(out io.Writer, rows []wsRow) error {
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "  WORKSPACE\tSTATUS\tTOOL\tDIRS\tACCESS\tRULES")
	for _, r := range rows {
		fmt.Fprintf(tw, "  %s\t%s\t%s\t%d\t%s\t%s\n", r.Name, r.Status, r.Runtime, r.Directories, r.Token, r.Policy)
	}
	return tw.Flush()
}

// report is what `zero ps` lists under the table: leftovers (things without a
// workspace) and warnings. zero-cp computes it; the CLI prints it.
func (o *overview) report() (leftovers, warnings []string) {
	c, tokens, liveTokens, sandboxes, dirs := o.c, o.tokens, o.liveTokens, o.sandboxes, o.dirs
	warn := slices.Clone(o.warn)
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
		return "; to remove it: zero workspace rm " + leftoverName(sb)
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
	left, err := identityOrphans(dirs)
	if err != nil {
		warn = append(warn, err.Error())
	}
	orphans = append(orphans, left...)
	for i, l := range orphans {
		orphans[i] = "leftover: " + l
	}
	return orphans, warn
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

// answerRemove is the user's answer to the rm question of the server. It shows
// the lines the server shows (what only the sandbox holds, the unpushed work)
// before it asks; -y answers yes; without a terminal the answer is no. The
// default is No: an empty answer or anything but y or yes is no.
func answerRemove(yes bool, lines []string, in *os.File, out io.Writer) bool {
	if yes {
		return true
	}
	if !core.IsTerminal(in) {
		return false
	}
	return askRemove(lines, in, out)
}

// askRemove shows the lines, then reads y or n: the part of answerRemove that
// needs a terminal is only the check before it.
func askRemove(lines []string, in io.Reader, out io.Writer) bool {
	for _, l := range lines {
		fmt.Fprintln(out, l)
	}
	fmt.Fprint(out, "remove the sandbox? [y/N] ")
	ans, _ := bufio.NewReader(in).ReadString('\n')
	t := strings.ToLower(strings.TrimSpace(ans))
	return t == "y" || t == "yes"
}

// confirmRemove asks y or n for the removal of name; the default is No, so
// an empty answer or anything but y or yes aborts.
func confirmRemove(name string) error {
	fmt.Fprintf(os.Stderr, "remove workspace %s and its sandbox? [y/N] ", name)
	ans, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	if a := strings.ToLower(strings.TrimSpace(ans)); a != "y" && a != "yes" {
		return fmt.Errorf("not removed: nothing changed (zero workspace rm NAME -y skips the question)")
	}
	return nil
}

// UnpushedOf is what zero rm prints for a workspace before it asks; it reads
// and changes nothing, and leaves the gateway of the process as it was.
func UnpushedOf(name string) (string, error) {
	c, err := loadConfig()
	if err != nil {
		return "", err
	}
	if c.Workspaces[name] == nil {
		return "", fmt.Errorf("no workspace %q (zero ps lists them)", name)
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
		s.read("mcp.id") == t.ID && s.label("mcp") == t.Name,
		s.relayState().ID == t.ID && s.relayLabelOf(s.relayState()) == t.Name:
		return "no workspace); to remove it: zero workspace rm " + leftoverName(sb), true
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
	return id
}
func stateDir(name string) string {
	if id := idOf(name); id != "" {
		return filepath.Join(core.StateRoot(), id)
	}
	return ""
}

// rowInfo reads the state files of one workspace for its detail view; it
// changes nothing. dir is the state dir ("" when the workspace has no sandbox).
func rowInfo(dir, runtime, gw string) wsInfo {
	if dir == "" {
		return wsInfo{kind: runtime}
	}
	in := wsInfo{kind: runtime, grant: readState(dir, "forge.grant") != "",
		last: lastRecord(filepath.Join(dir, "gate.log")), port: forwardedPort(dir),
		paths: strings.Fields(readState(dir, "forge.path")), caps: strings.Fields(readState(dir, "caps")),
		mrs: readMRs(dir)}
	if gw := readState(dir, "gateway"); gw != "" && isVM(openshell.GatewayName(gw)) {
		in.kind = "vm"
	}
	if id := readState(dir, "identity.id"); id != "" {
		in.identity = identityID(id)
	}
	if f := forgeOf(dir); f != nil {
		in.host = f.Host()
	}
	return in
}

// lastRecord is the time of the last record of a gate.log; zero if none.
func lastRecord(path string) time.Time {
	f, err := os.Open(path)
	if err != nil {
		return time.Time{}
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return time.Time{}
	}
	off := max(fi.Size()-8192, 0)
	b := make([]byte, fi.Size()-off)
	if _, err := f.ReadAt(b, off); err != nil {
		return time.Time{}
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		var r struct{ Time string }
		if json.Unmarshal([]byte(lines[i]), &r) == nil {
			if t, err := time.Parse(time.RFC3339, r.Time); err == nil {
				return t
			}
		}
	}
	return time.Time{}
}

// forwardedPort is the port of the running agent forward, as currentForward
// checks it, without healing the port file.
func forwardedPort(dir string) string {
	pid, err := strconv.Atoi(readState(dir, "fwd.pid"))
	if err != nil || pid <= 0 || !pidAlive(pid) {
		return ""
	}
	cmdline, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	if err != nil {
		return ""
	}
	if m := fwdRe.FindStringSubmatch(string(cmdline)); m != nil {
		return m[1]
	}
	return ""
}
