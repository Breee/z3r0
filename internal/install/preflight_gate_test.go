package install

import (
	"github.com/Breee/z3r0/internal/core"
	"net"
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// #454: a second login user cannot bind the gate port that zero-cp needs; install
// must refuse before it changes the host, and name the owner.
func TestCheckPortsRefusesForeignGatePort(t *testing.T) {
	oldListen, oldProcess, oldPID := listenPort, processAtPort, unitPID
	defer func() { listenPort, processAtPort, unitPID = oldListen, oldProcess, oldPID }()
	listenPort = func(int) (net.Listener, error) {
		return nil, &net.OpError{Err: &os.SyscallError{Syscall: "bind", Err: syscall.EADDRINUSE}}
	}
	processAtPort = func(int) (string, string) { return "999", "/usr/bin/zero-cp" }
	unitPID = func(string, string) string { return "" }
	err := checkPorts(nil, "zero", "alice", "off", false)
	if err == nil || !strings.Contains(err.Error(), "port "+strconv.Itoa(core.GatePort)+" is held") {
		t.Fatalf("second user with the gate port taken: %v", err)
	}
}

// The login user's own zero-cp holding the gate port is a reinstall, not a conflict.
func TestCheckPortsAllowsOwnZeroCP(t *testing.T) {
	oldListen, oldProcess, oldPID := listenPort, processAtPort, unitPID
	defer func() { listenPort, processAtPort, unitPID = oldListen, oldProcess, oldPID }()
	listenPort = func(int) (net.Listener, error) {
		return nil, &net.OpError{Err: &os.SyscallError{Syscall: "bind", Err: syscall.EADDRINUSE}}
	}
	processAtPort = func(int) (string, string) { return "555", "/usr/bin/zero-cp" }
	unitPID = func(user, unit string) string {
		if user == "alice" && unit == "zero-cp.service" {
			return "555"
		}
		return ""
	}
	if err := checkPorts(nil, "zero", "alice", "off", false); err != nil {
		t.Fatalf("own zero-cp: %v", err)
	}
}
