package zero

import (
	"errors"
	"github.com/Breee/z3r0/internal/workspace"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// noEscapes is the frame with colour taken out: no escape code may be left.
func noEscapes(t *testing.T, name string, m home) {
	t.Helper()
	if out := plainHome(m); strings.Contains(out, "\x1b") {
		t.Errorf("%s: escape code left without colour: %q", name, out)
	}
}

func sizes(t *testing.T, name string, m home, want ...string) {
	t.Helper()
	for _, s := range [][2]int{{120, 30}, {80, 24}, {50, 18}} {
		n, _ := m.Update(tea.WindowSizeMsg{Width: s[0], Height: s[1]})
		x := n.(home)
		out := ansi.Strip(x.frame())
		fits(t, name, out, s[0], s[1])
		noEscapes(t, name, x)
		for _, w := range want {
			if !strings.Contains(out, w) {
				t.Errorf("%s %dx%d: no %q in\n%s", name, s[0], s[1], w, out)
			}
		}
	}
}

func TestBackgroundAction(t *testing.T) {
	m, _ := detailHome(t)
	calls := fakeAPI(t)
	// s asks first; y starts the teardown through the API. While it runs
	// the workspace is busy, and another workspace is not held up.
	asked, _ := keys(m, "s")
	if asked.mode != homeStop {
		t.Fatalf("s did not ask: mode %v", asked.mode)
	}
	s, cmd := keys(asked, "y")
	if cmd == nil {
		t.Fatal("y returned no command")
	}
	cmd()
	if len(*calls) != 1 || (*calls)[0].Op != "down" || (*calls)[0].Name != "developer" {
		t.Fatalf("y did not call down through the API: %v", *calls)
	}
	// Back on the list, the busy workspace refuses a second action.
	s, _ = keys(s, "enter")
	if s.mode != homeList && s.mode != homeDetail {
		s.mode = homeList
	}
	if again, c := keys(s, "s"); c != nil || !strings.Contains(plainHome(again), "wait, ") {
		t.Error("a second action ran on a busy workspace")
	}
}

func TestRemoveDialog(t *testing.T) {
	m, _ := detailHome(t)
	calls := fakeAPI(t)
	oldU := readUnpushed
	readUnpushed = func(string) (string, error) { return "repo: zero/f1 (2 commits)", nil }
	t.Cleanup(func() { readUnpushed = oldU })
	r, cmd := keys(m, "r")
	if r.mode != homeRemove || cmd == nil {
		t.Fatalf("r: mode %v", r.mode)
	}
	sizes(t, "remove reading", r, "remove(developer)", "unpushed: reading ...")
	n, _ := r.Update(cmd())
	r = n.(home)
	sizes(t, "remove", r, "unpushed: repo: zero/f1 (2 commits)", "Remove developer?", "y remove · n cancel")
	if strings.Contains(plainHome(r), "Type developer") {
		t.Error("the remove dialog still asks to type the name")
	}
	// anything but y keeps the workspace; enter alone is the default No
	for _, k := range []string{"enter", "n", "esc"} {
		if x, c := keys(r, k); x.mode != homeList || c != nil || !strings.Contains(plainHome(x), "cancelled") {
			t.Errorf("%s did not cancel", k)
		}
	}
	if len(*calls) != 0 {
		t.Fatalf("a cancelled remove called the API: %v", *calls)
	}
	y, c := keys(r, "y")
	if y.mode != homeList || c == nil || !y.busyFor("developer") || isQuit(c()) {
		t.Fatal("y did not remove")
	}
	if len(*calls) != 1 || (*calls)[0].Op != "rm" || (*calls)[0].Name != "developer" {
		t.Fatalf("y did not call rm through the API: %v", *calls)
	}
	// from the detail view it comes back to the detail view
	d, _ := keys(m, "enter")
	if x, _ := keys(d, "r", "esc"); x.mode != homeDetail {
		t.Errorf("esc left the detail view: %v", x.mode)
	}
}

func TestDirectories(t *testing.T) {
	m, _ := detailHome(t)
	ran := fakeWork(t)
	d, _ := keys(m, "enter")
	if x, c := keys(d, "2", "a"); x.mode != homeDetail || c != nil {
		t.Error("a works off the overview tab")
	}
	a, _ := keys(d, "a")
	if a.mode != homeNew || a.nv.add != "developer" || !a.nv.tree {
		t.Fatalf("a: mode %v", a.mode)
	}
	sizes(t, "add", a, "add to developer", "enter add")
	if x, _ := keys(a, "esc"); x.mode != homeDetail {
		t.Error("esc in the tree left the detail view")
	}
	a.exe = "/bin/true"
	n, cmd := a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	x := n.(home)
	if cmd == nil || x.mode != homeDetail || isQuit(cmd()) {
		t.Fatal("enter did not add")
	}
	if got := (*ran)[0]; got != "add developer" {
		t.Errorf("add ran %v", got)
	}

	x, _ = keys(d, "x")
	if x.mode != homeDirRm {
		t.Fatalf("x: mode %v", x.mode)
	}
	sizes(t, "pick", x, "Which directory leaves developer?")
	p, _ := keys(x, "down", "enter")
	sizes(t, "confirm", p, "[ Cancel ]", "[ Remove ]")
	if p.dv.yes {
		t.Error("the choice does not start on Cancel")
	}
	if c, cmd := keys(p, "enter"); c.mode != homeDetail || cmd != nil {
		t.Error("enter on Cancel removed")
	}
	if c, cmd := keys(p, "esc"); c.mode != homeDetail || cmd != nil {
		t.Error("esc did not cancel")
	}
	*ran = nil
	y, cmd := keys(p, "right", "enter")
	if y.mode != homeDetail || cmd == nil || isQuit(cmd()) {
		t.Fatal("Remove did not run")
	}
	if (*ran)[0] != "drop developer" {
		t.Errorf("remove ran %v", *ran)
	}
}

func TestDoctorView(t *testing.T) {
	m, _ := detailHome(t)
	var ran int
	old := doctorFn
	doctorFn = func(w io.Writer) error {
		ran++
		io.WriteString(w, "zero dev\nok    openshell cli\nFAIL  gateway openshell: does not answer\nwarn  docker: old\nna    vm\nskip  credential store: run `sudo zero doctor`\n1 check(s) failed\n")
		return errors.New("1 check(s) failed")
	}
	t.Cleanup(func() { doctorFn = old })
	for _, how := range [][]string{{"c"}, {":", "d", "o", "c", "t", "o", "r", "enter"}} {
		d, cmd := keys(m, how...)
		if d.mode != homeDoctor || cmd == nil {
			t.Fatalf("%v: mode %v", how, d.mode)
		}
		sizes(t, "doctor running", d, "running zero doctor ...")
		n, _ := d.Update(cmd())
		d = n.(home)
		sizes(t, "doctor", d, "FAIL: 1 check(s) failed", "ok    openshell cli", "FAIL  gateway openshell", "ctrl+r again")
		if ran == 0 {
			t.Error("doctor did not run")
		}
		if r, c := keys(d, "down", "up"); r.mode != homeDoctor || c != nil {
			t.Error("scroll left the view")
		}
		if r, c := d.Update(tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl}); c == nil || !r.(home).docRunning {
			t.Error("ctrl+r did not run it again")
		}
		if b, _ := keys(d, "esc"); b.mode != homeList {
			t.Error("esc did not go back")
		}
	}
	// an answer of a left view is dropped
	d, _ := keys(m, "c")
	b, _ := keys(d, "esc")
	if n, _ := b.Update(doctorDone{gen: d.docGen, out: "FAIL  x"}); n.(home).docRunning != d.docRunning && len(n.(home).doc.lines) != 0 {
		t.Error("a left doctor view took an answer")
	}
}

