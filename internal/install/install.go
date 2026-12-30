package install

import (
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	osuser "os/user"
	"regexp"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/sandbox/openshell"
	"github.com/Breee/z3r0/internal/setup"
)

//go:embed install.sh
var installScript string

// Runtime is a driver zero can set up a sandbox service for.
type Runtime struct {
	Name string
	Text string
}

var runtimeText = map[string]string{
	"podman":          "Podman under a service user, with a list of allowed base systems",
	"docker-rootless": "Docker as the service user, without administrator rights",
	"docker":          "DANGER: the service user gets the root daemon's socket and can control this computer",
	"vm":              "MicroVM sandboxes through OpenShell's VM driver; requires KVM",
}

// candidates lists sandbox services in install order, with the reason a
// driver cannot be used on this host.
func candidates() []Candidate {
	podman := Candidate{Name: "podman"}
	if _, err := exec.LookPath("podman"); err == nil {
		podman.Found = true
	} else {
		podman.Missing = "podman is not in PATH"
	}
	rootless := Candidate{Name: "docker-rootless"}
	if _, err := exec.LookPath("dockerd-rootless.sh"); err != nil {
		rootless.Missing = "dockerd-rootless.sh is not in PATH"
	} else if _, err := exec.LookPath("rootlesskit"); err != nil {
		rootless.Missing = "rootlesskit is not in PATH"
	} else {
		rootless.Found = true
	}
	docker := Candidate{Name: "docker"}
	if _, err := exec.LookPath("docker"); err != nil {
		docker.Missing = "docker is not in PATH"
	} else if _, err := os.Stat("/var/run/docker.sock"); err != nil {
		docker.Missing = "no /var/run/docker.sock"
	} else {
		docker.Found = true
	}
	vm := Candidate{Name: "vm"}
	if _, err := os.Stat("/dev/kvm"); err != nil {
		vm.Missing = "no /dev/kvm"
	} else if _, err := exec.LookPath("mke2fs"); err != nil {
		vm.Missing = "mke2fs is not in PATH"
	} else if _, err := exec.LookPath("debugfs"); err != nil {
		vm.Missing = "debugfs is not in PATH"
	} else {
		vm.Found = true
	}
	return withDrivers([]Candidate{podman, rootless, docker, vm})
}

// withDrivers marks a sandbox service whose OpenShell driver is not installed
// as not usable, so the question and the default offer only what can run.
func withDrivers(list []Candidate) []Candidate {
	s, err := setup.Load(setup.File)
	if err != nil {
		return list
	}
	for i, c := range list {
		if !c.Found {
			continue
		}
		var de *setup.DriverError
		if _, err := s.Resolve(os.Getenv, exec.LookPath, []string{c.Name}); errors.As(err, &de) {
			list[i].Found = false
			list[i].Missing = strings.Join(de.Missing, ", ") + " is not installed"
		}
	}
	return list
}

// Found lists the sandbox services this host can run, in install order.
func Found() []Runtime {
	var out []Runtime
	for _, c := range candidates() {
		if c.Found {
			out = append(out, Runtime{c.Name, runtimeText[c.Name]})
		}
	}
	return out
}

// Install sets up the host (one sandbox service per selected driver) for the user
// who invoked sudo. It must run as root. Every terminal run asks for the drivers;
// flags or the recorded set preselect them. Without a terminal an empty set keeps
// the recorded one, or on a first install takes every safe container runtime found
// (ADR 0061). Empty user keeps the recorded system user name, or `zero`.
// useScreen says whether install shows zero's question and progress screen.
// --plain and nonterminal runs never ask. flags is retained for the caller's
// explicit-selection semantics; it does not suppress the question.
func useScreen(_, plain, terminal bool) bool {
	return terminal && !plain
}

