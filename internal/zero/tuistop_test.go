package zero

import (
	"slices"
	"testing"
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
	if !slices.Equal(pauseArgs("apps"), []string{"-c", "apps", "pause"}) {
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
