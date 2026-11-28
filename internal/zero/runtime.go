package zero

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/sandbox/openshell"
)

// runtimesFile is written by `zero install`, one runtime name per line.
var runtimesFile = "/var/lib/zero/runtimes"

// installedRuntimes reads the runtimes set up on this machine, in the order
// written by install. A missing file is an install from before ADR 0061: only
// podman was set up, on the gateway openshell. An existing empty file says
// nothing is set up.
func installedRuntimes() []string {
	b, err := os.ReadFile(runtimesFile)
	if err != nil {
		return []string{core.DefaultRuntime}
	}
	var out []string
	for _, line := range strings.Split(string(b), "\n") {
		rt := strings.TrimSpace(line)
		if slices.Contains(core.Runtimes, rt) && !slices.Contains(out, rt) {
			out = append(out, rt)
		}
	}
	return out
}

// primaryGateway is the gateway to use where one gateway stands for the host.
func primaryGateway() string {
	if rts := installedRuntimes(); len(rts) > 0 {
		return openshell.Gateways[rts[0]]
	}
	return openshell.DefaultGateway
}

// installedGateways is every gateway that holds sandboxes, plus the VM gateway.
func installedGateways() []string {
	var out []string
	for _, rt := range installedRuntimes() {
		out = append(out, openshell.Gateways[rt])
	}
	return append(out, openshell.VMGateway)
}

// chooseRuntime picks the runtime of a workspace. A sandbox that exists keeps
// the runtime recorded in its state; a flag or config cannot move it. A new
// sandbox takes the flag, else the config, else podman when it is installed,
// else the first installed runtime.
func chooseRuntime(name, flag, configured, recorded string, installed []string) (string, error) {
	if len(installed) == 0 {
		return "", fmt.Errorf("no runtime is set up; run: sudo zero install")
	}
	want := flag
	if want == "" {
		want = configured
	}
	if recorded != "" {
		if want != "" && want != recorded {
			return "", fmt.Errorf("workspace %s runs on %s; zero rm first to change the runtime", name, recorded)
		}
		want = recorded
	}
	if want == "" {
		want = core.DefaultRuntime
		if !slices.Contains(installed, want) {
			want = installed[0]
		}
	}
	if !slices.Contains(installed, want) {
		return "", fmt.Errorf("runtime %s is not set up; run: sudo zero install --%s", want, want)
	}
	return want, nil
}

// stateGateway is the gateway of a sandbox from its state and the workspace
// config. State wins: it records where an existing sandbox runs.
func stateGateway(dir, configured string) string {
	if gw := readState(dir, "gateway"); gw != "" {
		return gw
	}
	if g, ok := openshell.Gateways[readState(dir, "runtime")]; ok {
		return g
	}
	if core.FileExists(dir) {
		// An old sandbox has no runtime state: it runs on podman.
		return openshell.DefaultGateway
	}
	if g, ok := openshell.Gateways[configured]; ok {
		return g
	}
	return openshell.DefaultGateway
}

// isVM reports whether gw is the MicroVM gateway. The other gateways hold
// containers and all support the read-only input mount.
func isVM(gw string) bool { return gw == openshell.VMGateway }
