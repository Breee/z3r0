package zero

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/sandbox/openshell"
)

func TestInstalledRuntimes(t *testing.T) {
	old := runtimesFile
	runtimesFile = filepath.Join(t.TempDir(), "runtimes")
	t.Cleanup(func() { runtimesFile = old })
	if got := installedRuntimes(); len(got) != 0 {
		t.Fatalf("missing file: %v", got)
	}
	if _, err := chooseRuntime("api", "", "", "", installedRuntimes()); err == nil || !strings.Contains(err.Error(), "no container tool is set up") {
		t.Errorf("missing file: %v", err)
	}
	if err := os.WriteFile(runtimesFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := installedRuntimes(); len(got) != 0 {
		t.Fatalf("empty file: %v", got)
	}
	if got := installedGateways(); len(got) != 0 {
		t.Fatalf("empty gateways: %v", got)
	}
	body := "docker-rootless\n\npodman\nunknown\ndocker-rootless\n"
	if err := os.WriteFile(runtimesFile, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := installedRuntimes(); !slices.Equal(got, []string{"docker-rootless", "podman"}) {
		t.Fatalf("file: %v", got)
	}
	if got := installedGateways(); !slices.Equal(got, []string{"openshell-docker", "openshell"}) {
		t.Fatalf("gateways: %v", got)
	}
	if got := primaryGateway(); got != "openshell-docker" {
		t.Fatalf("primary: %q", got)
	}
	if err := os.WriteFile(runtimesFile, []byte("vm\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := installedGateways(); !slices.Equal(got, []string{openshell.VMGateway}) {
		t.Fatalf("recorded VM gateway: %v", got)
	}
	if _, err := chooseRuntime("api", "", "", "", installedRuntimes()); err == nil || !strings.Contains(err.Error(), "zero up --sandbox-backend vm") {
		t.Errorf("VM is not a container runtime: %v", err)
	}
	s := &Sandbox{gw: openshell.VMGateway}
	if err := s.resolveRuntime(); err != nil {
		t.Errorf("recorded VM cannot start: %v", err)
	}
	if err := os.WriteFile(runtimesFile, []byte("podman\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.resolveRuntime(); err == nil || !strings.Contains(err.Error(), "sudo zero install --vm") {
		t.Errorf("uninstalled VM start: %v", err)
	}
}

func TestChooseRuntime(t *testing.T) {
	all := []string{"podman", "docker-rootless", "docker"}
	cases := []struct {
		name, flag, config, recorded string
		installed                    []string
		want, wantErr                string
	}{
		{name: "default", installed: all, want: "podman"},
		{name: "no podman", installed: []string{"docker-rootless", "docker"}, want: "docker-rootless"},
		{name: "flag wins", flag: "docker", config: "podman", installed: all, want: "docker"},
		{name: "config", config: "docker-rootless", installed: all, want: "docker-rootless"},
		{name: "kept", recorded: "docker", installed: all, want: "docker"},
		{name: "kept with flag", flag: "podman", recorded: "docker", installed: all, wantErr: "workspace api runs on docker; zero rm first to change the sandbox backend"},
		{name: "kept with config", config: "docker", recorded: "podman", installed: all, wantErr: "workspace api runs on podman; zero rm first to change the sandbox backend"},
		{name: "flag not installed", flag: "docker", installed: []string{"podman"}, wantErr: "sandbox backend docker is not set up; run: sudo zero install --docker"},
		{name: "config not installed", config: "docker-rootless", installed: []string{"podman"}, wantErr: "sandbox backend docker-rootless is not set up; run: sudo zero install --docker-rootless"},
		{name: "nothing installed", installed: nil, wantErr: "no container tool is set up; run: sudo zero install"},
		{name: "recorded not installed", recorded: "docker", installed: []string{"podman"}, wantErr: "sandbox backend docker is not set up; run: sudo zero install --docker"},
	}
	for _, c := range cases {
		got, err := chooseRuntime("api", c.flag, c.config, c.recorded, c.installed)
		if c.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("%s: err %v, want %q", c.name, err, c.wantErr)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("%s: got %q, %v; want %q", c.name, got, err, c.want)
		}
	}
}

func TestStateGateway(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "zero-api") // a new workspace has no state dir
	if got := stateGateway(dir, ""); got != openshell.DefaultGateway {
		t.Errorf("empty state: %q", got)
	}
	if got := stateGateway(dir, "docker"); got != openshell.Gateways["docker"] {
		t.Errorf("config: %q", got)
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	// A state dir alone names no gateway; the config decides.
	if got := stateGateway(dir, "docker"); got != openshell.Gateways["docker"] {
		t.Errorf("state dir, config: %q", got)
	}
	os.WriteFile(filepath.Join(dir, "runtime"), []byte("docker-rootless\n"), 0o600)
	if got := stateGateway(dir, "docker"); got != openshell.Gateways["docker-rootless"] {
		t.Errorf("runtime state: %q", got)
	}
	os.WriteFile(filepath.Join(dir, "gateway"), []byte(openshell.VMGateway+"\n"), 0o600)
	if got := stateGateway(dir, "docker"); got != openshell.VMGateway || !isVM(got) {
		t.Errorf("VM state: %q", got)
	}
	if core.DefaultRuntime != "podman" || isVM(openshell.Gateways["podman"]) {
		t.Error("podman is not a container runtime")
	}
}