func TestAgentKeepsView(t *testing.T) {
	m, _ := detailHome(t)
	d, _ := keys(m, "enter", "2")
	for _, from := range []home{m, d} {
		// o opens the picker; choosing the agent keeps the view
		p, _ := keys(from, "o")
		x, cmd := keys(p, "enter")
		if cmd == nil || isQuit(cmd()) || x.mode != from.mode || x.dname != from.dname || x.tab != from.tab || x.sel != from.sel {
			t.Fatal("o then agent left the view")
		}
		n, reload := x.Update(agentDone{name: "developer"})
		if y := n.(home); reload == nil || y.mode != from.mode || y.dname != from.dname || !strings.Contains(plainHome(y), "agent developer: ended") {
			t.Errorf("after the agent:\n%s", plainHome(y))
		}
	}
}

func TestFirstRunVSCodeEnv(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	startTestAPI(t)
	m, _ := detailHome(t)
	repo := m.ws["apps"].Directories[0]
	m.ws["apps"].Caps = nil
	m.ws["apps"].Allow = nil
	if err := (&workspace.Config{Workspaces: map[string]*workspace.Workspace{
		"apps": {Directories: []string{repo}}}}).Save(); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	ran := fakeWork(t)
	x, _ := keys(m, "k", "k", "o", "down", "enter")
	if x.mode != homeFirst {
		t.Fatalf("o then VS Code: mode %v", x.mode)
	}
	sizes(t, "first", x, "first run(apps)")
	y, cmd := keys(x, "enter", "enter")
	for i := 0; i < 20 && y.mode == homeFirst; i++ {
		y, cmd = keys(y, "enter")
	}
	// the first run's yes starts the sandbox with the choice; VS Code does not
	// run until the workspace has its policy (the server writes it on the start)
	if cmd == nil || y.mode != homeStart {
		t.Fatalf("yes: mode %v", y.mode)
	}
	// run what the yes returned, batched or not: VS Code must not be among it
	runCmds(cmd)
	if len(*ran) != 0 {
		t.Errorf("vscode ran before the sandbox had its policy: %v", *ran)
	}
}

