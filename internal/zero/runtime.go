package zero

import (
	"fmt"
	"slices"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/sandbox/openshell"
)

// runtimesFile is the runtimes record; tests point it elsewhere.
var runtimesFile = core.RuntimesFile

// installedRuntimes reads the runtimes set up on this machine, in the order
// written by install. A missing or empty file says nothing is set up.
func installedRuntimes() []string { return core.ReadRuntimes(runtimesFile) }

// primaryGateway is the gateway to use where one gateway stands for the host.
func primaryGateway() string {
	if rts := installedRuntimes(); len(rts) > 0 {
		return openshell.Gateways[rts[0]]
	}
	return openshell.DefaultGateway
}

// installedGateways is every gateway install set up to hold sandboxes.
func installedGateways() []string {
	var out []string
	for _, rt := range installedRuntimes() {
		out = append(out, openshell.Gateways[rt])
	}
	return out
}

// chooseRuntime picks the sandbox backend of a workspace. A sandbox that exists
// keeps the backend recorded in its state; a flag or config cannot move it. A
// new sandbox takes the flag, else the config, else podman when it is installed,
// else the first installed container backend. vm is never a default.
func chooseRuntime(name, flag, configured, recorded string, installed []string) (string, error) {
	installed = slices.DeleteFunc(slices.Clone(installed), func(rt string) bool {
		return !slices.Contains(core.Runtimes, rt)
	})
	if len(installed) == 0 {
		return "", fmt.Errorf("no container tool is set up; run: sudo zero install, or use a MicroVM with: zero up --sandbox-backend vm")
	}
	want := flag
	if want == "" {
		want = configured
	}
	if recorded != "" {
		if want != "" && want != recorded {
			return "", fmt.Errorf("workspace %s runs on %s; zero rm first to change the sandbox backend", name, recorded)
		}
		want = recorded
	}
	if want == "" {
		containers := slices.DeleteFunc(slices.Clone(installed), func(rt string) bool { return rt == "vm" })
		if len(containers) == 0 {
			return "", fmt.Errorf("no container tool is set up; run: sudo zero install, or use a MicroVM with: zero up --sandbox-backend vm")
		}
		want = core.DefaultRuntime
		if !slices.Contains(containers, want) {
			want = containers[0]
		}
	}
	if !slices.Contains(installed, want) {
		return "", fmt.Errorf("sandbox backend %s is not set up; run: sudo zero install --%s", want, want)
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
	if g, ok := openshell.Gateways[configured]; ok {
		return g
	}
	return openshell.DefaultGateway
}

// isVM reports whether gw is the MicroVM gateway. The other gateways hold
// containers and all support the read-only input mount.
func isVM(gw string) bool { return gw == openshell.VMGateway }
