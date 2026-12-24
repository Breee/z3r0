package zero

import (
	"slices"
	"testing"
)

func TestTUICommandArgv(t *testing.T) {
	cases := []struct {
		name string
		got  []string
		want []string
	}{
		{"new", cmdWorkspaceNew("w", []string{"/a", "/b"}), []string{"workspace", "new", "w", "/a", "/b"}},
		{"add", cmdWorkspaceAdd("w", []string{"/a"}), []string{"-w", "w", "workspace", "add", "/a"}},
		{"drop", cmdWorkspaceDrop("w", "/a"), []string{"-w", "w", "workspace", "drop", "/a"}},
		{"rename", cmdWorkspaceRename("old", "new"), []string{"workspace", "rename", "old", "new"}},
		{"rm", cmdWorkspaceRm("w"), []string{"-w", "w", "rm", "-y"}},
		{"vscode", cmdVSCode("w"), []string{"-w", "w", "vscode"}},
	}
	for _, c := range cases {
		if !slices.Equal(c.got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, c.got, c.want)
		}
	}
}
