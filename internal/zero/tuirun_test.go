package zero

import (
	"errors"
	"github.com/Breee/z3r0/internal/workspace"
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
	if b, ok := (*calls)[0].Body.(map[string]any); !ok || b["confirm"] != true {
		t.Errorf("rm was not confirmed in the body: %v", (*calls)[0].Body)
	}
	// from the detail view it comes back to the detail view
	d, _ := keys(m, "enter")
	if x, _ := keys(d, "r", "esc"); x.mode != homeDetail {
		t.Errorf("esc left the detail view: %v", x.mode)
	}
}

func TestDirectories(t *testing.T) {
	m, _ := detailHome(t)
	ran := fakeZero(t)
	d, _ := keys(m, "enter")
	dirs := m.ws["developer"].Directories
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
	if got := (*ran)[0]; !slices.Equal(got[:4], []string{"-w", "developer", "workspace", "add"}) || len(got) != 5 {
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
	if !slices.Equal((*ran)[0], []string{"-w", "developer", "workspace", "drop", dirs[1]}) {
		t.Errorf("remove ran %v", *ran)
	}
}

func TestDoctorView(t *testing.T) {
	m, _ := detailHome(t)
	var ran [][]string
	old := runZero
	runZero = func(_ string, _ []string, args ...string) (string, error) {
		ran = append(ran, args)
		return "zero dev\nok    openshell cli\nFAIL  gateway openshell: does not answer\nwarn  docker: old\nna    vm\nskip  credential store: run `sudo zero doctor`\n1 check(s) failed\n", errors.New("exit status 1")
	}
	t.Cleanup(func() { runZero = old })
	for _, how := range [][]string{{"c"}, {":", "d", "o", "c", "t", "o", "r", "enter"}} {
		d, cmd := keys(m, how...)
		if d.mode != homeDoctor || cmd == nil {
			t.Fatalf("%v: mode %v", how, d.mode)
		}
		sizes(t, "doctor running", d, "running zero doctor ...")
		n, _ := d.Update(cmd())
		d = n.(home)
		sizes(t, "doctor", d, "FAIL: 1 check(s) failed", "ok    openshell cli", "FAIL  gateway openshell", "ctrl+r again")
		if !slices.Equal(ran[len(ran)-1], []string{"doctor"}) {
			t.Errorf("doctor ran %v", ran)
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
	c := agentCmd("/bin/zero", "developer", []string{"X=1"})
	if !slices.Equal(c.Args, []string{"/bin/zero", "-w", "developer", "opencode"}) || !slices.Contains(c.Env, "X=1") {
		t.Errorf("agent: %v", c.Args)
	}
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
	m, _ := detailHome(t)
	repo := m.ws["apps"].Directories[0]
	m.ws["apps"].Policy.Capabilities = nil
	m.ws["apps"].Policy.Network.Allow = nil
	if err := (&workspace.Config{Workspaces: map[string]*workspace.Workspace{
		"apps": {Directories: []string{repo}}}}).Save(); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	ran := fakeZero(t)
	x, _ := keys(m, "k", "k", "o", "down", "enter")
	if x.mode != homeFirst {
		t.Fatalf("o then VS Code: mode %v", x.mode)
	}
	sizes(t, "first", x, "first run(apps)")
	y, cmd := keys(x, "enter", "enter")
	for i := 0; i < 20 && y.mode == homeFirst; i++ {
		y, cmd = keys(y, "enter")
	}
	if cmd == nil || y.mode != homeList || isQuit(cmd()) {
		t.Fatalf("yes: mode %v err %q", y.mode, y.fr.err)
	}
	if !slices.Equal((*ran)[0], []string{"-w", "apps", "vscode"}) || len(fakeEnv) != 0 {
		t.Errorf("vscode ran %v env %v", *ran, fakeEnv)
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
