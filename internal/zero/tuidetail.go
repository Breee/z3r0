package zero

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/policy"
	"github.com/Breee/z3r0/internal/sandbox/openshell"

	tea "charm.land/bubbletea/v2"
)

var tabNames = []string{"Overview", "Activity", "Agent log", "Access"}

const (
	tabOverview = iota
	tabActivity
	tabAgent
	tabAccess
)

// wsInfo is what the screen reads from a workspace's state directory, next
// to the row of the overview. Read in the background with each load.
type wsInfo struct {
	kind     string     // container tool or vm; "" while it has no sandbox
	grant    bool       // access granted to the sandbox's identity
	last     time.Time  // time of the last gate.log record
	port     string     // forwarded agent port, "" if no forward runs
	identity string     // identity id of the sandbox
	host     string     // GitLab host
	paths    []string   // GitLab projects
	caps     []string   // permissions the sandbox runs with
	mrs      []mrRecord // merge requests the gate opened, oldest first
}

func stateDir(name string) string {
	if id := idOf(name); id != "" {
		return filepath.Join(core.StateRoot(), id)
	}
	return ""
}

// loadInfo reads the state files of each row; it changes nothing.
func loadInfo(rows []wsRow) map[string]wsInfo {
	out := map[string]wsInfo{}
	for _, r := range rows {
		dir := stateDir(r.Name)
		if dir == "" {
			out[r.Name] = wsInfo{kind: r.Runtime}
			continue
		}
		in := wsInfo{kind: r.Runtime, grant: readState(dir, "forge.grant") != "",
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
		out[r.Name] = in
	}
	return out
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

// ago is the time since t in one short word; "-" for none.
func ago(t, now time.Time) string {
	if t.IsZero() {
		return "-"
	}
	switch d := now.Sub(t); {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
}

func short(h string) string {
	if len(h) > 7 {
		return h[:7]
	}
	if h == "" {
		return "-"
	}
	return h
}

// gateText is one gate.log record as one line: local time, decision, what,
// reason. The decision is always there as text; colour only repeats it.
func gateText(line string) string {
	var r map[string]string
	if json.Unmarshal([]byte(line), &r) != nil {
		return core.Clean(line)
	}
	for k, v := range r {
		r[k] = core.Clean(v)
	}
	t := r["time"]
	if pt, err := time.Parse(time.RFC3339, t); err == nil {
		t = pt.Local().Format("15:04:05")
	}
	d := r["decision"]
	style := cOK
	if d == "deny" || d == "refused" {
		style = cBad
	}
	var what string
	switch {
	case r["path"] != "" && r["method"] != "":
		what = r["method"] + " " + r["path"]
	case r["path"] != "":
		what = r["path"]
	case strings.HasPrefix(r["ref"], "refs/"):
		ref := strings.TrimPrefix(strings.TrimPrefix(r["ref"], "refs/heads/"), "refs/")
		what = ref + " " + short(r["old"]) + ".." + short(r["new"])
	default:
		what = "fetch"
	}
	s := t + " " + style.Render(pad(d, 7)) + " " + what
	if r["reason"] != "" {
		s += "  " + cFaint.Render(r["reason"])
	}
	if r["identity"] != "" {
		s += cFaint.Render(" (identity)")
	}
	return s
}

// detailRow is the workspace the detail view shows.
func (m home) detailRow() *wsRow {
	for i := range m.rows {
		if m.rows[i].Name == m.dname {
			return &m.rows[i]
		}
	}
	return nil
}

// openDetail puts the detail view of name on the stack and starts the tail
// of its gate.log.
func (m home) openDetail(name string) (home, tea.Cmd) {
	m.gen++
	m.dname, m.tab, m.agentOn = name, tabOverview, false
	m.act, m.agent = newPane(), newPane()
	m.mode = homeDetail
	m = m.layout()
	eff, gen, path := m.eff, m.gen, filepath.Join(stateDir(name), "gate.log")
	return m, func() tea.Msg { return tailOpened{gen, false, eff.Tail(gen, path)} }
}

// closeDetail leaves the detail view and ends what it followed.
func (m home) closeDetail() (home, tea.Cmd) {
	eff, gen := m.eff, m.gen
	m.gen++
	m.dname, m.agentOn, m.mode = "", false, homeList
	m.selectName(m.want)
	return m, func() tea.Msg { eff.Stop(gen); return nil }
}

func (m home) setTab(t int) (home, tea.Cmd) {
	m.tab = (t + len(tabNames)) % len(tabNames)
	if m.tab != tabAgent || m.agentOn {
		return m, nil
	}
	m.agentOn = true
	if r := m.detailRow(); r == nil || r.Status != "running" {
		status := "unknown"
		if r != nil {
			status = r.Status
		}
		m.agent = m.agent.add(" the sandbox is not running (" + status + "): no agent log to follow; u starts it")
		m.agent.ended = true
		return m, nil
	}
	eff, gen, exe, name := m.eff, m.gen, m.exe, m.dname
	return m, func() tea.Msg { return tailOpened{gen, true, eff.Agent(gen, exe, name)} }
}

// layout sizes the panes to the body of the detail box.
func (m home) layout() home {
	w, h := max(m.w-2, 1), max(m.bodyHeight()-2, 1)
	m.act = m.act.size(w, h)
	m.agent = m.agent.size(w, h)
	m.doc = m.doc.size(w, h)
	return m
}

// detailKey handles a key in the detail view.
func (m home) detailKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	dk := newDetailKeys(m.tab)
	m.msg = ""
	switch {
	case is(k, dk.Quit):
		return m, tea.Quit
	case is(k, dk.Help):
		m.mode = homeHelp
	case is(k, dk.Back):
		return m.closeDetail()
	case is(k, dk.Prev):
		return m.setTab(m.tab - 1)
	case is(k, dk.Next):
		return m.setTab(m.tab + 1)
	case is(k, dk.Tab):
		return m.setTab(int(k[0] - '1'))
	case is(k, dk.Wrap):
		m.agent.vp.SoftWrap = !m.agent.vp.SoftWrap
		if m.agent.follow {
			m.agent = m.agent.bottom()
		}
	case is(k, dk.Follow):
		if m.tab == tabActivity {
			m.act = m.act.bottom()
		} else {
			m.agent = m.agent.bottom()
		}
	case is(k, dk.AddDir):
		return m.openAddDirs(m.dname)
	case is(k, dk.RmDir):
		return m.openDirRemove(m.dname)
	case is(k, dk.Up, dk.Down):
		if m.tab == tabActivity {
			m.act = m.act.scroll(msg)
		} else {
			m.agent = m.agent.scroll(msg)
		}
	default:
		if r := m.detailRow(); r != nil {
			return m.action(k, r)
		}
	}
	return m, nil
}

// tabBar names the tabs; the open one in brackets. Short form on narrow
// windows.
func (m home) tabBar(w int) string {
	full, short := "", ""
	for i, n := range tabNames {
		s := strconv.Itoa(i+1) + " " + n
		if i == m.tab {
			full += cSel.Render("[" + s + "]")
			short += cSel.Render("[" + s + "]")
		} else {
			full += " " + s + " "
			short += " " + strconv.Itoa(i+1) + " "
		}
	}
	if visibleWidth(full) <= w {
		return full
	}
	return short
}

func (m home) followLine(p pane, extra string) string {
	s := cOK.Render("following")
	if !p.follow {
		s = cBad.Render("paused (G to follow)")
	}
	return " " + s + cFaint.Render(fmt.Sprintf(" %d lines%s", len(p.lines), extra))
}

func kv(label, value string) string { return " " + cLabel.Render(pad(label+":", 11)) + value }

// policyOf is the union of the rules of the workspace's directories, and the
// errors of the files that could not be read.
func (m home) policyOf(name string) (*policy.Policy, []string) {
	w := m.ws[name]
	if w == nil {
		return &policy.Policy{}, nil
	}
	p := &policy.Policy{Capabilities: w.Policy.Capabilities}
	p.Network.Allow = w.Policy.Network.Allow
	return p, nil
}

func listLines(out []string, title string, items []string) []string {
	if len(items) == 0 {
		return out
	}
	out = append(out, "", " "+cLabel.Render(title+":"))
	for _, i := range items {
		out = append(out, "   "+i)
	}
	return out
}

func (m home) overviewLines(r *wsRow) []string {
	in := m.info[r.Name]
	kind := in.kind
	if kind == "" {
		kind = "- (no sandbox yet)"
	}
	agent := "- (no forward running)"
	if in.port != "" {
		agent = "http://127.0.0.1:" + in.port
	}
	rules := r.Policy
	if rules == "changed" {
		rules += " (u applies the change)"
	}
	out := []string{kv("Status", tuiStatus(r.Status)), kv("Sandbox", kind), kv("Agent", agent), kv("Access", r.Token), kv("Rules", rules)}
	out = append(out, m.mrLines(r.Name)...)
	w := m.ws[r.Name]
	if w == nil {
		return out
	}
	if w.Model != "" {
		out = append(out, kv("Model", w.Model))
	}
	out = listLines(out, "Directories", w.Directories)
	u, _ := m.policyOf(r.Name)
	out = listLines(out, "Permissions (policy of the workspace config)", u.Capabilities)
	out = listLines(out, "Other hosts the sandbox may reach besides GitLab", u.Network.Allow)
	out = listLines(out, "Tools", w.Policy.Tools)
	return listLines(out, "Models", w.Models)
}

// mrLines lists the merge requests the gate opened for the workspace, newest
// first, each with its title and its web URL. Their state is not known yet
// (#395): the screen says what was saved, not that it is open.
func (m home) mrLines(name string) []string {
	mrs := m.info[name].mrs
	if len(mrs) == 0 {
		return nil
	}
	out := []string{"", " " + cLabel.Render("Merge requests the agent opened (saved, state not checked):")}
	for i := len(mrs) - 1; i >= 0; i-- {
		r := mrs[i]
		out = append(out, "   "+mrLink(r)+" "+r.Title+" "+cFaint.Render(r.Project))
	}
	return out
}

func (m home) accessLines(r *wsRow) []string {
	in := m.info[r.Name]
	host := in.host
	if host == "" {
		host = "- (no GitLab access)"
	}
	where := "-"
	switch {
	case in.grant:
		where = "granted to the sandbox's identity"
	case in.host != "":
		where = "stored in the sandbox service"
	}
	id := "-"
	if in.identity != "" {
		id = in.identity
	}
	out := []string{kv("GitLab", host), kv("Time left", r.Token), kv("Kept", where), kv("Identity", id)}
	out = listLines(out, "Projects", in.paths)
	out = listLines(out, "Permissions (the sandbox runs with)", in.caps)
	u, _ := m.policyOf(r.Name)
	out = listLines(out, "Other hosts the sandbox may reach besides GitLab", u.Network.Allow)
	if w := m.ws[r.Name]; w != nil {
		out = listLines(out, "Tools", w.Policy.Tools)
	}
	return out
}

// detailLines is the body of the detail box, h lines at most.
func (m home) detailLines(w, h int) []string {
	r := m.detailRow()
	out := []string{m.tabBar(w)}
	if r == nil {
		return append(out, " "+cFaint.Render("this workspace is gone; esc back"))
	}
	switch m.tab {
	case tabOverview:
		out = append(out, m.overviewLines(r)...)
	case tabAccess:
		out = append(out, m.accessLines(r)...)
	case tabActivity:
		out = append(out, m.followLine(m.act, ""))
		if len(m.act.lines) == 0 {
			out = append(out, " "+cFaint.Render("no record yet: pushes, fetches and access requests of the sandbox show here"))
		} else {
			out = append(out, strings.Split(m.act.vp.View(), "\n")...)
		}
	case tabAgent:
		wrap := ", w wrap: off"
		if m.agent.vp.SoftWrap {
			wrap = ", w wrap: on"
		}
		if m.agent.ended {
			wrap += ", ended"
		}
		out = append(out, m.followLine(m.agent, wrap))
		if len(m.agent.lines) == 0 {
			out = append(out, " "+cFaint.Render("waiting for the agent log"))
		} else {
			out = append(out, strings.Split(m.agent.vp.View(), "\n")...)
		}
	}
	if len(out) > h {
		out = out[:h]
	}
	return out
}

// kindView asks which kind of sandbox a new workspace gets.
type kindView struct {
	name  string
	kinds []string // podman, docker-rootless, docker, vm
	cur   int
}

// kindFlag is the zero up flag of a kind: a container backend has its own
// flag, a MicroVM is --sandbox-backend=vm (ADR 0061, amended).
func kindFlag(kind string) string {
	if kind == "vm" {
		return "--sandbox-backend=vm"
	}
	return "--" + kind
}

// kindLabel is the user word of a kind.
func kindLabel(kind string) string {
	if kind == "vm" {
		return "MicroVM"
	}
	if n := partNames[kind]; n != "" {
		return n
	}
	return kind
}

// kindQuestion returns the question for a workspace without a sandbox when
// more than one kind is possible; nil to start without asking. The default
// is what zero up chooses without a flag.
func (m home) kindQuestion(r *wsRow) *kindView {
	dir := stateDir(r.Name)
	if r.Status != "none" || readState(dir, "runtime") != "" || readState(dir, "gateway") != "" {
		return nil
	}
	kinds := slices.Clone(m.runtimes)
	if m.vmOK && !slices.Contains(kinds, "vm") {
		kinds = append(kinds, "vm")
	}
	if len(kinds) < 2 {
		return nil
	}
	k := &kindView{name: r.Name, kinds: kinds}
	configured := ""
	if w := m.ws[r.Name]; w != nil {
		configured = w.SandboxBackend
	}
	if def, err := chooseRuntime(r.Name, "", configured, "", m.runtimes); err == nil {
		k.cur = max(slices.Index(kinds, def), 0)
	}
	if os.Getenv("Z3R0_DRIVER") == "vm" && m.vmOK {
		k.cur = len(kinds) - 1
	}
	return k
}

func (m home) kindKey(k string) (tea.Model, tea.Cmd) {
	kv := *m.kv
	switch k {
	case "esc":
		m.mode, m.kv = m.base(), nil
	case "up", "k":
		kv.cur = max(kv.cur-1, 0)
		m.kv = &kv
	case "down", "j":
		kv.cur = min(kv.cur+1, len(kv.kinds)-1)
		m.kv = &kv
	case "enter":
		m.kv, m.mode = nil, m.base()
		m.startFlag = kindFlag(kv.kinds[kv.cur])
		r := m.rowNamed(kv.name)
		if r == nil {
			return m, nil
		}
		if f := m.first(r, "up"); f != nil {
			m.mode, m.fr = homeFirst, f
			return m, nil
		}
		return m, (&m).beginStart(kv.name, nil)
	}
	return m, nil
}

func (m home) kindLines() []string {
	kv := m.kv
	out := []string{"", " Which kind of sandbox does " + kv.name + " get?", ""}
	for i, k := range kv.kinds {
		mark := "  "
		l := kindLabel(k) + " (zero up " + kindFlag(k) + ")"
		if i == kv.cur {
			mark = "> "
			l = cSel.Render(l)
		}
		out = append(out, " "+mark+l)
	}
	return append(out, "", cFaint.Render(" ↑/↓ choose · enter start · esc back"))
}
