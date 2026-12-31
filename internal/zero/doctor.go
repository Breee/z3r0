package zero

import (
	"bytes"
	"errors"
	"fmt"
	"github.com/Breee/z3r0/internal/model/litellmauth"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/doctor"
	"github.com/Breee/z3r0/internal/forge/gitlab"
	"github.com/Breee/z3r0/internal/model/litellmext"
	"github.com/Breee/z3r0/internal/sandbox/openshell"
	"github.com/Breee/z3r0/internal/setup"
	"github.com/Breee/z3r0/internal/workspace"
)

// Doctor checks the host setup and, inside a git repo, the GitLab project settings.
// It only reads; every failed check names the fix.
func Doctor(out io.Writer) error {
	fails := 0
	check := func(name string, problem string) {
		if problem == "" {
			fmt.Fprintf(out, "ok    %s\n", name)
			return
		}
		fails++
		fmt.Fprintf(out, "FAIL  %s: %s\n", name, problem)
	}

	fmt.Fprintf(out, "zero %s\n", Version())

	// The gateway state belongs to the dedicated user; only root can read it.
	if os.Getuid() == 0 {
		check("credential store", credentialStore())
		// the gateway's podman is the one that builds sandbox images (#540)
		if line := serviceCrunLine(gatewayPodmanInfo); line != "" {
			fmt.Fprintln(out, line)
		}
		fmt.Fprintln(out, "skip  all other checks: run `zero doctor` without sudo")
		if fails > 0 {
			return fmt.Errorf("%d check(s) failed", fails)
		}
		return nil
	}
	fmt.Fprintln(out, "skip  credential store: run `sudo zero doctor`")
	fmt.Fprintln(out, "skip  service podman OCI runtime: run `sudo zero doctor`")

	if problem := openshellSetup(out, setup.File, setup.PathsFile, installedRuntimes()); problem != "" {
		check("openshell", problem)
	} else {
		check("openshell", "")
		// One block per installed runtime: each gateway is asked by name.
		for _, rt := range installedRuntimes() {
			gw := openshell.Gateways[rt]
			name := "container tool " + rt + ": sandbox service " + gw
			if rt == "vm" {
				name = "MicroVM: sandbox service " + gw
			}
			drv, err := openshell.For(gw).ComputeDriverOf()
			if err != nil {
				check(name, "does not answer: "+err.Error()+"; start it again: sudo zero install")
				continue
			}
			if problem := doctor.DriverProblem(rt, drv); problem != "" {
				check(name, problem)
				continue
			}
			check(name, "")
			if rt == "docker" && gatewayInDockerGroup() {
				fmt.Fprintln(out, "warn  container tool docker: user "+core.SystemUser()+" can use the root daemon and control this computer; podman or rootless Docker is safer: sudo zero install --podman")
			}
		}
	}
	if line := podmanCrunLine(); line != "" {
		fmt.Fprintln(out, line)
	}
	if prob := podmanNetworkProblem(); prob != "" {
		fmt.Fprintln(out, "FAIL  container tool podman network: "+prob)
	}
	if slices.Contains(installedRuntimes(), "podman") {
		loginPodmanChecks(check)
	}
	check("sandbox service user", gatewayUser())
	check("access key", clientKey())
	if gateUp() {
		// The gate answers on a fixed port, so another login user's zero-cp
		// can answer for this one. Pass only when this user's unit is running.
		check("zero-cp", zeroCPOwnProblem(unitState(serveUnit)))
		// the build zero-cp runs: a mismatch is a FAIL with the fix, not a refusal,
		// so doctor still runs (every other command refuses it, see apiDo)
		check("zero-cp build", zeroCPBuildProblem())
		// the MCP relay's listener (#468) is zero-cp's too: it must answer
		check("zero-cp MCP relay", relayProblem(mcpPort, "MCP relay"))
		check("zero-cp model relay", relayProblem(llmPort, "model relay"))
	} else {
		check("zero-cp", "not running: systemctl --user start zero-cp (or zero up)")
	}
	if identityOn() {
		check("identity part", identityProblem())
		agentsCheck(out, os.Getuid() == 0, check)
	} else {
		fmt.Fprintln(out, "na    identity part: off; to turn it on: sudo zero install --identity")
	}

	c, cerr := loadConfig()
	switch {
	case cerr != nil:
		// The model sign-in depends on the config; without it, say so and do not
		// guess (a config that does not load is not "no proxy", #449).
		check("config", cerr.Error())
	case hostLoginNeeded(c):
		check("model sign-in", modelLogin())
	default:
		fmt.Fprintln(out, "na    model sign-in: every workspace uses the AI model service")
	}
	if c != nil && c.LiteLLM != "" {
		dir := litellmext.DefaultDir(core.StateRoot())
		var mp core.ModelProvider = litellmext.Proxy{Endpoint: c.LiteLLM, Dir: dir}
		for _, k := range mp.Check() {
			check(k.Name, k.Problem)
		}
		if litellmauth.PlaintextFor(dir, c.LiteLLM) {
			fmt.Fprintf(out, "warn  PlaintextLogin: LiteLLM sign-in for %s is stored in a 0600 file (--insecure-storage); fix: zero auth login litellm --endpoint %s\n", c.LiteLLM, c.LiteLLM)
		}
	}

	if top := gitTop(); top != "" {
		remote, _ := core.Sh("git", "-C", top, "remote", "get-url", "origin")
		f, path := forgeFor(remote)
		if g, ok := f.(gitlab.Forge); ok && g.LoggedIn() == nil && g.PlaintextLogin() {
			fmt.Fprintf(out, "warn  GitLab sign-in for %s is stored in plain text; fix: zero auth login --hostname %s\n", g.HostName, g.HostName)
		}
		if f == nil {
			fmt.Fprintf(out, "na    GitLab: %s\n", doctor.NoForgeHere(remote))
		} else if err := f.LoggedIn(); err != nil {
			check("GitLab sign-in", err.Error())
		} else {
			if admin, aerr := f.AdminRights(); admin {
				fmt.Fprintf(out, "warn  %s\n", f.AdminWarning())
				if aerr != nil {
					fmt.Fprintf(out, "warn  %s\n", aerr.Error())
				}
			}
			if missing, err := f.Guardrails(path); err != nil {
				check("GitLab project settings in "+path, err.Error())
			} else {
				check("GitLab project settings in "+path, strings.Join(missing, "; "))
			}
		}
	}
	if fails > 0 {
		return fmt.Errorf("%d check(s) failed", fails)
	}
	return nil
}

