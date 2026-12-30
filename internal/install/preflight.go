package install

import (
	"errors"
	"fmt"
	"github.com/Breee/z3r0/internal/core"
	"net"
	"os"
	"os/exec"
	osuser "os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
)

// gatewayPorts is the fixed port and owning unit of each sandbox service.
var gatewayPorts = map[string]struct {
	port int
	unit string
}{
	"podman":          {17670, "openshell-gateway.service"},
	"vm":              {17671, "openshell-gateway-vm.service"},
	"docker-rootless": {17672, "openshell-gateway-docker.service"},
	"docker":          {17673, "openshell-gateway-docker-root.service"},
}

var (
	listenPort = func(port int) (net.Listener, error) {
		return net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	}
	unitPID       = owningUnitPID
	processAtPort = portProcess
	pidRe         = regexp.MustCompile(`pid=([0-9]+)`)
)

// checkPorts refuses a foreign listener before install changes the host. A
// listener owned by the unit install manages is an ordinary reinstall.
func checkPorts(runtimes []string, user, login, identity string, legacy bool) error {
	ou := user
	if ou == "" {
		if b, err := os.ReadFile(coreUserFile); err == nil {
			ou = strings.TrimSpace(string(b))
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("zero install: cannot read %s: %w", coreUserFile, err)
		}
	}
	if ou == "" {
		ou = "zero"
	}
	for _, rt := range runtimes {
		g, ok := gatewayPorts[rt]
		if !ok {
			continue
		}
		unitUser := ou
		if legacy {
			unitUser = "openshell"
		}
		if err := checkPort(g.port, unitUser, g.unit); err != nil {
			return err
		}
	}
	// zero-cp binds the push gate on a fixed port that every sandbox reaches
	// (ADR 0030). A second login user cannot bind it: its zero-cp crash-loops.
	// Refuse here, before install changes the host, unless it is this user's own.
	if err := checkPort(core.GatePort, login, "zero-cp.service"); err != nil {
		return err
	}
	// the MCP and model relays' own ports (#468, ADR 0105)
	for _, p := range core.RelayPorts[1:] {
		if err := checkPort(p, login, "zero-cp.service"); err != nil {
			return err
		}
	}
	if identity == "on" || identity == "" && fileExists("/var/lib/zero/identity/on") {
		if err := checkPort(17680, login, "zero-identity.service"); err != nil {
			return err
		}
	}
	return nil
}

const (
	coreUserFile = "/var/lib/zero/user"
)

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func checkPort(port int, user, unit string) error {
	ln, err := listenPort(port)
	if err == nil {
		return ln.Close()
	}
	if !errors.Is(err, syscall.EADDRINUSE) {
		return fmt.Errorf("zero install: cannot check port %d: %w", port, err)
	}
	pid, process := processAtPort(port)
	if pid != "" && pid == unitPID(user, unit) {
		return nil
	}
	where := ""
	if process != "" {
		where = " by " + process
	}
	owner := "unknown user"
	if pid != "" {
		if fi, e := os.Stat(filepath.Join("/proc", pid)); e == nil {
			if st, ok := fi.Sys().(*syscall.Stat_t); ok {
				owner = strconv.FormatUint(uint64(st.Uid), 10)
				if u, e := osuser.LookupId(owner); e == nil {
					owner = u.Username
				}
			}
		}
	}
	if pid != "" {
		where += " (PID " + pid + ", user " + owner + ")"
	}
	fix := "stop the process that holds the port"
	if pid != "" {
		fix = "stop it: sudo kill " + pid
	}
	if unit == "zero-cp.service" && pid != "" && owner != "unknown user" {
		// systemd restarts that user's zero-cp after a kill: stop the unit itself.
		fix = "stop that user's zero-cp: sudo -u " + owner + " XDG_RUNTIME_DIR=/run/user/$(id -u " + owner + ") systemctl --user stop zero-cp, and sudo loginctl disable-linger " + owner
	}
	if owner == "openshell" {
		where += ", an old install"
		fix = "stop it: sudo systemctl stop user@$(id -u openshell).service && sudo loginctl disable-linger openshell && sudo userdel -r openshell"
	}
	return fmt.Errorf("zero install: port %d is held%s; %s, then run: sudo zero install", port, where, fix)
}

// portProcess asks the kernel socket table who listens. Install runs as root,
// so ss includes processes owned by every user.
func portProcess(port int) (pid, process string) {
	out, err := exec.Command("ss", "-H", "-ltnp", "sport = :"+strconv.Itoa(port)).Output()
	if err != nil {
		return "", ""
	}
	line := strings.TrimSpace(string(out))
	if line == "" {
		return "", ""
	}
	if m := pidRe.FindStringSubmatch(line); len(m) == 2 {
		pid = m[1]
		if exe, err := os.Readlink(filepath.Join("/proc", pid, "exe")); err == nil {
			process = exe
		}
	}
	if process == "" {
		if a := strings.Index(line, `users:(("`); a >= 0 {
			if b := strings.Index(line[a+9:], `"`); b >= 0 {
				process = line[a+9 : a+9+b]
			}
		}
	}
	return pid, process
}

// owningUnitPID asks the service user's manager, never root's manager.
func owningUnitPID(user, unit string) string {
	u, err := osuser.Lookup(user)
	if err != nil {
		return ""
	}
	out, err := exec.Command("sudo", "-u", user, "env", "HOME="+u.HomeDir,
		"XDG_RUNTIME_DIR=/run/user/"+u.Uid, "systemctl", "--user", "show", unit,
		"--property", "MainPID", "--value").Output()
	if err != nil {
		return ""
	}
	pid := strings.TrimSpace(string(out))
	if pid == "0" {
		return ""
	}
	return pid
}

// legacyUser prevents the pre-ADR-0064 install from being re-created by the
// old /usr/local/bin/zero. Its sandboxes are not carried over (ADR 0064).
func legacyInstall(userFile string) (bool, error) {
	b, err := os.ReadFile(userFile)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("zero install: cannot read %s: %w", userFile, err)
	}
	return strings.TrimSpace(string(b)) == "openshell", nil
}

func legacyUser(exe string) error {
	cleanExe := filepath.Clean(exe)
	if cleanExe == "/usr/local/bin/zero" {
		return errors.New("zero install: /usr/local/bin/zero predates the current install and recreates the old openshell user; run the new build: sudo bin/zero install (or make install)")
	}
	return errors.New("zero install: the old openshell user and its sandboxes are not carried over (ADR 0064); stop and remove it: sudo systemctl stop user@$(id -u openshell).service && sudo loginctl disable-linger openshell && sudo userdel -r openshell, then run this install again")
}

// legacyCLI identifies the link made by installs before ADR 0073. Resolving it
// as the host's root-owned OpenShell would otherwise hide the useful fix.
func legacyCLI(path string) error {
	target, err := os.Readlink(path)
	if err != nil || !strings.HasPrefix(target, "/usr/local/lib/zero/openshell-") {
		return nil
	}
	return fmt.Errorf("zero install: %s is an old zero install's link to %s; restore the host's OpenShell: sudo rm %s && uniget install openshell, then run: sudo zero install", path, target, path)
}
