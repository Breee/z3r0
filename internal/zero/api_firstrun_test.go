package zero

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/workspace"
)

// TestAPIFirstRunPlan: the server computes the first run of a workspace whose
// repository has a go.mod: the Go presets are offered and ticked by default,
// the default permissions are ticked, the optional ones are not, and the
// proposal is the policy lines the approval shows.
func TestAPIFirstRunPlan(t *testing.T) {
	name, _ := startFirstRunServer(t)
	id := idOf(name)
	w := call(t, "GET", "/v1/workspaces/"+id+"/first-run", nil, nil)
	if w.Code != 200 {
		t.Fatalf("first-run: %d %s", w.Code, w.Body.String())
	}
	var fr FirstRun
	if err := json.Unmarshal(w.Body.Bytes(), &fr); err != nil {
		t.Fatal(err)
	}
	if !fr.Needed {
		t.Fatalf("needed = false for a workspace with no policy: %s", w.Body.String())
	}
	var goMod bool
	for _, p := range fr.Presets {
		if p.Name == "Go modules" {
			goMod = p.Default && len(p.Hosts) > 0
		}
	}
	if !goMod {
		t.Fatalf("Go modules preset not offered: %+v", fr.Presets)
	}
	var optionalOff, defaultOn bool
	for _, c := range fr.Caps {
		if c.Key == "ci.run" && !c.Default {
			optionalOff = true
		}
		if c.Key == "git.read" && c.Default {
			defaultOn = true
		}
	}
	if !optionalOff || !defaultOn {
		t.Fatalf("permissions: optional off %v, default on %v: %+v", optionalOff, defaultOn, fr.Caps)
	}
	if len(fr.Policy) == 0 || fr.Titles.CapsTitle == "" {
		t.Fatalf("no proposal or titles: %+v", fr)
	}
}

// TestAPIFirstRunPreviewRefusesForbiddenPermission: a choice the policy does not
// allow (a capability outside the known list) is a 400 with the reason, and
// nothing is written.
func TestAPIFirstRunPreviewRefusesForbiddenPermission(t *testing.T) {
	name, _ := startFirstRunServer(t)
	id := idOf(name)
	w := call(t, "POST", "/v1/workspaces/"+id+"/first-run/preview", strings.NewReader(`{"presets":[],"capabilities":["root.everything"]}`), nil)
	if w.Code != 400 {
		t.Fatalf("forbidden permission: %d %s", w.Code, w.Body.String())
	}
}

// TestAPIFirstRunPreviewShowsTheChoice: the preview is the policy the choice
// would write: the ticked host and permission are in it, the unticked preset is not.
func TestAPIFirstRunPreviewShowsTheChoice(t *testing.T) {
	name, _ := startFirstRunServer(t)
	id := idOf(name)
	w := call(t, "POST", "/v1/workspaces/"+id+"/first-run/preview", strings.NewReader(`{"presets":["Go modules"],"capabilities":["git.read"]}`), nil)
	if w.Code != 200 {
		t.Fatalf("preview: %d %s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	if !strings.Contains(body, "proxy.golang.org") || !strings.Contains(body, "git.read") {
		t.Fatalf("preview misses the choice: %s", body)
	}
	if strings.Contains(body, "pypi.org") {
		t.Fatalf("preview has a host that was not ticked: %s", body)
	}
}

// TestAPIFirstRunPreviewRefusesUnknownPreset: a package source the server does
// not know is a 400, not dropped without a word.
func TestAPIFirstRunPreviewRefusesUnknownPreset(t *testing.T) {
	name, _ := startFirstRunServer(t)
	id := idOf(name)
	w := call(t, "POST", "/v1/workspaces/"+id+"/first-run/preview", strings.NewReader(`{"presets":["Cobol"],"capabilities":["git.read"]}`), nil)
	if w.Code != 400 {
		t.Fatalf("unknown preset: %d %s", w.Code, w.Body.String())
	}
}

// TestAPIFirstRunWritesNothing: the plan and the preview leave the workspace
// policy on disk as it was; only the operation writes it.
func TestAPIFirstRunWritesNothing(t *testing.T) {
	name, _ := startFirstRunServer(t)
	id := idOf(name)
	before := policyFileState(t)
	call(t, "GET", "/v1/workspaces/"+id+"/first-run", nil, nil)
	call(t, "POST", "/v1/workspaces/"+id+"/first-run/preview", strings.NewReader(`{"presets":["Go modules"],"capabilities":["git.read"]}`), nil)
	if after := policyFileState(t); after != before {
		t.Fatalf("a read changed the config:\n before %s\n after  %s", before, after)
	}
}

// policyFileState is the content of the config files, to compare before and after.
func policyFileState(t *testing.T) string {
	t.Helper()
	var b strings.Builder
	for _, p := range []string{workspace.Path(), workspace.LocalPath()} {
		data, _ := os.ReadFile(p)
		b.WriteString(p + "\n" + string(data))
	}
	return b.String()
}
