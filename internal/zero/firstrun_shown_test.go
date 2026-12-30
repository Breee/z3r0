package zero

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/workspace"
)

// TestFirstRunWritesWhatWasShown is the security property of the first run:
// the user approves what they saw. The policy sent with up is the one the
// question shows, and after a yes the file holds exactly that policy. A
// different choice sent with the same up is never written.
func TestFirstRunWritesWhatWasShown(t *testing.T) {
	name, _ := startFirstRunServer(t)
	sent := &PolicyOf{Capabilities: []string{"git.read"}, Allow: []string{"proxy.golang.org"}}

	var shown []string
	out, err := doAction("up", name, UpRequest{Policy: sent}, func(op Operation) bool {
		if op.Result != nil && op.Result.Kind == "first_run" {
			shown = append(shown, op.Result.Lines...)
		}
		return true
	}, func(string) {})
	if err != nil {
		t.Fatalf("up: %v (%s)", err, out)
	}
	if len(shown) == 0 {
		t.Fatal("the question showed no policy")
	}
	written := policyOf(t, name)
	if !slices.Equal(written.Capabilities, sent.Capabilities) {
		t.Fatalf("written capabilities %v, sent %v", written.Capabilities, sent.Capabilities)
	}
	text := strings.Join(shown, "\n")
	for _, c := range written.Capabilities {
		if !strings.Contains(text, c) {
			t.Errorf("the question did not show %q, which was written: %s", c, text)
		}
	}
	if !strings.Contains(text, "proxy.golang.org") {
		t.Errorf("the question did not show the host that was sent: %s", text)
	}
	if !slices.Equal(written.Network.Allow, sent.Allow) {
		t.Fatalf("written hosts %v, sent %v", written.Network.Allow, sent.Allow)
	}
}

// TestFirstRunSecondRunStartsAtOnce: once the server has written the policy,
// the screen does not ask again; the start goes straight through.
func TestFirstRunSecondRunStartsAtOnce(t *testing.T) {
	name, ups := startFirstRunServer(t)
	if out, err, asked := drive(t, name, true); err != nil || !slices.Equal(asked, []string{"first_run"}) {
		t.Fatalf("first run: %v %v %s", err, asked, out)
	}
	if *ups != 1 {
		t.Fatalf("sandbox up %d times after the first run", *ups)
	}
	if _, err, asked := drive(t, name, true); err != nil || len(asked) != 0 {
		t.Fatalf("second run asked again: %v %v", err, asked)
	}
}

// TestFirstRunPlanChangeKeepsWhatWasShown: the plan can change between the
// preview and the up (a go.mod appears). The sent policy is still the one
// shown and the one written: the server does not re-plan a sent policy. A plan
// change never adds a permission the user did not see.
func TestFirstRunPlanChangeKeepsWhatWasShown(t *testing.T) {
	name, _ := startFirstRunServer(t)
	sent := &PolicyOf{Capabilities: []string{"git.read"}, Allow: []string{"proxy.golang.org"}}

	// the repo gains a Python project between preview and up: a different plan
	c, err := workspace.Load()
	if err != nil {
		t.Fatal(err)
	}
	repo := c.Workspaces[name].Directories[0]
	if err := os.WriteFile(filepath.Join(repo, "requirements.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var shown []string
	if _, err := doAction("up", name, UpRequest{Policy: sent}, func(op Operation) bool {
		if op.Result != nil {
			shown = append(shown, op.Result.Lines...)
		}
		return true
	}, func(string) {}); err != nil {
		t.Fatalf("up: %v", err)
	}
	written := policyOf(t, name)
	if !slices.Equal(written.Capabilities, sent.Capabilities) {
		t.Fatalf("a plan change altered the written permissions: %v, sent %v", written.Capabilities, sent.Capabilities)
	}
	if strings.Contains(strings.Join(shown, "\n"), "pypi.org") {
		t.Fatalf("the question showed a host the user did not choose: %v", shown)
	}
	if !slices.Equal(written.Network.Allow, sent.Allow) {
		t.Fatalf("a plan change altered the written hosts: %v, sent %v", written.Network.Allow, sent.Allow)
	}
}