// runCmds runs a returned command and every command in a batch, so a test sees
// what the screen would start.
func runCmds(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			runCmds(c)
		}
	}
}

func TestHelpListsNewKeys(t *testing.T) {
	m, _ := detailHome(t)
	m.h = 60
	if h, _ := keys(m, "?"); !strings.Contains(plainHome(h), "doctor") {
		t.Errorf("list help without doctor:\n%s", plainHome(h))
	}
	if h, _ := keys(m, "enter", "?"); !strings.Contains(plainHome(h), "add directories") || !strings.Contains(plainHome(h), "remove directory") {
		t.Errorf("detail help without the directory keys:\n%s", plainHome(h))
	}
	if !slices.Contains(hintTexts(newListKeys().ShortHelp()), [2]string{"c", "doctor"}) {
		t.Error("no doctor hint")
	}
	if h := hintTexts(newDetailKeys(tabOverview).ShortHelp()); !slices.Contains(h, [2]string{"a", "add directories"}) || !slices.Contains(h, [2]string{"x", "remove directory"}) {
		t.Errorf("no directory hints: %v", h)
	}
	if h := hintTexts(newDetailKeys(tabActivity).ShortHelp()); slices.Contains(h, [2]string{"a", "add directories"}) {
		t.Error("directory hints off the overview tab")
	}
}

// o on a sandbox that is not running starts it through the API first, as
// zero opencode does (apiUpFirst): no attach before the start succeeds, and
// the agent opens after it.
func TestAgentStartsStoppedSandbox(t *testing.T) {
	m := home{exe: "/bin/true", w: 80, h: 24, mode: homeOpen,
		rows: []wsRow{{Name: "dev", Status: "stopped"}},
		op:   &openView{name: "dev"}}
	x, cmd := keys(m, "enter")
	if x.mode != homeStart || x.st == nil || x.openNext != "dev" || cmd == nil {
		t.Fatalf("o on a stopped sandbox did not start it: mode %v next %q", x.mode, x.openNext)
	}
	// the start finishes well: the agent opens for the same workspace
	n, next := x.Update(startExit{gen: x.startGen})
	y := n.(home)
	if y.openNext != "" || y.mode == homeStart {
		t.Fatalf("a finished start kept the view or the agent: mode %v next %q", y.mode, y.openNext)
	}
	if next == nil {
		t.Fatal("no command after the start: the agent did not open")
	}
}

// A failed start does not open the agent.
func TestAgentStartFailureNoAttach(t *testing.T) {
	m := home{exe: "/bin/true", w: 80, h: 24, mode: homeStart, st: newStartView("dev"),
		startGen: 1, openNext: "dev"}
	n, _ := m.Update(startExit{gen: 1, err: errors.New("no")})
	if y := n.(home); y.openNext != "" || y.mode != homeStart {
		t.Errorf("a failed start opened the agent: mode %v next %q", y.mode, y.openNext)
	}
}

