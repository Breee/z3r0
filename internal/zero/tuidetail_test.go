package zero

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/forge/gitlab"
	"github.com/Breee/z3r0/internal/workspace"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// recEffects records what the screen asks for.
type recEffects struct {
	mu     sync.Mutex
	calls  []string
	agentC chan string
}

func (r *recEffects) rec(s string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, s)
}
func (r *recEffects) Tail(gen int, name string) <-chan string {
	r.rec(fmt.Sprintf("tail %d %s", gen, name))
	return nil
}
func (r *recEffects) Agent(gen int, name string) <-chan string {
	r.rec(fmt.Sprintf("agent %d %s", gen, name))
	return r.agentC
}
func (r *recEffects) Stop(gen int) { r.rec(fmt.Sprintf("stop %d", gen)) }
func (r *recEffects) StopAll()     { r.rec("stopall") }

func gateRec(t time.Time, kv ...string) string {
	m := map[string]string{"time": t.UTC().Format(time.RFC3339), "sandbox": "zero-developer"}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	b, _ := json.Marshal(m)
	return string(b)
}

var detailBase = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

// detailRecords is one record of each kind the gate writes.
func detailRecords() []string {
	id := "spiffe://openshell.local/openshell/sandbox/abc"
	return []string{
		gateRec(detailBase, "decision", "allow", "ref", "refs/heads/zero/f1", "old", "1111111aaaa", "new", "2222222bbbb", "reason", "own branch"),
		gateRec(detailBase, "decision", "deny", "ref", "refs/heads/main", "old", "3333333", "new", "4444444", "reason", "protected branch"),
		gateRec(detailBase, "decision", "allow", "ref", "git-upload-pack", "old", "", "new", "", "reason", "POST git-upload-pack", "identity", id),
		gateRec(detailBase, "decision", "granted", "path", "/token/forge", "reason", "forge token", "identity", id),
		gateRec(detailBase, "decision", "refused", "method", "GET", "path", "/g/other.git/info/refs", "peer", "192.0.2.1:1", "reason", "not this project"),
	}
}

