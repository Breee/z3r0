package zero

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// newHome is a screen with the new view open on a tree in a temp dir:
// root/a/b/c/deep, root/.hid, root/repo with .git.
func newHome(t *testing.T) (home, string) {
	t.Helper()
	m, _ := detailHome(t)
	root := t.TempDir()
	for _, d := range []string{"a/b/c/deep", ".hid/x", "repo/.git", "repo/inner", "zz"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	m.mode, m.nv = homeNew, newTree(root, root)
	return m, root
}

func plain(m home) string { return ansi.Strip(m.frame()) }

func TestNewName(t *testing.T) {
	m, _ := newHome(t)
	m, _ = keys(m, "c", "v", "e", "enter")
	if m.nv.tree || !strings.Contains(plain(m), "workspace cve exists") {
		t.Fatalf("an existing name was taken:\n%s", plain(m))
	}
	m.nv.name = ""
	m, _ = keys(m, "-", "x", "enter")
	if m.nv.tree {
		t.Fatal("a bad name was taken")
	}
	m.nv.name = ""
	m, _ = keys(m, "w", "s", "enter")
	if !m.nv.tree {
		t.Fatalf("a good name was refused: %s", m.nv.err)
	}
}

func TestNewTree(t *testing.T) {
	m, root := newHome(t)
	m, _ = keys(m, "w", "enter")
	f := plain(m)
	if !strings.Contains(f, "workspaces > new") || !strings.Contains(f, "repo git") || strings.Contains(f, ".hid") {
		t.Fatalf("tree:\n%s", f)
	}
	m, _ = keys(m, "down", "right") // a
	if !strings.Contains(plain(m), "▸ b") {
		t.Fatalf("a did not open:\n%s", plain(m))
	}
	m, _ = keys(m, "left")
	if strings.Contains(plain(m), "▸ b") {
		t.Fatal("a did not close")
	}
	m, _ = keys(m, ".")
	if !strings.Contains(plain(m), ".hid") {
		t.Fatal("hidden directories not shown")
	}
	m, _ = keys(m, ".", "/")
	if m.nv.walking != true {
		t.Fatal("no search walk")
	}
	msg := walkDirs(m.nv.gen, root)()
	n, _ := m.Update(msg)
	m = n.(home)
	m, _ = keys(m, "d", "e", "e", "p", "enter")
	f = plain(m)
	if !strings.Contains(f, "deep") || !strings.Contains(f, "▸ c") || strings.Contains(f, "zz") || strings.Contains(f, "inner") {
		t.Fatalf("search:\n%s", f)
	}
	m, _ = keys(m, "esc")
	if m.mode != homeNew || m.nv.query != "" {
		t.Fatal("esc did not clear the search")
	}
	m, _ = keys(m, "esc")
	if m.mode != homeList || m.nv != nil {
		t.Fatal("esc did not go back to the list")
	}
}

func TestNewCreate(t *testing.T) {
	m, root := newHome(t)
	m, _ = keys(m, "w", "enter", "down", " ", "down", "down", " ")
	want := []string{filepath.Join(root, "a"), filepath.Join(root, "zz")}
	if !slices.Equal(m.nv.ticked, want) {
		t.Fatalf("ticked %v", m.nv.ticked)
	}
	if got := m.nv.createArgs(); !slices.Equal(got, append([]string{"workspace", "new", "w"}, want...)) {
		t.Fatalf("args %v", got)
	}
	m.exe = "/bin/true"
	n, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = n.(home)
	if cmd == nil || m.mode != homeList || m.pick != "w" {
		t.Fatal("enter did not run zero workspace new")
	}
}

func TestNewFrames(t *testing.T) {
	m, _ := newHome(t)
	m.nv.root.path = "/a/very/long/path/" + strings.Repeat("x", 120)
	for _, step := range []int{0, 1} {
		if step == 1 {
			m, _ = keys(m, "w", "enter", "/")
		}
		for _, s := range [][2]int{{120, 30}, {80, 24}, {50, 18}} {
			m.w, m.h = s[0], s[1]
			fits(t, "new", m.frame(), s[0], s[1])
		}
	}
}

// enter creates; space ticks; ctrl+s does nothing. Built on the real tree.
func TestNewEnterCreates(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	fresh := func() home {
		return home{exe: "/bin/sh", w: 90, h: 30, mode: homeNew, nv: &newView{name: "w", tree: true, root: newTree(root, root).root}}
	}
	// no tick: enter creates the directory under the cursor
	m := fresh()
	m.nv.refilter()
	n, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatalf("enter with no tick did not create (mode %v)", n.(home).mode)
	}
	// space ticks
	m = fresh()
	m.nv.refilter()
	n, _ = m.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	if len(n.(home).nv.ticked) != 1 {
		t.Fatal("space did not tick")
	}
	// ctrl+s no longer creates
	n, cmd = m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if cmd != nil || n.(home).mode != homeNew {
		t.Fatal("ctrl+s still creates")
	}
}
