package zero

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// o opens a picker of agent or IDE; esc cancels; enter opens the choice.
func TestOpenPicker(t *testing.T) {
	m := home{exe: "/bin/sh", w: 80, h: 24, mode: homeList,
		rows: []wsRow{{Name: "dev", Status: "running", Current: true}}}
	p, cmd := keys(m, "o")
	if cmd != nil || p.mode != homeOpen || p.op == nil || p.op.name != "dev" {
		t.Fatalf("o did not open the picker: mode %v", p.mode)
	}
	shown := ansi.Strip(p.frame())
	for _, want := range []string{"open(dev)", "agent (opencode)", "IDE (VS Code)", "enter open"} {
		if !strings.Contains(shown, want) {
			t.Errorf("picker missing %q:\n%s", want, shown)
		}
	}

	if x, _ := keys(p, "esc"); x.mode == homeOpen || x.op != nil {
		t.Errorf("esc did not cancel: mode %v", x.mode)
	}

	down, _ := keys(p, "down")
	if down.op.cur != 1 {
		t.Errorf("down did not choose the IDE: cur %d", down.op.cur)
	}
	if up, _ := keys(down, "up"); up.op.cur != 0 {
		t.Errorf("up did not choose the agent: cur %d", up.op.cur)
	}
}

// the picker's choice is the action that runs
func TestOpenChoices(t *testing.T) {
	if len(openChoices) != 2 || openChoices[0].action != "opencode" || openChoices[1].action != "vscode" {
		t.Fatalf("choices: %+v", openChoices)
	}
}