// identity is "on", "off" or empty (keep what the last install chose).
func Install(runtimes []string, user, identity string, plain bool) error {
	// identity.enabled in setup.yaml decides when no flag does (#223).
	if identity == "" {
		identity = configuredIdentity()
	}
	// The screen needs all three: a pipe on stdout (sudo zero install | tee log)
	// must read plain.
	screen := useScreen(len(runtimes) > 0 || identity != "", plain,
		core.IsTerminal(os.Stdin) && core.IsTerminal(os.Stdout) && core.IsTerminal(os.Stderr))
	lu, err := loginUser()
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if user != "" && !usableUser(user, lu) {
		return fmt.Errorf("zero install: %s is not a usable user name", user)
	}
	legacy, err := legacyInstall(coreUserFile)
	if err != nil {
		return err
	}
	if legacy {
		if err := legacyUser(exe); err != nil {
			return err
		}
	}
	// Diagnose the link made by old installs before resolve treats it as the
	// host's OpenShell (ADR 0073).
	if err := legacyCLI("/usr/local/bin/openshell"); err != nil {
		return err
	}
	// OpenShell is the host's (ADR 0073): check it before the question and
	// before anything changes.
	if _, _, _, err := resolve(runtimes); err != nil {
		return err
	}
	first := false
	if _, err := os.Stat("/var/lib/zero/runtimes"); errors.Is(err, os.ErrNotExist) {
		first = true
	}
	if len(runtimes) == 0 {
		runtimes = core.ReadRuntimes(core.RuntimesFile)
	}
	if screen {
		var err error
		runtimes, err = ask(runtimes)
		if err != nil {
			return err
		}
	} else if first && len(runtimes) == 0 {
		// Rootful Docker and MicroVM are only ever set up when asked for explicitly.
		for _, r := range Found() {
			if r.Name != "docker" && r.Name != "vm" {
				runtimes = append(runtimes, r.Name)
			}
		}
	}
	rts := runtimes
	if len(rts) == 0 {
		rts = core.ReadRuntimes(core.RuntimesFile)
	}
	paths, version, warn, err := resolve(rts)
	// An empty identity keeps the recorded choice (the marker file).
	if on := identity == "on" || (identity == "" && core.FileExists(identityMarker)); err == nil && on {
		paths, err = resolveIdentity(paths)
	}
	if err != nil {
		return err
	}
	if warn != "" {
		fmt.Fprintf(os.Stderr, "zero install: warning: %s\n", warn)
	}
	if err := checkPorts(runtimes, user, lu, identity, legacy); err != nil {
		return err
	}
	cmd := exec.Command("sh", "-s", lu, exe, strings.Join(runtimes, " "), user, identity)
	cmd.Stdin = strings.NewReader(installScript)
	cmd.Env = append(os.Environ(), "ZERO_CLI="+paths.CLI, "ZERO_GATEWAY="+paths.Gateway,
		"ZERO_DRIVER_DIR="+paths.DriverDir, "ZERO_OPENSHELL_VERSION="+version,
		"ZERO_SPIRE_SERVER="+paths.SpireServer, "ZERO_SPIRE_AGENT="+paths.SpireAgent, "ZERO_TRUST_DOMAIN="+paths.TrustDomain)
	if paths.External {
		cmd.Env = append(cmd.Env, externalEnv()...)
	}
	if screen {
		err = installScreen(cmd, lu, exe)
	} else {
		err = installPlain(cmd)
	}
	if err != nil {
		// The units may already name the new binaries; the record is written
		// only on success, so a rerun finishes both.
		return err
	}
	if slices.Contains(runtimes, "podman") {
		if err := loginPodman(lu, os.Stdin, os.Stdout, core.IsTerminal(os.Stdin) && core.IsTerminal(os.Stdout)); err != nil {
			return err
		}
	}
	return setup.WritePaths(setup.PathsFile, paths)
}

// versions keeps each binary's answer for this run: resolve runs up to three
// times and a binary that hangs would cost its timeout each time.
var versions = map[string]string{}

func binVersion(bin string) string {
	v, ok := versions[bin]
	if !ok {
		v = openshell.BinVersion(bin)
		versions[bin] = v
	}
	return v
}

// resolve finds and checks the host's OpenShell for these runtimes (ADR 0073)
// and returns its version, plus a warning when it is newer than tested.
func resolve(runtimes []string) (p setup.Paths, version, warn string, err error) {
	s, err := setup.Load(setup.File)
	if err != nil {
		return p, "", "", fmt.Errorf("zero install: %w", err)
	}
	if p, err = s.Resolve(os.Getenv, exec.LookPath, runtimes); err != nil {
		return p, "", "", fmt.Errorf("zero install: %w", err)
	}
	cv, gv := binVersion(p.CLI), binVersion(p.Gateway)
	if warn, err = setup.CheckVersions(cv, gv); err != nil {
		return p, "", "", fmt.Errorf("zero install: %w", err)
	}
	return p, cv, warn, nil
}