// identityProblem says what is wrong with the identity part (ADR 0068): its
// server must answer and every installed runtime needs its agent.
func identityProblem() string {
	if _, err := spire("healthcheck"); err != nil {
		return "the identity server does not answer; run: sudo zero install --identity"
	}
	for _, rt := range installedRuntimes() {
		if rt == "vm" {
			continue
		}
		if _, err := identityAgent(rt); err != nil {
			return err.Error()
		}
	}
	return ""
}

// agentsCheck is the agents' line of doctor. Root runs the healthchecks; any
// other user only gets a skip line, never a FAIL or an ok: the sockets are not
// readable for them, so they cannot know the agents are healthy.
func agentsCheck(out io.Writer, root bool, check func(name, problem string)) {
	if !root {
		fmt.Fprintln(out, "skip  identity agents: run `sudo zero doctor`")
		return
	}
	check("identity agents", agentsProblem())
}

// agentsProblem runs each installed agent's healthcheck. Only root can reach
// the agents' sockets, so doctor calls it on the root path alone; zero up and
// the status probe never do.
func agentsProblem() string {
	for _, rt := range installedRuntimes() {
		if rt == "vm" {
			continue
		}
		if err := agentHealthy(rt); err != nil {
			return err.Error()
		}
	}
	return ""
}

// credentialStore fails unless every running sandbox service has an owner-only
// key-encryption key and no plain GitLab or Copilot access in its state.
func credentialStore() string {
	procs, _ := filepath.Glob("/proc/[0-9]*/comm")
	found := false
	for _, c := range procs {
		b, err := os.ReadFile(c)
		if err != nil || strings.TrimSpace(string(b)) != "openshell-gatew" {
			continue
		}
		found = true
		dir := filepath.Dir(c)
		fi, err := os.Stat(dir)
		if err != nil {
			continue
		}
		uid := fi.Sys().(*syscall.Stat_t).Uid
		state := ""
		env, _ := os.ReadFile(filepath.Join(dir, "environ"))
		for _, kv := range bytes.Split(env, []byte{0}) {
			if v, ok := bytes.CutPrefix(kv, []byte("XDG_STATE_HOME=")); ok {
				state = string(v)
			}
		}
		if state == "" {
			u, err := user.Lookup(core.SystemUser())
			if err != nil {
				return err.Error()
			}
			state = filepath.Join(u.HomeDir, ".local/state")
		}
		gw := filepath.Join(state, "openshell/gateway")
		kek := filepath.Join(gw, "credentials/key-encryption-key.bin")
		ki, err := os.Stat(kek)
		if err != nil {
			return "no key-encryption key: " + err.Error()
		}
		if ki.Mode().Perm()&0o077 != 0 || ki.Sys().(*syscall.Stat_t).Uid != uid {
			return kek + " must be 0600 and owned by the sandbox service user"
		}
		plain := ""
		filepath.WalkDir(gw, func(p string, d os.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() {
				return nil
			}
			data, _ := os.ReadFile(p)
			for _, pre := range []string{"glpat-", "gho_", "ghu_", "ghp_"} {
				if bytes.Contains(data, []byte(pre)) {
					plain = "plaintext access (" + pre + ") in " + p
				}
			}
			return nil
		})
		if plain != "" {
			return plain
		}
	}
	if !found {
		return "no sandbox service process found; start it: sudo zero install"
	}
	return ""
}

