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
		name, cli, gw, problem string
		runtimes               []string
		want                   []string
	}{
		{"recorded and matching", "openshell " + setup.MinVersion, "openshell-gateway " + setup.MinVersion, "", nil,
			[]string{"info  setup: ", "absent, defaults", "(PATH) " + setup.MinVersion, "(found next to the gateway)"}},
		{"versions differ", "openshell " + setup.MinVersion, "openshell-gateway 0.1.10", "differ; install both from the same OpenShell release, then run: sudo zero install", nil, nil},
		{"gateway gone", "openshell " + setup.MinVersion, "", "does not answer; install OpenShell again", nil, nil},
		{"binary not root's", "openshell " + setup.MinVersion, "openshell-gateway " + setup.MinVersion, "is not owned by root; install OpenShell owned by root", nil, nil},
		{"driver missing", "openshell " + setup.MinVersion, "openshell-gateway " + setup.MinVersion, "openshell-driver-podman not in", []string{"podman"}, nil},
		{"newer than tested", "openshell 9.0.0", "openshell-gateway 9.0.0", "", nil, []string{"warn  openshell: OpenShell 9.0.0 is newer than"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			p := setup.Paths{
				CLI: fakeBin(t, dir, "openshell", c.cli), CLIFrom: "PATH",
				Gateway: fakeBin(t, dir, "openshell-gateway", c.gw), GatewayFrom: "PATH",
				DriverDir: dir, DriverDirFrom: "found next to the gateway",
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
			problem := openshellSetup(&out, filepath.Join(dir, "setup.yaml"), record, c.runtimes)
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
	if problem := openshellSetup(&out, "/nonexistent/setup.yaml", filepath.Join(t.TempDir(), "paths"), nil); !strings.Contains(problem, "run: sudo zero install") {
		t.Errorf("no record: problem %q", problem)
	}
}