// detailHome is a screen on a fake state dir: developer runs with access
// granted to its identity, cve is paused, apps has no sandbox.
func detailHome(t *testing.T) (home, *recEffects) {
	t.Helper()
	// config and state must not reach the user's real files: the workspace
	// save in TestRemoveDialog wrote ~/.config/zero before this was set.
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	// each workspace's state dir is its fixed ID (ADR 0077)
	ids := map[string]string{"developer": "z-0123456789ab", "cve": "z-0123456789ac", "apps": "z-0123456789ad"}
	// record the names' IDs as zero does, so stateDir and idOf resolve them
	if err := os.MkdirAll(core.StateRoot(), 0o700); err != nil {
		t.Fatal(err)
	}
	var mapping strings.Builder
	mapping.WriteString("version: 1\nworkspaces:\n")
	for _, n := range []string{"apps", "cve", "developer"} {
		mapping.WriteString("  " + n + ": " + ids[n] + "\n")
	}
	if err := os.WriteFile(filepath.Join(core.StateRoot(), "workspaces.yaml"), []byte(mapping.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	files := map[string]map[string]string{
		"developer": {"runtime": "podman", "gateway": "openshell", "forge": "gitlab", "forge.host": "gitlab.example",
			"forge.path": "group/developer\ngroup/developer2", "caps": "git.read git.push", "forge.grant": "g1",
			"identity.id": "abc", "gate.log": strings.Join(detailRecords(), "\n") + "\n"},
		"cve":  {"runtime": "docker-rootless", "forge": "gitlab", "caps": "git.read"},
		"apps": {},
	}
	for ws, fs := range files {
		d := filepath.Join(core.StateRoot(), ids[ws])
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
		for n, c := range fs {
			if err := os.WriteFile(filepath.Join(d, n), []byte(c), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	// the facts of each row are read the way zero-cp reads them (rowInfo)
	rows := []wsRow{
		{Name: "apps", Status: "none", Token: "-", Policy: "-", Directories: 1, info: rowInfo("", "", "")},
		{Name: "cve", Status: "paused", Runtime: "docker-rootless", Token: "gitlab 3d", Policy: "ok", Directories: 1,
			info: rowInfo(filepath.Join(core.StateRoot(), ids["cve"]), "docker-rootless", "")},
		{Name: "developer", Status: "running", Runtime: "podman", Token: "gitlab 5d", Policy: "changed", Directories: 2,
			info: rowInfo(filepath.Join(core.StateRoot(), "z-0123456789ab"), "podman", "")},
	}
	pol := workspace.Policy{Capabilities: []string{"git.read"}}
	o := &overview{c: &workspace.Config{Workspaces: map[string]*workspace.Workspace{
		"apps":      {Directories: []string{t.TempDir()}, Policy: pol},
		"cve":       {Directories: []string{t.TempDir()}, Policy: pol},
		"developer": {Directories: []string{"/home/demo/projects/example-app", "/home/demo/projects/example-lib"}, Policy: pol},
	}}, rows: rows}
	o.views = viewsOfConfig(o.c.Workspaces)
	// the screen and the server read the same config: write it where Load finds it
	if err := o.c.Save(); err != nil {
		t.Fatal(err)
	}
	eff := &recEffects{}
	p := testProbes()
	n, _ := home{w: 120, h: 30, eff: eff}.Update(homeLoaded{o: o, info: infoOf(rows), parts: cheapParts(nil, p),
		runtimes: []string{"podman", "docker-rootless"}, vmOK: true})
	m := n.(home)
	m.selectName("developer") // the row the tests work on; the screen opens on the directory's row
	m.signIns = slowParts(nil, p)
	return m, eff
}

func keyMsg(k string) tea.KeyPressMsg {
	switch k {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "shift+tab":
		return tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	case "left":
		return tea.KeyPressMsg{Code: tea.KeyLeft}
	case "right":
		return tea.KeyPressMsg{Code: tea.KeyRight}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	}
	r := []rune(k)[0]
	return tea.KeyPressMsg{Code: r, Text: k}
}

func keys(m home, ks ...string) (home, tea.Cmd) {
	var cmd tea.Cmd
	for _, k := range ks {
		var n tea.Model
		n, cmd = m.Update(keyMsg(k))
		m = n.(home)
	}
	return m, cmd
}

func feedGate(m home, lines ...string) home {
	for _, l := range lines {
		n, _ := m.Update(tailLine{gen: m.gen, line: l})
		m = n.(home)
	}
	return m
}

func fits(t *testing.T, name, out string, w, h int) {
	t.Helper()
	ls := strings.Split(out, "\n")
	if len(ls) > h {
		t.Errorf("%s %dx%d: %d lines", name, w, h, len(ls))
	}
	for _, l := range ls {
		if lipgloss.Width(l) > w {
			t.Errorf("%s %dx%d: line wider than the window: %q", name, w, h, l)
		}
	}
}

func TestDetailFrames(t *testing.T) {
	m, _ := detailHome(t)
	views := []struct {
		name string
		keys []string
		want []string
	}{
		{"list", nil, []string{"WORKSPACE", "SANDBOX", "STATE", "developer", "podman", "running"}},
		{"overview", []string{"enter"}, []string{"workspaces > developer > overview", "Sandbox:", "podman", "u applies the change"}},
		{"activity", []string{"enter", "2"}, []string{"following", "protected branch", "refused"}},
		{"agent", []string{"enter", "3"}, []string{"agent log", "following"}},
		{"access", []string{"enter", "4"}, []string{"gitlab.example", "group/developer2", "git.push", "granted to the sandbox's identity",
			"spiffe://openshell.local/openshell/sandbox/abc"}},
	}
	for _, size := range [][2]int{{120, 30}, {80, 24}, {50, 18}} {
		for _, v := range views {
			n, _ := m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			x, _ := keys(n.(home), v.keys...)
			if v.name == "activity" {
				x = feedGate(x, detailRecords()...)
			}
			out := plainHome(x)
			fits(t, v.name, out, size[0], size[1])
			for _, want := range v.want {
				if size[0] >= 80 && v.name == "list" && slices.Contains([]string{"AGENT", "CPU", "MEM"}, want) {
					continue // the usage columns need 80 columns; see TestListUsageColumns
				}
				if size[0] < 80 && slices.Contains([]string{"LAST", "SANDBOX", "podman", "protected branch", "spiffe://openshell.local/openshell/sandbox/abc", "granted to the sandbox's identity"}, want) && v.name != "overview" {
					continue // cut at the right edge on a narrow window
				}
				if !strings.Contains(out, want) {
					t.Errorf("%s %dx%d: no %q in\n%s", v.name, size[0], size[1], want, out)
				}
			}
		}
	}
	// the legend is in the help, not under the table
	if out := plainHome(m); strings.Contains(out, "DIRS: how many") {
		t.Errorf("legend under the table:\n%s", out)
	}
	h, _ := keys(m, "?", "down")
	if out := plainHome(h); !strings.Contains(out, "DIRS: how many") {
		t.Errorf("no legend in the help:\n%s", out)
	}
	d, _ := keys(m, "enter", "?")
	if out := plainHome(d); !strings.Contains(out, "workspaces > developer > overview > help") || !strings.Contains(out, "previous tab") {
		t.Errorf("no detail help:\n%s", out)
	}
	if d, _ = keys(d, "esc"); d.mode != homeDetail {
		t.Errorf("esc in the help left the detail view: %v", d.mode)
	}
}

func TestDetailKeys(t *testing.T) {
	m, eff := detailHome(t)
	d, cmd := keys(m, "enter")
	if d.mode != homeDetail || d.dname != "developer" || cmd == nil {
		t.Fatalf("enter: mode %v name %q", d.mode, d.dname)
	}
	cmd()
	for k, want := range map[string]int{"right": 1, "tab": 1, "left": 3, "shift+tab": 3, "4": 3, "2": 1} {
		if x, _ := keys(d, k); x.tab != want {
			t.Errorf("%s: tab %d, want %d", k, x.tab, want)
		}
	}
	if x, _ := keys(d, "3"); !x.agentOn {
		t.Error("the agent log is not followed on its tab")
	} else if _, c := keys(d, "3"); c == nil {
		t.Error("no agent child asked for")
	} else if c().(tailOpened).agent != true {
		t.Error("the agent tab did not open the agent log")
	}
	// a sandbox that does not run has no agent log to follow
	p, _ := keys(m, "up", "enter", "3")
	if p.dname != "cve" || !strings.Contains(plainHome(p), "not running (paused)") {
		t.Errorf("paused agent log:\n%s", plainHome(p))
	}
	b, cmd := keys(d, "esc")
	if b.mode != homeList || b.dname != "" || cmd == nil {
		t.Fatalf("esc: mode %v name %q", b.mode, b.dname)
	}
	cmd()
	if b.cur().Name != "developer" {
		t.Errorf("selection after esc: %s", b.cur().Name)
	}
	if !slices.Contains(eff.calls, fmt.Sprintf("stop %d", d.gen)) || !slices.Contains(eff.calls, fmt.Sprintf("agent %d developer", d.gen)) || !slices.Contains(eff.calls, fmt.Sprintf("tail %d developer", d.gen)) {
		t.Errorf("effects: %v", eff.calls)
	}
	if x, quit := keys(b, "esc"); x.mode != homeList || quit != nil {
		t.Error("esc on the list quits")
	}
	// lines of a left view are dropped
	if n, _ := b.Update(tailLine{gen: d.gen, line: detailRecords()[0]}); len(n.(home).act.lines) != 0 {
		t.Error("a line of a closed view landed")
	}
	// actions: the same on the list and in the detail view; none leaves
	ran := fakeWork(t)
	for _, from := range []home{m, d} {
		// v and p are no longer bound: they do nothing
		for _, k := range []string{"v", "p"} {
			x, c := keys(from, k)
			if c != nil || x.mode != from.mode || x.busyFor("developer") || len(*ran) != 0 {
				t.Errorf("%s still acts: mode %v busy %v ran %v", k, x.mode, x.busy, *ran)
			}
		}
		// o opens the picker of agent or IDE; it does not run anything yet
		if x, c := keys(from, "o"); c != nil || x.mode != homeOpen || x.op == nil || len(*ran) != 0 {
			t.Errorf("o did not open the picker: mode %v ran %v", x.mode, *ran)
		}
		if x, c := keys(from, "r"); c == nil || x.mode != homeRemove {
			t.Error("r did not open the remove dialog")
		}
	}
}

// fakeWork replaces the in-process work of the screen (workspace create, add,
// drop, VS Code). It records each call by its name and answers a line.
func fakeWork(t *testing.T) *[]string {
	t.Helper()
	var mu sync.Mutex
	ran := &[]string{}
	old, oldU := workFn, readUnpushed
	workFn = func(what string, args []string, w io.Writer) error {
		mu.Lock()
		defer mu.Unlock()
		*ran = append(*ran, what)
		io.WriteString(w, "a line\nthe last line\n")
		return nil
	}
	readUnpushed = func(string) (string, error) { return "repo: zero/f1 (2 commits)", nil }
	t.Cleanup(func() { workFn, readUnpushed = old, oldU })
	return ran
}

// fakeAPI replaces the operation seam of the screen: it records kind,
// workspace and body of each call and answers with a line.
type apiCallRec struct {
	Method, Op, Name string
	Body             any
}

func fakeAPI(t *testing.T) *[]apiCallRec {
	t.Helper()
	var mu sync.Mutex
	calls := &[]apiCallRec{}
	old := actionFn
	actionFn = func(kind, name string, body any, _ func(Operation) bool, _ func(string)) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		*calls = append(*calls, apiCallRec{"POST", kind, name, body})
		return "done\n", nil
	}
	t.Cleanup(func() { actionFn = old })
	return calls
}

func isQuit(msg tea.Msg) bool {
	_, ok := msg.(tea.QuitMsg)
	return ok
}

func (m home) busyFor(name string) bool { return m.busy[name] != "" }

func TestGateText(t *testing.T) {
	recs := detailRecords()
	local := detailBase.Local().Format("15:04:05")
	cases := []struct{ rec, want string }{
		{recs[0], local + " allow   zero/f1 1111111..2222222  own branch"},
		{recs[1], local + " deny    main 3333333..4444444  protected branch"},
		{recs[2], local + " allow   fetch  POST git-upload-pack (identity)"},
		{recs[3], local + " granted /token/forge  forge token (identity)"},
		{recs[4], local + " refused GET /g/other.git/info/refs  not this project"},
		{"not json", "not json"},
	}
	for _, c := range cases {
		if got := startAnsi.ReplaceAllString(gateText(c.rec), ""); got != c.want {
			t.Errorf("gateText:\n got %q\nwant %q", got, c.want)
		}
	}
}

func TestActivityFollow(t *testing.T) {
	m, _ := detailHome(t)
	m.h = 24
	d, _ := keys(m, "enter", "2")
	if !strings.Contains(plainHome(d), "no record yet") {
		t.Errorf("no empty state:\n%s", plainHome(d))
	}
	var many []string
	for i := range 40 {
		many = append(many, gateRec(detailBase.Add(time.Duration(i)*time.Second), "decision", "deny", "ref", fmt.Sprintf("refs/heads/b%02d", i), "reason", "r"))
	}
	d = feedGate(d, many...)
	if out := plainHome(d); !strings.Contains(out, "b39") || !strings.Contains(out, "following") {
		t.Errorf("not following:\n%s", out)
	}
	p, _ := keys(d, "k", "k")
	p = feedGate(p, gateRec(detailBase, "decision", "deny", "ref", "refs/heads/NEW", "reason", "r"))
	if out := plainHome(p); !strings.Contains(out, "paused (G to follow)") || strings.Contains(out, "NEW") {
		t.Errorf("not paused:\n%s", out)
	}
	if out := plainHome(func() home { x, _ := keys(p, "G"); return x }()); !strings.Contains(out, "following") || !strings.Contains(out, "NEW") {
		t.Errorf("G did not follow:\n%s", out)
	}
}

func TestKindQuestion(t *testing.T) {
	m, _ := detailHome(t)
	m.exe = "" // no binary: the start view opens and reports a failed start
	a, _ := keys(m, "up", "up")
	if a.cur().Name != "apps" {
		t.Fatalf("selection: %s", a.cur().Name)
	}
	q, _ := keys(a, "u")
	if q.mode != homeKind || q.kv == nil || q.kv.kinds[q.kv.cur] != "podman" || !slices.Equal(q.kv.kinds, []string{"podman", "docker-rootless", "vm"}) {
		t.Fatalf("kind question: mode %v %+v", q.mode, q.kv)
	}
	for _, size := range [][2]int{{120, 30}, {80, 24}, {50, 18}} {
		n, _ := q.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		out := plainHome(n.(home))
		fits(t, "kind", out, size[0], size[1])
		if !strings.Contains(out, "--docker-rootless") || !strings.Contains(out, "MicroVM") {
			t.Errorf("kind question:\n%s", out)
		}
	}
	if x, _ := keys(q, "esc"); x.mode != homeList || x.kv != nil {
		t.Error("esc did not leave the question")
	}
	s, cmd := keys(q, "down", "enter")
	if s.mode != homeStart || s.st == nil || !slices.Equal(s.st.kind, []string{"--docker-rootless"}) || cmd == nil {
		t.Errorf("start: mode %v %+v", s.mode, s.st)
	}
	s.closeStart()
	if !slices.Equal(startArgs("apps", "--sandbox-backend=vm"), []string{"-w", "apps", "up", "--sandbox-backend=vm"}) {
		t.Error("kind flag not passed")
	}
	// a workspace with a sandbox is not asked
	if x, _ := keys(m, "u"); x.mode != homeStart || x.st == nil || len(x.st.kind) != 0 {
		t.Errorf("developer was asked: mode %v", x.mode)
	}
	m.closeStart()
}

func TestGitLabReason(t *testing.T) {
	out := "gitlab.com\n  x gitlab.com: API call failed: 401\n  ! hint\n   ERROR  \n  x could not authenticate\n"
	env := map[string]string{}
	get := func(k string) string { return env[k] }
	if got := gitlab.LoginReason(out, get); got != "gitlab.com: API call failed: 401" {
		t.Errorf("reason: %q", got)
	}
	env["GITLAB_TOKEN"] = "x"
	if got := gitlab.LoginReason(out, get); got != "gitlab.com: API call failed: 401 (GITLAB_TOKEN in the environment overrides the stored login)" {
		t.Errorf("reason with GITLAB_TOKEN: %q", got)
	}
	if got := gitlab.LoginReason("", get); got != "GITLAB_TOKEN in the environment is refused" {
		t.Errorf("empty output with GITLAB_TOKEN: %q", got)
	}
	p := testProbes()
	p.gitLab = func(*workspace.Config) (bool, string) {
		return true, gitlab.LoginReason(out, get) + "; fix: glab auth login --hostname gitlab.com --use-keyring"
	}
	m := home{w: 120, h: 30, parts: cheapParts(nil, p), signIns: slowParts(nil, p)}
	if o := plainHome(m); !strings.Contains(o, "GitLab: not signed in (gitlab.com: API call failed: 401") {
		t.Errorf("no reason in the header:\n%s", o)
	}
}

func TestIdentityPart(t *testing.T) {
	p := testProbes()
	for _, c := range []struct {
		on      bool
		problem string
		want    string
	}{{false, "", "off"}, {true, "", "on"}, {true, "the identity server does not answer; run: sudo zero install --identity", "problem"}} {
		p.identity = func() (bool, string) { return c.on, c.problem }
		got := identityPart(p)
		if got.Value != c.want || (c.problem != "" && got.Reason != "the identity server does not answer") {
			t.Errorf("identity %v %q: %+v", c.on, c.problem, got)
		}
	}
}

// The TUI asked the user before it removes: its rm answers the server's rm
// question yes. A no here would refuse every removal from the screen.
func TestTUIRemoveAnswersYes(t *testing.T) {
	m, _ := detailHome(t)
	var answers []bool
	old := actionFn
	actionFn = func(kind, name string, body any, ask func(Operation) bool, _ func(string)) (string, error) {
		if kind == "rm" {
			answers = append(answers, ask(Operation{Result: &Result{Kind: "rm", Lines: []string{"unpushed: x"}}}))
		}
		return "done\n", nil
	}
	t.Cleanup(func() { actionFn = old })
	m.bgAPI("developer", "removing developer ...", "rm developer", "rm")
	// run the command the screen returns
	_, cmd := m.bgAPI("developer", "removing developer ...", "rm developer", "rm")
	if cmd != nil {
		cmd()
	}
	if len(answers) != 1 || !answers[0] {
		t.Fatalf("the TUI's rm answered the question %v, want yes once", answers)
	}
}

// TestDetailHomeKeepsUserConfig: detailHome saves workspaces (TestRemoveDialog
// does); the save must land in a temp dir, never in the user's config.
func TestDetailHomeKeepsUserConfig(t *testing.T) {
	detailHome(t)
	p := workspace.Path()
	// detailHome points XDG_CONFIG_HOME at a t.TempDir(); t.TempDir follows
	// GOTMPDIR, not TMPDIR, so compare against the dir the test set.
	if !strings.HasPrefix(p, os.Getenv("XDG_CONFIG_HOME")+string(os.PathSeparator)) {
		t.Fatalf("workspace config path %s is outside the test config dir", p)
	}
}