// configuredIdentity is "on" or "off" when setup.yaml says identity.enabled,
// else empty (keep what was recorded).
func configuredIdentity() string {
	s, err := setup.Load(setup.File)
	if err != nil || s.Identity.Enabled == nil {
		return ""
	}
	if *s.Identity.Enabled {
		return "on"
	}
	return "off"
}

// externalEnv hands install the external SPIRE server's address and files (#223).
func externalEnv() []string {
	s, err := setup.Load(setup.File)
	if err != nil || s.Identity.External == nil {
		return nil
	}
	e := s.Identity.External
	return []string{"ZERO_SPIRE_EXTERNAL=1", "ZERO_SPIRE_ADDR=" + e.Address, "ZERO_SPIRE_BUNDLE=" + e.Bundle,
		"ZERO_SPIRE_CERT=" + e.AgentCert, "ZERO_SPIRE_KEY=" + e.AgentKey}
}

// identityMarker is the file that says the identity part is on (ADR 0068).
const identityMarker = "/var/lib/zero/identity/on"

// resolveIdentity finds SPIRE for the identity part (#223); it is called only
// when the part is on, so a host without SPIRE installs without identity.
func resolveIdentity(p setup.Paths) (setup.Paths, error) {
	s, err := setup.Load(setup.File)
	if err != nil {
		return p, fmt.Errorf("zero install: %w", err)
	}
	ip, err := s.ResolveIdentity(os.Getenv, exec.LookPath)
	if err != nil {
		return p, fmt.Errorf("zero install: identity: %w", err)
	}
	p.SpireServer, p.SpireServerFrom = ip.SpireServer, ip.SpireServerFrom
	p.SpireAgent, p.SpireAgentFrom = ip.SpireAgent, ip.SpireAgentFrom
	p.TrustDomain = ip.TrustDomain
	p.External = ip.External
	return p, nil
}

// userName is what install accepts as a name for the system user.
var userName = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)

// loginName matches SUDO_USER: a POSIX user name, with an optional trailing $
// for a machine account. Unlike userName it need not be a name useradd takes.
var loginName = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}\$?$`)

// validLogin is the name part of the check, without a directory lookup.
func validLogin(name string) bool { return name != "root" && loginName.MatchString(name) }

// loginUser validates SUDO_USER once: install hands over to that user, so it
// must be a real, non-root account. The login user may be any such account.
func loginUser() (string, error) {
	fail := errors.New("run as: sudo zero install")
	lu := os.Getenv("SUDO_USER")
	if os.Geteuid() != 0 || !validLogin(lu) {
		return "", fail
	}
	u, err := osuser.Lookup(lu)
	if err != nil || u.Uid == "0" {
		return "", fail
	}
	return lu, nil
}

// usableUser reports whether install may create a system user with this name:
// a name useradd takes, not root, and not the login user itself.
func usableUser(name, login string) bool {
	return name != "root" && name != login && userName.MatchString(name)
}

// ask is the driver question on every terminal run. A non-empty selection
// comes from flags or the recorded setup; otherwise safe container runtimes
// are ticked. Rootful Docker and MicroVM are never ticked by default.
func ask(selected []string) ([]string, error) {
	list := candidates()
	found := false
	for _, c := range list {
		found = found || c.Found
	}
	if !found {
		return nil, fmt.Errorf("no sandbox driver found; install podman, rootless Docker or KVM support, then run: sudo zero install")
	}
	m := newAsk(list, 0, 0, selected)
	if _, v, _, err := resolve(nil); err == nil {
		m.version = askClip(v, 16)
	}
	res, err := tea.NewProgram(m).Run()
	if err != nil {
		return nil, err
	}
	a := res.(askModel)
	if a.Canceled() {
		return nil, errors.New("stopped; nothing changed")
	}
	return a.Selected(), nil
}