// gatewayUser fails unless the sandbox service runs as the dedicated system user: a
// sandbox breakout must not reach the login user's files and keys (F09).
func gatewayUser() string {
	sys, err := user.Lookup(core.SystemUser())
	if err != nil {
		return "no user " + core.SystemUser() + ": run: sudo zero install"
	}
	procs, _ := filepath.Glob("/proc/[0-9]*/comm")
	found := false
	for _, c := range procs {
		b, err := os.ReadFile(c)
		if err != nil || strings.TrimSpace(string(b)) != "openshell-gatew" {
			continue
		}
		found = true
		fi, err := os.Stat(filepath.Dir(c))
		if err != nil {
			continue
		}
		uid := fi.Sys().(*syscall.Stat_t).Uid
		if strconv.Itoa(int(uid)) != sys.Uid {
			return "sandbox service runs as uid " + strconv.Itoa(int(uid)) + ", not user " + core.SystemUser() + "; run: sudo zero install"
		}
	}
	if !found {
		return "no sandbox service process found; start it: sudo zero install"
	}
	return ""
}

// gatewayInDockerGroup reports whether a gateway process runs with the group
// `docker`, which gives it the root daemon's socket.
func gatewayInDockerGroup() bool {
	g, err := user.LookupGroup("docker")
	if err != nil {
		return false
	}
	status, _ := filepath.Glob("/proc/[0-9]*/status")
	for _, f := range status {
		b, err := os.ReadFile(f)
		if err != nil || !bytes.HasPrefix(b, []byte("Name:\topenshell-gatew\n")) {
			continue
		}
		for _, l := range strings.Split(string(b), "\n") {
			if rest, ok := strings.CutPrefix(l, "Groups:"); ok {
				for _, id := range strings.Fields(rest) {
					if id == g.Gid {
						return true
					}
				}
			}
			if rest, ok := strings.CutPrefix(l, "Gid:"); ok && strings.Fields(rest)[0] == g.Gid {
				return true
			}
		}
	}
	return false
}

// clientKey fails if a gateway mTLS client key is readable by others.
func clientKey() string {
	home, _ := os.UserHomeDir()
	keys, _ := filepath.Glob(filepath.Join(home, ".config/openshell/gateways/*/mtls/tls.key"))
	for _, k := range keys {
		fi, err := os.Stat(k)
		if err == nil && fi.Mode().Perm()&0o077 != 0 {
			return k + " mode " + fi.Mode().Perm().String() + " (want 0600)"
		}
	}
	return ""
}

// hostLoginNeeded reports whether a workspace takes its model login from the
// host's opencode: not when every workspace goes through the model proxy.
func hostLoginNeeded(c *workspace.Config) bool {
	if c == nil || c.LiteLLM == "" || len(c.Workspaces) == 0 {
		return true
	}
	for _, w := range c.Workspaces {
		if !usesModelProxy(w) {
			return true
		}
	}
	return false
}

// trustedPath is setup.Trusted; tests replace it, since their files are not
// root's.
var trustedPath = setup.Trusted

