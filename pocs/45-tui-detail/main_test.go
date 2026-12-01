package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/exp/teatest/v2"
)

var sizes = [][2]int{{120, 30}, {80, 24}, {50, 18}}

var scripts = []string{"list", "help", "overview", "access", "activity", "activity-paused",
	"activity-back", "agent", "agent-wrap", "tabs-next", "tabs-prev", "tabs-shift", "agent-left", "back", "confirm",
	"confirm-cancel", "confirm-wrong", "confirm-typed"}

func state(t *testing.T) string {
	d := t.TempDir()
	if err := mkstate(d); err != nil {
		t.Fatal(err)
	}
	return d
}

// Every frame at every size fits, with and without colour.
func TestFramesFit(t *testing.T) {
	d := state(t)
	for _, sz := range sizes {
		for _, s := range scripts {
			for _, color := range []bool{true, false} {
				m, ok := script(sz[0], sz[1], s, d, color)
				if !ok {
					t.Fatal(s)
				}
				f := m.frame()
				ls := strings.Split(f, "\n")
				if len(ls) > sz[1] {
					t.Errorf("%s %v: %d lines", s, sz, len(ls))
				}
				for _, l := range ls {
					if w := lipgloss.Width(l); w > sz[0] {
						t.Errorf("%s %v: line %d wide: %q", s, sz, w, l)
					}
				}
				if !color && strings.Contains(f, "\x1b") {
					t.Errorf("%s %v: escape code without colour", s, sz)
				}
			}
		}
	}
}

func TestStackAndTabs(t *testing.T) {
	d := state(t)
	want := map[string]string{
		"overview":   "workspaces > developer > overview",
		"tabs-next":  "workspaces > developer > agent log",
		"tabs-prev":  "workspaces > developer > access",
		"back":       "workspaces\n",
		"tabs-shift": "workspaces > developer > agent log",
		"help":       "workspaces > help",
		"confirm":    "workspaces > developer > remove",
	}
	for s, w := range want {
		m, _ := script(80, 24, s, d, false)
		if !strings.Contains(m.frame()+"\n", w) {
			t.Errorf("%s: no %q in\n%s", s, w, m.frame())
		}
	}
}

func TestFollowPaused(t *testing.T) {
	d := state(t)
	m, _ := script(80, 24, "activity-paused", d, false)
	if m.act.follow || !strings.Contains(m.frame(), "paused") || strings.Contains(m.frame(), "NEW") {
		t.Errorf("paused view moved:\n%s", m.frame())
	}
	m, _ = script(80, 24, "activity-back", d, false)
	if !m.act.follow || !strings.Contains(m.frame(), "following") {
		t.Errorf("G did not follow:\n%s", m.frame())
	}
	// The buffer is capped.
	for i := 0; i < maxLines+100; i++ {
		m = feed(m, true, `{"decision":"allow","ref":"x"}`)
	}
	if len(m.act.lines) != maxLines || !m.act.follow {
		t.Errorf("lines %d follow %v", len(m.act.lines), m.act.follow)
	}
}

func TestConfirm(t *testing.T) {
	d := state(t)
	for s, want := range map[string]string{"confirm-cancel": "", "confirm-wrong": "", "confirm-typed": "developer"} {
		m, _ := script(80, 24, s, d, false)
		if m.removed != want {
			t.Errorf("%s: removed %q", s, m.removed)
		}
	}
	m, _ := script(80, 24, "confirm", d, false)
	if m.confirm.onRemove {
		t.Error("default is not Cancel")
	}
}

// Every binding a handler uses shows up in the help, and the hint line
// shows the short help: both come from the same key map values.
func TestKeyMapsFeedHelp(t *testing.T) {
	d := state(t)
	for _, s := range []string{"list", "activity", "agent", "confirm"} {
		m, _ := script(200, 40, s, d, false)
		f := m.frame()
		for _, b := range m.keyMap().ShortHelp() {
			if b.Enabled() && !strings.Contains(f, b.Help().Key+" "+b.Help().Desc) {
				t.Errorf("%s: hint %q missing", s, b.Help().Key)
			}
		}
		if s == "activity" && strings.Contains(f, "w wrap") {
			t.Error("disabled wrap binding shown on activity")
		}
	}
}

// left/right switch tabs and never reach the viewport.
func TestArrowsSwitchTabs(t *testing.T) {
	d := state(t)
	m, _ := script(80, 24, "agent-left", d, false)
	if m.tab != tabAgent || m.agent.vp.XOffset() != 0 {
		t.Errorf("tab %d xoffset %d", m.tab, m.agent.vp.XOffset())
	}
	k := newDetailKeys()
	if len(k.Tabs.Keys()) != len(k.Prev.Keys())+len(k.Next.Keys())+len(k.Tab.Keys()) {
		t.Error("Tabs hint keys drift from Prev/Next/Tab")
	}
	for _, x := range []string{"[", "]"} {
		if key.Matches(tea.KeyPressMsg{Code: rune(x[0]), Text: x}, k.Prev, k.Next, k.Tab) {
			t.Errorf("%s still bound", x)
		}
	}
}

// follow survives a missing file, picks up appends and truncation.
func TestFollow(t *testing.T) {
	p := filepath.Join(t.TempDir(), "gate.log")
	out, stop := make(chan string, 16), make(chan struct{})
	go follow(p, 20*time.Millisecond, out, stop)
	get := func(want string) {
		t.Helper()
		select {
		case l := <-out:
			if l != want {
				t.Fatalf("got %q want %q", l, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("no %q", want)
		}
	}
	time.Sleep(60 * time.Millisecond) // file does not exist yet
	app := func(s string) {
		f, _ := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		f.WriteString(s)
		f.Close()
	}
	app("one\ntw")
	get("one")
	app("o\n")
	get("two")
	if err := os.Truncate(p, 0); err != nil {
		t.Fatal(err)
	}
	time.Sleep(60 * time.Millisecond)
	app("three\n")
	get("three")
	close(stop)
	for range out { // closed after stop
	}
}

// teatest v2 drives the real Program with the model.
func TestTeatest(t *testing.T) {
	d := state(t)
	tm := teatest.NewTestModel(t, newModel(loadState(d), noEffects{}, false), teatest.WithInitialTermSize(80, 24))
	tm.Send(tea.KeyPressMsg{Code: tea.KeyDown})
	tm.Send(tea.KeyPressMsg{Code: tea.KeyDown})
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	tm.Type("2")
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool {
		return bytes.Contains(b, []byte("developer > activity"))
	}, teatest.WithDuration(3*time.Second))
	tm.Send(gateLine{1, gateRecord(time.Now(), "developer", "deny", "refs/heads/TT", "teatest"), nil})
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool {
		return bytes.Contains(b, []byte("refs/heads/TT"))
	}, teatest.WithDuration(3*time.Second))
	tm.Type("q")
	fm := tm.FinalModel(t, teatest.WithFinalTimeout(3*time.Second)).(model)
	if !fm.detail || fm.tab != tabActivity || len(fm.act.lines) != 1 {
		t.Errorf("final: detail %v tab %d lines %d", fm.detail, fm.tab, len(fm.act.lines))
	}
}