// A workspace with a policy already has no first run: a status none workspace
// whose config holds a policy goes straight on to its action (VS Code here).
func TestExistingPolicyNoFirstRun(t *testing.T) {
	startTestAPI(t)
	m, _ := detailHome(t)
	c, err := workspace.Load()
	if err != nil {
		t.Fatal(err)
	}
	c.Workspaces["apps"].Policy.Capabilities = []string{"git.read"}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	m.ws = viewsOfConfig(c.Workspaces)
	ran := fakeWork(t)
	x, _ := keys(m, "k", "k", "o", "down")
	y, cmd := keys(x, "enter")
	if y.mode == homeFirst {
		t.Fatal("a workspace with a policy asked the first run again")
	}
	runCmds(cmd)
	if len(*ran) == 0 {
		t.Logf("mode %v msg %q", y.mode, y.msg)
		t.Errorf("the action did not run for a workspace with its policy")
	}
}

// v on a sandbox that is not running starts it through the API first, as
// zero vscode does (apiUpFirst): VS Code does not run before the start
// succeeds, and runs after it.
func TestVSCodeStartsStoppedSandbox(t *testing.T) {
	m := home{exe: "/bin/true", w: 80, h: 24, mode: homeOpen,
		rows: []wsRow{{Name: "dev", Status: "stopped"}},
		op:   &openView{name: "dev", cur: 1}}
	ran := fakeWork(t)
	x, cmd := keys(m, "enter")
	if x.mode != homeStart || x.st == nil || x.openNext != "dev" || x.openAction != "vscode" || cmd == nil {
		t.Fatalf("vscode on a stopped sandbox did not start it: mode %v next %q action %q", x.mode, x.openNext, x.openAction)
	}
	if len(*ran) != 0 {
		t.Fatalf("vscode ran before the sandbox was up: %v", *ran)
	}
	n, next := x.Update(startExit{gen: x.startGen})
	y := n.(home)
	if y.openNext != "" || y.mode == homeStart {
		t.Fatalf("a finished start kept the view or the action: mode %v next %q", y.mode, y.openNext)
	}
	runCmds(next)
	if !slices.Contains(*ran, "vscode dev") {
		t.Fatalf("vscode did not run after the start: %v", *ran)
	}
}

// A failed start does not run VS Code.
func TestVSCodeStartFailureNoOpen(t *testing.T) {
	ran := fakeWork(t)
	m := home{exe: "/bin/true", w: 80, h: 24, mode: homeStart, st: newStartView("dev"),
		startGen: 1, openNext: "dev", openAction: "vscode"}
	n, next := m.Update(startExit{gen: 1, err: errors.New("no")})
	if y := n.(home); y.openNext != "" || y.mode != homeStart {
		t.Errorf("a failed start ran the action: mode %v next %q", y.mode, y.openNext)
	}
	runCmds(next)
	if len(*ran) != 0 {
		t.Errorf("vscode ran after a failed start: %v", *ran)
	}
}

// ctrl+c on a start stops following it: a success that was already queued
// does not run the agent, and the pending open is dropped.
func TestAgentCancelledStartDoesNotOpen(t *testing.T) {
	m := home{exe: "/bin/true", w: 80, h: 24, mode: homeStart, st: newStartView("dev"),
		startGen: 1, openNext: "dev", openAction: "opencode", sp: &startProc{quit: make(chan struct{}), done: make(chan struct{}), ch: make(chan tea.Msg, 1)}}
	x, _ := m.startKey("ctrl+c")
	y := x.(home)
	if y.openNext != "" || y.openAction != "" {
		t.Fatalf("a cancelled start kept the pending open: next %q action %q", y.openNext, y.openAction)
	}
	n, cmd := y.Update(startExit{gen: 1, err: nil})
	if z := n.(home); z.mode == homeOpen || cmd != nil && z.openNext != "" {
		t.Fatalf("a success after cancel opened the agent: mode %v", z.mode)
	}
}

// A start stopped by ctrl+c leaves nothing behind: a later start of the same
// sandbox by hand does not open the agent.
func TestAgentStaleOpenDoesNotFireLater(t *testing.T) {
	m := home{exe: "/bin/true", w: 80, h: 24, mode: homeStart, st: newStartView("dev"),
		startGen: 1, openNext: "dev", openAction: "opencode", sp: &startProc{quit: make(chan struct{}), done: make(chan struct{}), ch: make(chan tea.Msg, 1)}}
	x, _ := m.startKey("ctrl+c")
	y := x.(home)
	y.startGen++
	y.st = newStartView("dev")
	y.mode = homeStart
	_, cmd := y.Update(startExit{gen: y.startGen, err: nil})
	if cmd != nil {
		if msg := cmd(); msg != nil {
			if _, ok := msg.(tea.BatchMsg); ok {
				t.Fatal("a later manual start opened the agent")
			}
		}
	}
}