// openshellSetup shows the host's OpenShell as install recorded it and where
// each part came from (ADR 0073); it returns the problem, if any.
func openshellSetup(out io.Writer, file, record string, runtimes []string) string {
	if core.FileExists(file) {
		fmt.Fprintf(out, "info  setup: %s\n", file)
	} else {
		fmt.Fprintf(out, "info  setup: %s absent, defaults\n", file)
	}
	p, err := setup.ReadPaths(record)
	if err != nil {
		return "cannot read " + record + ": " + err.Error() + "; run: sudo zero install"
	}
	if p.CLI == "" {
		return "not recorded by install; run: sudo zero install"
	}
	cv, gv := openshell.BinVersion(p.CLI), openshell.BinVersion(p.Gateway)
	fmt.Fprintf(out, "info  openshell %s (%s) %s\n", p.CLI, p.CLIFrom, cv)
	fmt.Fprintf(out, "info  openshell-gateway %s (%s) %s\n", p.Gateway, p.GatewayFrom, gv)
	fmt.Fprintf(out, "info  openshell drivers %s (%s)\n", p.DriverDir, p.DriverDirFrom)
	for _, b := range []struct{ bin, v string }{{p.CLI, cv}, {p.Gateway, gv}} {
		if b.v == "" {
			return b.bin + " does not answer; install OpenShell again (sudo uniget install openshell), then run: sudo zero install"
		}
		if err := trustedPath(b.bin); err != nil {
			return err.Error() + "; install OpenShell owned by root, then run: sudo zero install"
		}
	}
	if missing := setup.MissingDrivers(p.DriverDir, runtimes); len(missing) > 0 {
		return strings.Join(missing, ", ") + " not in " + p.DriverDir + "; install the OpenShell drivers there, then run: sudo zero install"
	}
	warn, err := setup.CheckVersions(cv, gv)
	if err != nil {
		return err.Error() + ", then run: sudo zero install"
	}
	if warn != "" {
		fmt.Fprintf(out, "warn  openshell: %s\n", warn)
	}
	return ""
}

// podmanNetworkProblem says why podman's network helpers are missing or do
// not run (doctor.AardvarkProblem). It prints nothing when podman is absent.
func podmanNetworkProblem() string {
	if _, err := core.Sh("podman", "--version"); err != nil {
		return ""
	}
	return doctor.AardvarkProblem(helperDirs(), func(p string) (string, error) {
		return core.Sh(p, "--version")
	})
}

// helperDirs is podman's helper_binaries_dir: from containers.conf when it is
// set there, else podman's defaults.
func helperDirs() []string {
	defaults := []string{"/usr/local/bin", "/usr/local/libexec/podman", "/usr/libexec/podman", "/usr/lib/podman"}
	for _, f := range []string{os.ExpandEnv("$HOME/.config/containers/containers.conf"), "/etc/containers/containers.conf"} {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		if d := helperLine(string(b)); len(d) > 0 {
			return d
		}
	}
	return defaults
}

// helperLine parses helper_binaries_dir = ["a", "b"] from containers.conf text.
func helperLine(conf string) []string {
	for _, l := range strings.Split(conf, "\n") {
		l = strings.TrimSpace(l)
		if !strings.HasPrefix(l, "helper_binaries_dir") {
			continue
		}
		_, v, ok := strings.Cut(l, "=")
		if !ok {
			continue
		}
		var out []string
		for _, p := range strings.Split(strings.Trim(strings.TrimSpace(v), "[]"), ",") {
			p = strings.Trim(strings.TrimSpace(p), `"'`)
			if p != "" {
				out = append(out, p)
			}
		}
		return out
	}
	return nil
}

// podmanCrunLine warns when the OCI runtime podman uses is a crun older than
// 1.15 (see doctor.CrunProblem). It prints nothing when podman is absent.
func podmanCrunLine() string {
	name, err := core.Sh("podman", "info", "--format", "{{.Host.OCIRuntime.Name}}")
	if err != nil {
		return ""
	}
	ver, _ := core.Sh("podman", "info", "--format", "{{.Host.OCIRuntime.Version}}")
	problem := doctor.CrunProblem(strings.TrimSpace(name), ver)
	if problem == "" {
		return ""
	}
	return "warn  " + problem
}

// gatewayPodmanInfo runs `podman info --format f` as the gateway user (the
// same sudo path image pulls use). It is only called by root's doctor.
func gatewayPodmanInfo(format string) (string, error) {
	u, err := user.Lookup(core.SystemUser())
	if err != nil {
		return "", err
	}
	// -n: a password prompt would hang doctor or read from the terminal.
	cmd := gatewaySudo(u, []string{"-n"}, "info", "--format", format)
	var out, errBuf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errBuf
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(errBuf.String())
		if detail == "" {
			detail = err.Error()
		}
		return "", fmt.Errorf("%s", detail)
	}
	return strings.TrimSpace(out.String()), nil
}

