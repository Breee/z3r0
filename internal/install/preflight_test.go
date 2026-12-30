package install

import (
	"errors"
	"fmt"
	"github.com/Breee/z3r0/internal/core"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

func TestPortFree(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	if err := checkPort(port, "zero", "openshell-gateway.service"); err != nil {
		t.Fatal(err)
	}
}

func TestPortListenerRefused(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	old := processAtPort
	processAtPort = func(int) (string, string) { return strconv.Itoa(os.Getpid()), "other-gateway" }
	defer func() { processAtPort = old }()
	err = checkPort(port, "zero", "openshell-gateway.service")
	if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("port %d is held by other-gateway (PID %d", port, os.Getpid())) {
		t.Fatalf("checkPort = %v", err)
	}
	if !strings.Contains(err.Error(), "sudo kill "+strconv.Itoa(os.Getpid())) {
		t.Fatalf("no fix in %v", err)
	}
}

func TestPortOwnedByGatewayAllowed(t *testing.T) {
	oldListen, oldProcess, oldPID := listenPort, processAtPort, unitPID
	defer func() { listenPort, processAtPort, unitPID = oldListen, oldProcess, oldPID }()
	listenPort = func(int) (net.Listener, error) {
		return nil, &net.OpError{Err: &os.SyscallError{Syscall: "bind", Err: syscall.EADDRINUSE}}
	}
	processAtPort = func(int) (string, string) { return "4321", "/usr/bin/openshell-gateway" }
	unitPID = func(user, unit string) string {
		if user != "zero" || unit != "openshell-gateway.service" {
			t.Errorf("owningUnitPID(%q, %q)", user, unit)
		}
		return "4321"
	}
	if err := checkPort(17670, "zero", "openshell-gateway.service"); err != nil {
		t.Fatal(err)
	}
}

func TestPortLegacyUserDoesNotOwnCurrentGateway(t *testing.T) {
	oldListen, oldProcess, oldPID := listenPort, processAtPort, unitPID
	defer func() { listenPort, processAtPort, unitPID = oldListen, oldProcess, oldPID }()
	listenPort = func(port int) (net.Listener, error) {
		// the zero-cp relay ports are free (#468, ADR 0105)
		for _, p := range core.RelayPorts {
			if port == p {
				return net.Listen("tcp4", "127.0.0.1:0")
			}
		}
		return nil, &net.OpError{Err: &os.SyscallError{Syscall: "bind", Err: syscall.EADDRINUSE}}
	}
	processAtPort = func(port int) (string, string) {
		for _, p := range core.RelayPorts {
			if port == p {
				return "", ""
			}
		}
		return "4321", "openshell-gateway"
	}
	unitPID = func(user, _ string) string {
		if user == "zero" {
			return "4321"
		}
		return ""
	}
	if err := checkPorts([]string{"podman"}, "", "login", "off", false); err != nil {
		t.Fatalf("current gateway = %v", err)
	}
	if err := checkPorts([]string{"podman"}, "", "login", "off", true); err == nil {
		t.Fatal("legacy record must not claim the current user's gateway")
	}
}

func TestPortCheckFailureIsNotOccupied(t *testing.T) {
	old := listenPort
	defer func() { listenPort = old }()
	listenPort = func(int) (net.Listener, error) { return nil, errors.New("network unavailable") }
	if err := checkPort(17670, "zero", "openshell-gateway.service"); err == nil || !strings.Contains(err.Error(), "cannot check port") {
		t.Fatalf("checkPort = %v", err)
	}
}

func TestCheckPortsSelectedRuntimes(t *testing.T) {
	old := listenPort
	defer func() { listenPort = old }()
	var ports []int
	listenPort = func(port int) (net.Listener, error) {
		ports = append(ports, port)
		return nil, fmt.Errorf("stop at %d", port)
	}
	if err := checkPorts([]string{"podman", "vm"}, "zero", "login", "off", false); err == nil {
		t.Fatal("expected a check failure")
	}
	if fmt.Sprint(ports) != "[17670]" {
		t.Fatalf("checked %v", ports)
	}
}

func TestLegacyUser(t *testing.T) {
	file := filepath.Join(t.TempDir(), "user")
	legacy, err := legacyInstall(file)
	if err != nil || legacy {
		t.Fatalf("absent record: %v, %v", legacy, err)
	}
	if err := os.WriteFile(file, []byte("openshell\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	legacy, err = legacyInstall(file)
	if err != nil || !legacy {
		t.Fatalf("old record: %v, %v", legacy, err)
	}
	err = legacyUser("/usr/local/bin/zero")
	if err == nil || !strings.Contains(err.Error(), "sudo bin/zero install") {
		t.Fatalf("old binary = %v", err)
	}
	err = legacyUser("/work/bin/zero")
	if err == nil || !strings.Contains(err.Error(), "systemctl stop user@") {
		t.Fatalf("old user = %v", err)
	}
	if err := os.WriteFile(file, []byte("zero\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	legacy, err = legacyInstall(file)
	if err != nil || legacy {
		t.Fatalf("new record: %v, %v", legacy, err)
	}
}

func TestLegacyCLI(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "openshell")
	if err := os.Symlink("/usr/local/lib/zero/openshell-0.1.8/openshell", path); err != nil {
		t.Fatal(err)
	}
	err := legacyCLI(path)
	if err == nil || !strings.Contains(err.Error(), "uniget install openshell") {
		t.Fatalf("legacyCLI = %v", err)
	}
}

func TestInstallChecksOldUserBeforeChanges(t *testing.T) {
	old := strings.Index(installScript, "the old user openshell")
	mutation := strings.Index(installScript, "useradd -m")
	if old < 0 || mutation < 0 || old > mutation {
		t.Fatalf("old user hint at %d, first user creation at %d", old, mutation)
	}
	if strings.Contains(installScript, "rm -f /usr/local/bin/openshell") {
		t.Fatal("install still removes the host's OpenShell link")
	}
}
