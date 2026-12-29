package zero

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/setup"
)

func fakeBin(t *testing.T, dir, name, out string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	body := "#!/bin/sh\necho '" + out + "'\n"
	if out == "" {
		body = "#!/bin/sh\nexit 1\n"
	}
	if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestOpenshellSetup(t *testing.T) {
	old := trustedPath
	t.Cleanup(func() { trustedPath = old })
	cases := []struct {
		name, cli, daemon, problem string
		want                       []string
	}{
		{"recorded and matching", "openshell " + setup.MinVersion, "openshelld " + setup.MinVersion, "", []string{"info  setup: ", "absent, defaults", "info  openshelld ", "(PATH) " + setup.MinVersion}},
		{"versions differ", "openshell " + setup.MinVersion, "openshelld 0.1.14", "differ; install both from the same OpenShell release, then run: sudo zero install", nil},
		{"daemon gone", "openshell " + setup.MinVersion, "", "does not answer; install OpenShell again", nil},
		{"binary not root's", "openshell " + setup.MinVersion, "openshelld " + setup.MinVersion, "is not owned by root; install OpenShell owned by root", nil},
		{"older than minimum", "openshell 0.1.14", "openshelld 0.1.14", "older than " + setup.MinVersion, nil},
		{"newer than tested", "openshell 9.0.0", "openshelld 9.0.0", "", []string{"warn  openshell: OpenShell 9.0.0 is newer than"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			p := setup.Paths{
				CLI: fakeBin(t, dir, "openshell", c.cli), CLIFrom: "PATH",
				Daemon: fakeBin(t, dir, "openshelld", c.daemon), DaemonFrom: "PATH",
			}
			record := filepath.Join(dir, "paths")
			if err := setup.WritePaths(record, p); err != nil {
				t.Fatal(err)
			}
			trustedPath = func(string) error { return nil }
			if c.name == "binary not root's" {
				trustedPath = func(p string) error { return errors.New(p + " is not owned by root") }
			}
			var out strings.Builder
			problem := openshellSetup(&out, filepath.Join(dir, "setup.yaml"), record)
			if c.problem == "" && problem != "" || c.problem != "" && !strings.Contains(problem, c.problem) {
				t.Fatalf("problem %q, want %q", problem, c.problem)
			}
			for _, w := range c.want {
				if !strings.Contains(out.String(), w) {
					t.Errorf("output lacks %q:\n%s", w, out.String())
				}
			}
		})
	}
	var out strings.Builder
	if problem := openshellSetup(&out, "/nonexistent/setup.yaml", filepath.Join(t.TempDir(), "paths")); !strings.Contains(problem, "run: sudo zero install") {
		t.Errorf("no record: problem %q", problem)
	}
}
