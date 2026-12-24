package zero

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// s asks first: nothing runs until y, and n cancels.
func TestStopAsksFirst(t *testing.T) {
	m := home{exe: "/bin/sh", w: 80, h: 24}
	mm, cmd := m.openStop("apps")
	m = mm.(home)
	if m.mode != homeStop || m.sv == nil || m.sv.name != "apps" {
		t.Fatalf("s did not open the question: mode %v", m.mode)
	}
	if cmd != nil {
		t.Fatal("s ran a command before the question was answered")
	}
	mm, _ = m.stopKey("n")
	m = mm.(home)
	if m.mode == homeStop || m.sv != nil {
		t.Fatalf("n did not cancel: mode %v", m.mode)
	}
	if m.msg != "stop cancelled" {
		t.Errorf("msg after n: %q", m.msg)
	}
}

// y starts the teardown in the start view with the pause command.
func TestStopYesStartsPause(t *testing.T) {
	m := home{exe: "/bin/sh", w: 80, h: 24}
	mm, _ := m.openStop("apps")
	m = mm.(home)
	mm, _ = m.stopKey("y")
	m = mm.(home)
	if m.mode != homeStart || m.st == nil {
		t.Fatalf("y did not open the start view: mode %v", m.mode)
	}
	if m.st.verb != "pause" {
		t.Errorf("verb = %q, want pause", m.st.verb)
	}
	if !slices.Equal(pauseArgs("apps"), []string{"-c", "apps", "down"}) {
		t.Errorf("pauseArgs = %v", pauseArgs("apps"))
	}
}

// A busy workspace is not asked again: the status line says so.
func TestStopBusyWorkspace(t *testing.T) {
	m := home{exe: "/bin/sh", w: 80, h: 24, busy: map[string]string{"apps": "starting apps"}}
	mm, cmd := m.openStop("apps")
	m = mm.(home)
	if m.mode == homeStop || cmd != nil {
		t.Fatalf("busy workspace opened the question")
	}
	if m.msg == "" {
		t.Errorf("no message for a busy workspace")
	}
}

// The question names its keys on the last line, so the user can answer it.
func TestStopShowsKeys(t *testing.T) {
	m := home{exe: "/bin/sh", w: 80, h: 24}
	mm, _ := m.openStop("apps")
	lines := mm.(home).stopLines(78, 20)
	last := ansi.Strip(lines[len(lines)-1])
	for _, want := range []string{"y", "stop", "n", "cancel"} {
		if !strings.Contains(last, want) {
			t.Errorf("key line %q has no %q", last, want)
		}
	}
}

// A sandbox that is not running has nothing to stop: s says so and asks nothing.
func TestStopRefusesStoppedSandbox(t *testing.T) {
	for _, st := range []string{"paused", "none"} {
		m := home{exe: "/bin/sh", w: 80, h: 24, rows: []wsRow{{Name: "apps", Status: st}}}
		mm, cmd := m.openStop("apps")
		m = mm.(home)
		if m.mode == homeStop || cmd != nil {
			t.Errorf("%s: s opened the question", st)
		}
		if !strings.Contains(m.msg, "nothing to stop") {
			t.Errorf("%s: msg %q", st, m.msg)
		}
	}
}

// The question is a dialog drawn over the list, centred, with its border.
func TestStopModalOverList(t *testing.T) {
	m := home{exe: "/bin/sh", w: 90, h: 24, rows: []wsRow{{Name: "apps", Status: "running", Token: "-", Policy: "-", Directories: 1}}}
	mm, _ := m.openStop("apps")
	view := ansi.Strip(mm.(home).frame())
	for _, want := range []string{"stop(apps)", "Stop apps?", "┌", "┘"} {
		if !strings.Contains(view, want) {
			t.Errorf("modal missing %q", want)
		}
	}
}

// e asks for the new name; enter runs zero workspace rename, esc does nothing (#238).
func TestRenameKey(t *testing.T) {
	m := home{exe: "/bin/sh", w: 80, h: 24, mode: homeRename, input: "apps", renameFrom: "apps"}
	mm, cmd := m.typed("esc", "")
	if mm.(home).mode != homeList || cmd != nil {
		t.Fatal("esc did not cancel")
	}
	m.input = "my apps"
	mm, cmd = m.typed("enter", "")
	if h := mm.(home); cmd == nil || h.busy["apps"] == "" || h.pick != "my apps" {
		t.Fatalf("enter did not start the rename: %+v", h.busy)
	}
	m.input = "apps"
	if _, cmd = m.typed("enter", ""); cmd != nil {
		t.Fatal("same name ran a rename")
	}
}

// A start that finds a hand rename asks; y renames, n changes nothing (#238).
func TestRenamedQuestion(t *testing.T) {
	m := home{exe: "/bin/sh", w: 80, h: 24, mode: homeRenamed, renameFrom: "apps", renameTo: "my apps"}
	if out := ansi.Strip(m.frame()); !strings.Contains(out, "Was apps renamed to my apps?") {
		t.Fatalf("frame:\n%s", out)
	}
	n, cmd := m.renamedKey("n")
	if cmd != nil || n.mode == homeRenamed || !strings.Contains(n.msg, "zero workspace rm apps") {
		t.Fatalf("n: %v %q", n.mode, n.msg)
	}
	y, cmd := m.renamedKey("y")
	if cmd == nil || y.busy["my apps"] == "" || y.pick != "my apps" {
		t.Fatalf("y did not start the rename: %+v", y.busy)
	}
}
