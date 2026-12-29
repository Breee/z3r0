package main

import (
	"io"
	"slices"
	"testing"
)

// ADR 0097: the top level has the daily verbs; the old names are gone (no
// aliases, no shims) and their use is refused.
func TestCommandLayout(t *testing.T) {
	root := newRoot()
	var names []string
	for _, c := range root.Commands() {
		names = append(names, c.Name())
	}
	for _, want := range []string{"up", "opencode", "vscode", "copilot", "claude", "run", "ps", "logs", "down", "rm", "workspace", "auth", "install", "uninstall", "completion"} {
		if !slices.Contains(names, want) {
			t.Errorf("top-level %s missing; have %v", want, names)
		}
	}
	for _, gone := range []string{"ls", "status", "web", "attach", "code", "pause"} {
		if slices.Contains(names, gone) {
			t.Errorf("%s is still a command; ADR 0097 removes it", gone)
		}
	}
	ws, _, err := root.Find([]string{"workspace"})
	if err != nil {
		t.Fatal(err)
	}
	var sub []string
	for _, c := range ws.Commands() {
		sub = append(sub, c.Name())
	}
	slices.Sort(sub)
	if want := []string{"add", "create", "drop", "inspect", "ls", "rename", "rm"}; !slices.Equal(sub, want) {
		t.Errorf("workspace verbs = %v, want %v", sub, want)
	}
	for _, c := range ws.Commands() {
		if c.Name() == "rename" && c.Args(c, []string{"a", "b"}) == nil {
			t.Error("rename takes one name: the workspace is -w")
		}
		if c.Name() == "rm" && c.Args(c, []string{"x"}) == nil {
			t.Error("rm takes no name: the workspace is -w")
		}
	}
}

func TestRemovedNamesAreUnknown(t *testing.T) {
	for _, old := range []string{"status", "ls", "web", "attach", "code", "pause"} {
		c, _, err := newRoot().Find([]string{old})
		if err == nil && c.Name() == old {
			t.Errorf("%s still resolves to a command", old)
		}
	}
}

func TestCompletionShells(t *testing.T) {
	for _, sh := range []string{"bash", "zsh", "fish"} {
		root := newRoot()
		root.SetOut(io.Discard)
		root.SetArgs([]string{"completion", sh})
		if err := root.Execute(); err != nil {
			t.Errorf("completion %s: %v", sh, err)
		}
	}
}
