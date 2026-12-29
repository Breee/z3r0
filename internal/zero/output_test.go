package zero

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/workspace"
)

// -o json|yaml prints the same shape as the API (ADR 0097); an unknown value
// is an error, not a silent table.
func TestFormatJSONAndYAML(t *testing.T) {
	v := map[string]string{"name": "app"}
	var out bytes.Buffer
	if err := Format(&out, "json", v); err != nil || !strings.Contains(out.String(), `"name": "app"`) {
		t.Errorf("json: %v %q", err, out.String())
	}
	out.Reset()
	if err := Format(&out, "yaml", v); err != nil || !strings.Contains(out.String(), "name: app") {
		t.Errorf("yaml: %v %q", err, out.String())
	}
	if err := Format(&out, "xml", v); err == nil || !strings.Contains(err.Error(), "json or yaml") {
		t.Errorf("xml accepted: %v", err)
	}
}

// workspace ls reads the config only: no zero-cp is needed for it.
func TestWorkspaceListFromConfig(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	c := &workspace.Config{Workspaces: map[string]*workspace.Workspace{
		"web": {Directories: []string{"/src/web"}},
		"app": {Directories: []string{"/src/app", "/src/lib"}},
	}}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := WorkspaceList(&out, "json"); err != nil {
		t.Fatal(err)
	}
	s := out.String()
	if strings.Index(s, `"app"`) > strings.Index(s, `"web"`) || !strings.Contains(s, `"/src/lib"`) {
		t.Errorf("json not sorted or incomplete:\n%s", s)
	}
	out.Reset()
	if err := WorkspaceList(&out, ""); err != nil || !strings.HasPrefix(out.String(), "app") {
		t.Errorf("plain: %v %q", err, out.String())
	}
}
