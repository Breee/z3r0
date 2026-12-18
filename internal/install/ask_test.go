package install

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

var askAnsi = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func askPress(m tea.Model, keys ...rune) (askModel, bool) {
	var cmd tea.Cmd
	for _, k := range keys {
		msg := tea.KeyPressMsg{Code: k}
		if k >= ' ' && k < 0x7f {
			msg.Text = string(k)
		}
		m, cmd = m.Update(msg)
	}
	return m.(askModel), cmd != nil
}

func askPlain(m askModel) string { return askAnsi.ReplaceAllString(m.frame(), "") }

func askAll() []Candidate {
	return []Candidate{{"podman", true, ""}, {"docker-rootless", true, ""}, {"docker", true, ""}, {"vm", true, ""}}
}

func TestAskWrap(t *testing.T) {
	for _, c := range []struct {
		in, want string
		w        int
	}{
		{"a b c", "a b c", 10},
		{"aa bb cc", "aa bb|cc", 5},
		{"abcdefgh", "abc|def|gh", 3},
		{"日本語です", "日本|語で|す", 4},
	} {
		lines := askWrap(c.in, c.w)
		if got := strings.Join(lines, "|"); got != c.want {
			t.Errorf("askWrap(%q, %d) = %q, want %q", c.in, c.w, got, c.want)
		}
		for _, l := range lines {
			if lipgloss.Width(l) > c.w {
				t.Errorf("askWrap(%q, %d): line wider than %d: %q", c.in, c.w, c.w, l)
			}
		}
	}
}

func TestAskDefaults(t *testing.T) {
	m := newAsk(askAll(), 80, 24, nil)
	out := askPlain(m)
	for _, want := range []string{"install", "Where may zero run its sandboxes?", "podman", "docker-rootless", "docker", "vm", "[x] podman", "[x] docker-rootless", "[ ] docker", "[ ] vm", "DANGER", "esc cancels and changes nothing", "Stage: choose tools", "Z3R0", "space toggle · enter set up · esc cancel"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	if got := m.Selected(); len(got) != 2 || got[0] != "podman" || got[1] != "docker-rootless" {
		t.Errorf("default tick boxes: %v", got)
	}
	styled := m.frame()
	for _, line := range strings.Split(styled, "\n") {
		if strings.Contains(line, "DANGER") && !strings.Contains(line, "\x1b[91m") {
			t.Errorf("DANGER is not red: %q", line)
		}
		if strings.Contains(line, "docker-rootless") && !strings.Contains(line, "\x1b[1;96m") {
			t.Errorf("name is not cyan: %q", line)
		}
	}
	v := m.View()
	if v.WindowTitle != "zero install" || !v.AltScreen {
		t.Errorf("window: title %q alt %v", v.WindowTitle, v.AltScreen)
	}
}

func TestAskRecordedSelection(t *testing.T) {
	m := newAsk(askAll(), 80, 24, []string{"podman", "vm"})
	if got := m.Selected(); !slices.Equal(got, []string{"podman", "vm"}) {
		t.Fatalf("recorded selection: %v", got)
	}
}

func TestAskMissing(t *testing.T) {
	list := []Candidate{{"podman", false, "podman is not in PATH"}, {"docker-rootless", true, ""}}
	m := newAsk(list, 80, 24, nil)
	out := askPlain(m)
	if !strings.Contains(out, "[-] podman") || !strings.Contains(out, "not found: podman is not in PATH") {
		t.Errorf("missing runtime not shown:\n%s", out)
	}
	if m, quit := askPress(m, ' '); quit || m.on[0] || len(m.Selected()) != 1 || m.Selected()[0] != "docker-rootless" {
		t.Errorf("space ticked a missing runtime: %v", m.Selected())
	}
}

func TestAskToggle(t *testing.T) {
	m := newAsk(askAll(), 80, 24, nil)
	m, _ = askPress(m, 'j', ' ')
	if got := m.Selected(); len(got) != 1 || got[0] != "podman" {
		t.Errorf("untick rootless: %v", got)
	}
	m, _ = askPress(m, 'x')
	if got := m.Selected(); len(got) != 2 || got[1] != "docker-rootless" {
		t.Errorf("x does not tick: %v", got)
	}
	m, _ = askPress(m, 'j', ' ')
	if got := m.Selected(); len(got) != 3 || got[2] != "docker" {
		t.Errorf("docker not ticked: %v", got)
	}
	m, _ = askPress(m, 'j', ' ')
	if got := m.Selected(); len(got) != 4 || got[3] != "vm" {
		t.Errorf("vm not ticked: %v", got)
	}
	m, _ = askPress(m, 'k', 'k', 'k', ' ')
	if got := m.Selected(); len(got) != 3 || got[0] != "docker-rootless" || got[1] != "docker" || got[2] != "vm" {
		t.Errorf("canonical order after untick: %v", got)
	}
}

func TestAskEnter(t *testing.T) {
	m := newAsk(askAll(), 80, 24, nil)
	m, _ = askPress(m, ' ', 'j', ' ')
	if !strings.Contains(askPlain(m), "[ ] podman") || !strings.Contains(askPlain(m), "[ ] docker-rootless") {
		t.Fatalf("nothing ticked:\n%s", askPlain(m))
	}
	m, quit := askPress(m, tea.KeyEnter)
	if quit || !strings.Contains(askPlain(m), "tick at least one") {
		t.Errorf("enter with no tick boxes left the screen:\n%s", askPlain(m))
	}
	m, quit = askPress(m, ' ', tea.KeyEnter)
	if !quit || m.Canceled() {
		t.Error("enter did not set up")
	}
	if got := m.Selected(); len(got) != 1 || got[0] != "docker-rootless" {
		t.Errorf("enter returned %v", got)
	}
}

func TestAskCancel(t *testing.T) {
	for _, k := range []rune{tea.KeyEscape, 'q', 3} {
		m, quit := askPress(newAsk(askAll(), 80, 24, nil), k)
		if !quit || !m.Canceled() {
			t.Errorf("key %q did not cancel", k)
		}
	}
}

func TestAskSizes(t *testing.T) {
	list := []Candidate{{"podman", false, "podman is not in PATH"}, {"docker-rootless", true, ""}, {"docker", true, ""}}
	for _, size := range [][2]int{{80, 24}, {50, 18}} {
		m := newAsk(list, size[0], size[1], nil)
		for i := range list {
			m.cur = i
			out := askPlain(m)
			for _, l := range strings.Split(out, "\n") {
				if lipgloss.Width(l) > size[0] {
					t.Errorf("%dx%d: line wider than the window: %q", size[0], size[1], l)
				}
			}
			if !strings.Contains(out, list[i].Name) || !strings.Contains(out, "esc cancel") {
				t.Errorf("%dx%d: item %s not visible in\n%s", size[0], size[1], list[i].Name, out)
			}
		}
	}
	m := newAsk(list, 19, 8, nil)
	if !strings.Contains(askPlain(m), "zero: the window is too small") {
		t.Error("small window not said")
	}
	m = newAsk(list, 80, 7, nil)
	if !strings.Contains(askPlain(m), "zero: the window is too small") {
		t.Error("short window not said")
	}
}