// serviceCrunLine warns when the gateway user's podman uses a crun older than
// 1.15 (#540). info runs podman info with a format for the gateway's podman.
// It prints nothing when the gateway user is missing (gatewayUser reports that).
func serviceCrunLine(info func(format string) (string, error)) string {
	name, err := info("{{.Host.OCIRuntime.Name}}")
	if err != nil {
		var unknown user.UnknownUserError
		if errors.As(err, &unknown) {
			return ""
		}
		return "warn  service podman OCI runtime: cannot read it: " + stderrLastLine(err.Error()) +
			"; the service user needs a session for podman's runtime dir, or lingering; fix: " +
			strings.Replace(doctor.LoginLingerFix, "USER", core.SystemUser(), 1)
	}
	ver, verr := info("{{.Host.OCIRuntime.Version}}")
	if verr != nil {
		return "warn  service podman OCI runtime version: cannot read it: " + stderrLastLine(verr.Error()) +
			"; the service user needs a session for podman's runtime dir, or lingering; fix: " +
			strings.Replace(doctor.LoginLingerFix, "USER", core.SystemUser(), 1)
	}
	if problem := doctor.CrunProblem(name, ver); problem != "" {
		return "warn  service podman: " + problem
	}
	return ""
}

// lastLine keeps the final line of podman's stderr: its warnings come first
// and the error that says what failed comes last.
func stderrLastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// loginPodmanChecks checks the login user's podman (ADR 0102): the config and
// policy files, lingering, the socket and passt. Doctor runs as the login user,
// so these are that user's own files and services. Each failed check names its fix.
func loginPodmanChecks(check func(name, problem string)) {
	home, err := os.UserHomeDir()
	if err != nil {
		check("login podman", err.Error())
		return
	}
	conf, cerr := os.ReadFile(filepath.Join(home, ".config", "containers", "containers.conf"))
	check("login podman containers.conf", doctor.LoginConfProblem(string(conf), cerr == nil))
	_, perr := os.Stat(filepath.Join(home, ".config", "containers", "policy.json"))
	check("login podman policy.json", doctor.LoginPolicyProblem(perr == nil))
	u, err := user.Current()
	if err != nil {
		check("login podman lingering", err.Error())
		return
	}
	user := u.Username
	linger, _ := core.Sh("loginctl", "show-user", user, "--property=Linger", "--value")
	check("login podman lingering", doctor.LoginLingerProblem(user, linger == "yes"))
	active, _ := core.Sh("systemctl", "--user", "is-active", "podman.socket")
	check("login podman socket", doctor.LoginSocketProblem(active == "active"))
	_, lerr := exec.LookPath("pasta")
	check("login podman passt", doctor.PasstProblem(lerr == nil))
}

// unitState is the systemd state of a user unit ("active", "failed", ...). It
// reads the state even when systemctl exits non-zero (is-active exits 3 when
// the unit is not active).
var unitState = func(unit string) string {
	out, _ := exec.Command("systemctl", "--user", "is-active", unit).Output()
	if s := strings.TrimSpace(string(out)); s != "" {
		return s
	}
	return "unknown"
}

// relayProblem checks that a relay's port answers zero-cp: the MCP relay
// (#468) or the model relay (ADR 0105). Each serves only its own paths.
func relayProblem(port int, what string) string {
	c := &http.Client{Timeout: 2 * time.Second}
	resp, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/healthz", port))
	if err != nil {
		return fmt.Sprintf("%s: port %d does not answer: restart zero-cp (systemctl --user restart zero-cp)", what, port)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64))
	if strings.TrimSpace(string(b)) != serveGreeting {
		return fmt.Sprintf("%s: port %d answers, but not zero-cp: another process holds it; see: journalctl --user -u zero-cp", what, port)
	}
	return ""
}

// zeroCPBuildProblem is the build check for doctor: it asks zero-cp for its
// build with the raw request (apiDo would refuse a mismatch) and names the fix.
func zeroCPBuildProblem() string {
	var h Health
	if _, err := apiDoRaw("GET", "/v1/health", nil, &h); err != nil {
		return "no answer on the API socket: " + err.Error()
	}
	if h.ZeroVersion != Version() || h.APIVersion != APIVersion {
		return fmt.Sprintf("zero-cp runs build %q (API %s), this zero is %q (API %s): %s", h.ZeroVersion, h.APIVersion, Version(), APIVersion, replaceCommand())
	}
	return ""
}

// zeroCPOwnProblem is the zero-cp check when the gate answers: the answer
// proves only that some process holds the port, so it passes only when this
// user's own unit is active.
func zeroCPOwnProblem(state string) string {
	if state == "active" {
		return ""
	}
	return fmt.Sprintf("port %d answers, but zero-cp.service is %s: another user's zero-cp may hold the port; see: journalctl --user -u zero-cp", gatePort, state)
}
