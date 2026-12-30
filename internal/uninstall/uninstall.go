// Package uninstall is the reverse of `sudo zero install`: it removes what
// install set up on this computer. `zero uninstall --purge` also removes the
// user's own zero data, after one confirmation. Every removal is printed, and
// a run on a clean computer removes nothing and fails nothing.
package uninstall

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	osuser "os/user"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/sandbox/openshell"
	"github.com/Breee/z3r0/internal/workspace"
)

// Where install writes. Variables so tests can point them at a temp dir.
var (
	BinDir = "/usr/local/bin"
	EtcDir = "/etc/zero"
	VarDir = "/var/lib/zero"
)

// setupFiles are what install keeps in VarDir. The input staging directory is
// user data, so only --purge removes it.
var setupFiles = []string{"user", "runtimes", "paths", "identity", "login-podman"}

// loginUnits are the user units install starts as the login user.
var loginUnits = []string{"zero-cp.service", "zero-identity.service"}

// env is one run: who is removed from and whether it runs as root.
type env struct {
	out   io.Writer
	root  bool
	purge bool
	login string
	home  string
	count int
}

// Run removes what install set up. Without root it only purges the caller's
// own data, and only with purge. in answers the confirmation.
func Run(out io.Writer, in io.Reader, purge bool) error {
	root := os.Geteuid() == 0
	if !root && !purge {
		return errors.New("zero uninstall: run as: sudo zero uninstall (or zero uninstall --purge to remove only your own zero data)")
	}
	login, err := loginName(root)
	if err != nil {
		return err
	}
	u, err := osuser.Lookup(login)
	if err != nil {
		return fmt.Errorf("zero uninstall: %w", err)
	}
	e := &env{out: out, root: root, purge: purge, login: login, home: u.HomeDir}
	sbs, err := e.sandboxes()
	if err != nil {
		return err
	}
	var names []string
	if purge {
		if names, err = e.workspaceNames(); err != nil {
			return err
		}
	}
	if err := confirm(out, in, e.plan(purge, sbs, names)); err != nil {
		return err
	}
	if err := e.removeSandboxes(sbs); err != nil {
		return err
	}
	if purge {
		if err := e.purgeUser(); err != nil {
			return err
		}
	}
	if root {
		if err := e.host(); err != nil {
			return err
		}
	}
	if e.count == 0 {
		fmt.Fprintln(out, "zero uninstall: nothing to remove; zero is not set up here")
	} else {
		fmt.Fprintln(out, "zero uninstall: done")
	}
	return nil
}

// loginName is the account the removal of the user's data and their OpenShell
// registrations is for: SUDO_USER under sudo, else the caller.
func loginName(root bool) (string, error) {
	if !root {
		u, err := osuser.Current()
		if err != nil {
			return "", err
		}
		return u.Username, nil
	}
	lu := os.Getenv("SUDO_USER")
	if lu == "" || lu == "root" {
		return "", errors.New("run as: sudo zero uninstall")
	}
	return lu, nil
}

// plan says what the run removes, before anything is removed: every sandbox
// on every gateway, and with purge every workspace by name.
func (e *env) plan(purge bool, sbs []sandbox, names []string) string {
	var b strings.Builder
	if len(sbs) > 0 {
		b.WriteString("This deletes these sandboxes on this computer. Work in them that is not pushed is lost:\n")
		for _, s := range sbs {
			fmt.Fprintf(&b, "  %s\n", s.describe())
		}
	}
	if e.root {
		if raw, err := os.ReadFile(filepath.Join(VarDir, "login-podman")); err == nil && len(raw) > 0 {
			fmt.Fprintf(&b, "Also for %s, what install added to its podman: %s; the podman socket is stopped.\n", e.login, strings.Join(strings.Fields(string(raw)), ", "))
		}
		fmt.Fprintf(&b, "This removes what sudo zero install set up: the sandbox services and their service user (with its home and containers), the identity services, the OpenShell registrations of %s, the uniget tools zero's setup installed, /usr/local/bin/zero, /usr/local/bin/zero-cp, /etc/zero and zero's setup files in %s.\n", e.login, VarDir)
	}
	if purge {
		fmt.Fprintf(&b, "--purge also deletes every workspace of %s (%s): their sandboxes, and their GitLab access (zero -w NAME workspace rm revokes it), the team config repo in ~/.config/zero (changes not pushed to its remote are lost too) and the state in ~/.local/state/zero.\n", e.login, strings.Join(names, ", "))
		if len(names) == 0 {
			b.WriteString("--purge: no workspaces to delete.\n")
		}
	} else {
		b.WriteString("Your workspaces, team config and state stay (zero uninstall --purge removes them).\n")
	}
	return b.String()
}

// confirm asks once. Nothing is removed unless the answer is yes.
func confirm(out io.Writer, in io.Reader, plan string) error {
	fmt.Fprint(out, plan)
	fmt.Fprint(out, "Type yes to continue: ")
	line, _ := bufio.NewReader(in).ReadString('\n')
	if strings.TrimSpace(line) != "yes" {
		return errors.New("stopped; nothing changed")
	}
	return nil
}

// purge removes the login user's zero data. It deletes each workspace with
// zero -w NAME workspace rm as that user, so sandboxes and GitLab access go too.
func (e *env) purgeUser() error {
	if err := e.deleteWorkspaces(); err != nil {
		return err
	}
	return e.removeUserData()
}

// removeUserData deletes the login user's config and state directories.
func (e *env) removeUserData() error {
	if err := e.remove(filepath.Join(e.home, ".config", "zero"), "your team config and workspace config ("+filepath.Join(e.home, ".config", "zero")+")"); err != nil {
		return err
	}
	return e.remove(filepath.Join(e.home, ".local", "state", "zero"), "your zero state ("+filepath.Join(e.home, ".local", "state", "zero")+")")
}

// workspaceRmArgs is the command that removes workspace n: zero -w NAME
// workspace rm -y (the name is chosen with -w; "workspace rm NAME" is refused).
func workspaceRmArgs(exe, n string) []string {
	return []string{exe, "-w", n, "workspace", "rm", "-y"}
}

// deleteWorkspaces runs zero -w NAME workspace rm -y for every workspace in the login
// user's config and for every leftover sandbox state directory.
func (e *env) deleteWorkspaces() error {
	names, err := e.workspaceNames()
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	for _, n := range names {
		if _, err := e.runAs(e.login, workspaceRmArgs(exe, n)...); err != nil {
			return fmt.Errorf("zero uninstall: deleting workspace %s: %w (fix it, then run: zero uninstall --purge again)", n, err)
		}
		fmt.Fprintf(e.out, "removed workspace %s and its sandbox\n", n)
	}
	return nil
}

// workspaceNames lists the workspaces of the login user: configured ones, and
// the IDs of state directories that no config entry names (leftovers).
func (e *env) workspaceNames() ([]string, error) {
	restore := setHome(e.home)
	defer restore()
	c, err := workspace.Load()
	if err != nil {
		return nil, fmt.Errorf("zero uninstall: read workspaces: %w", err)
	}
	var names []string
	known := map[string]bool{}
	for n := range c.Workspaces {
		names = append(names, n)
		known[n] = true
	}
	for _, id := range c.IDs {
		known[id] = true
	}
	for _, d := range workspace.StateDirs(core.StateRoot()) {
		if id := filepath.Base(d); !known[id] {
			names = append(names, id)
		}
	}
	slices.Sort(names)
	return names, nil
}

// setHome points HOME and the XDG dirs at a user's home for the workspace
// reads, so config and state are that user's, not root's.
func setHome(home string) func() {
	keys := []string{"HOME", "XDG_CONFIG_HOME", "XDG_STATE_HOME"}
	old := map[string]*string{}
	for _, k := range keys {
		if v, ok := os.LookupEnv(k); ok {
			old[k] = &v
		} else {
			old[k] = nil
		}
	}
	os.Setenv("HOME", home)
	os.Unsetenv("XDG_CONFIG_HOME")
	os.Unsetenv("XDG_STATE_HOME")
	return func() {
		for _, k := range keys {
			if old[k] == nil {
				os.Unsetenv(k)
			} else {
				os.Setenv(k, *old[k])
			}
		}
	}
}

// sandbox is a sandbox still on a gateway, with the workspace it belongs to
// ("" when no workspace of the login user has its ID).
type sandbox struct {
	gw, id, ws string
}

// describe is the line the plan prints for the sandbox.
func (s sandbox) describe() string {
	if s.ws == "" {
		return fmt.Sprintf("%s on gateway %s (no workspace known; removed by its ID)", s.id, s.gw)
	}
	return fmt.Sprintf("%s on gateway %s (workspace %s)", s.id, s.gw, s.ws)
}

// sandboxes lists the sandboxes on every gateway install set up, across all
// of them. A gateway that does not answer holds nothing we can see, as in install.
func (e *env) sandboxes() ([]sandbox, error) {
	restore := setHome(e.home)
	ids, err := workspace.IDs()
	restore()
	if err != nil {
		return nil, fmt.Errorf("zero uninstall: read workspaces: %w", err)
	}
	byID := map[string]string{}
	for n, id := range ids {
		byID[id] = n
	}
	var out []sandbox
	for _, rt := range core.ReadRuntimes(filepath.Join(VarDir, "runtimes")) {
		gw := openshell.Gateways[rt]
		raw, err := e.runAs(e.login, openshell.Bin, "--gateway", gw, "sandbox", "list", "--names", "--page-size", "1000")
		if err != nil {
			continue
		}
		for _, id := range strings.Fields(raw) {
			out = append(out, sandbox{gw: gw, id: id, ws: byID[id]})
		}
	}
	return out, nil
}

// removeSandboxes deletes each sandbox the way zero does for its workspace:
// zero -w NAME rm -y (GitLab access is revoked). A sandbox with no known
// workspace is removed by its ID, which zero -w NAME workspace rm -y accepts as a
// leftover. It stops at the first one that cannot be removed.
func (e *env) removeSandboxes(sbs []sandbox) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	for _, s := range sbs {
		args := []string{"workspace", "rm", "-y", s.id}
		if s.ws != "" {
			args = []string{"-w", s.ws, "rm", "-y"}
		}
		if _, err := e.runAs(e.login, append([]string{exe}, args...)...); err != nil {
			return fmt.Errorf("zero uninstall: remove sandbox %s: %w (fix it, then run: sudo zero uninstall again)", s.id, err)
		}
		fmt.Fprintf(e.out, "removed sandbox %s on gateway %s\n", s.id, s.gw)
		e.count++
	}
	return nil
}

// host reverses what install set up as root.
func (e *env) host() error {
	if err := e.loginUserUnits(); err != nil {
		return err
	}
	if err := e.gatewayRegistrations(); err != nil {
		return err
	}
	if err := e.loginPodman(); err != nil {
		return err
	}
	if err := e.serviceUser(); err != nil {
		return err
	}
	if err := e.unigetTools(); err != nil {
		return err
	}
	for _, b := range []string{"zero", "zero-cp"} {
		if err := e.remove(filepath.Join(BinDir, b), b); err != nil {
			return err
		}
	}
	if err := e.remove(EtcDir, EtcDir); err != nil {
		return err
	}
	return e.setupState()
}

// loginUserUnits stops and removes the zero-cp and identity services of the login user.
func (e *env) loginUserUnits() error {
	dir := filepath.Join(e.home, ".config", "systemd", "user")
	for _, u := range loginUnits {
		path := filepath.Join(dir, u)
		if _, err := os.Lstat(path); err != nil {
			continue
		}
		if _, err := e.runAs(e.login, "systemctl", "--user", "disable", "--now", u); err != nil {
			return fmt.Errorf("zero uninstall: stop %s: %w (start the user session, or run: systemctl --user disable --now %s)", u, err, u)
		}
		if err := e.remove(path, u+" (stopped)"); err != nil {
			return err
		}
	}
	return nil
}

// gatewayRegistrations removes the OpenShell gateways zero registered for the login user.
func (e *env) gatewayRegistrations() error {
	var gws []string
	for _, gw := range openshell.Gateways {
		gws = append(gws, gw)
	}
	slices.Sort(gws)
	for _, gw := range gws {
		dir := filepath.Join(e.home, ".config", "openshell", "gateways", gw)
		if _, err := os.Lstat(dir); err != nil {
			continue
		}
		// openshell gateway remove needs metadata.json; without it (a run
		// after one that removed it) only the leftover files are there.
		if _, err := os.Lstat(filepath.Join(dir, "metadata.json")); err == nil {
			if _, err := e.runAs(e.login, openshell.Bin, "gateway", "remove", gw); err != nil {
				return fmt.Errorf("zero uninstall: remove gateway %s: %w", gw, err)
			}
			fmt.Fprintf(e.out, "removed OpenShell gateway %s for %s\n", gw, e.login)
			e.count++
		}
		if err := e.remove(dir, "leftover OpenShell gateway files "+dir); err != nil {
			return err
		}
	}
	return nil
}

// serviceUser removes the service user install made, with its home: the
// sandbox services, their containers and their state. Lingering and the user
// manager go first, so nothing of it runs when the account is deleted.
func (e *env) serviceUser() error {
	raw, err := os.ReadFile(filepath.Join(VarDir, "user"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	name := strings.TrimSpace(string(raw))
	if name == "" {
		return nil
	}
	u, err := osuser.Lookup(name)
	if err != nil {
		return nil // already gone
	}
	if _, err := run("loginctl", "disable-linger", name); err != nil {
		return fmt.Errorf("zero uninstall: %w", err)
	}
	if _, err := run("systemctl", "stop", "user@"+u.Uid+".service"); err != nil {
		return fmt.Errorf("zero uninstall: stop the service user's session: %w", err)
	}
	if _, err := run("userdel", "-r", name); err != nil {
		return fmt.Errorf("zero uninstall: delete service user %s: %w (check: id %s)", name, err, name)
	}
	fmt.Fprintf(e.out, "removed service user %s and its home %s\n", name, u.HomeDir)
	e.count++
	return nil
}

// unigetTools removes the tools scripts/setup.sh installed with uniget. Tools
// the person installed some other way are not in the record and stay.
func (e *env) unigetTools() error {
	path := filepath.Join(VarDir, "uniget")
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, tool := range slices.Compact(slices.Sorted(slices.Values(strings.Fields(string(raw))))) {
		if !uniget(tool) {
			continue // already gone: a run after a failed one
		}
		if _, err := run("uniget", "uninstall", "--force", tool); err != nil {
			return fmt.Errorf("zero uninstall: uninstall %s with uniget: %w", tool, err)
		}
		fmt.Fprintf(e.out, "removed uniget tool %s\n", tool)
		e.count++
	}
	return e.remove(path, "the uniget record")
}

// uniget reports whether uniget lists tool as installed.
func uniget(tool string) bool {
	out, err := run("uniget", "list", "--installed")
	if err != nil {
		return false
	}
	for _, f := range strings.Fields(out) {
		if f == tool {
			return true
		}
	}
	return false
}

// setupState removes zero's setup files in VarDir. --purge also removes the
// input staging copies, and VarDir itself once it is empty.
func (e *env) setupState() error {
	if _, err := os.Lstat(VarDir); err != nil {
		return nil
	}
	for _, f := range setupFiles {
		if err := e.remove(filepath.Join(VarDir, f), filepath.Join(VarDir, f)); err != nil {
			return err
		}
	}
	if e.purge {
		if err := e.remove(filepath.Join(VarDir, "input"), "the input copies of your workspaces ("+filepath.Join(VarDir, "input")+")"); err != nil {
			return err
		}
	}
	if entries, err := os.ReadDir(VarDir); err == nil && len(entries) == 0 {
		if err := os.Remove(VarDir); err != nil {
			return err
		}
		fmt.Fprintf(e.out, "removed %s\n", VarDir)
		e.count++
	}
	return nil
}

// remove deletes path if it is there and says so. Missing is not an error.
func (e *env) remove(path, what string) error {
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	if err := os.RemoveAll(path); err != nil {
		return fmt.Errorf("zero uninstall: remove %s: %w", path, err)
	}
	fmt.Fprintf(e.out, "removed %s\n", what)
	e.count++
	return nil
}

// runAs runs argv as account when root runs this; a user's own commands get
// their home and runtime dir, as install does for the service user.
func (e *env) runAs(account string, argv ...string) (string, error) {
	if !e.root {
		return run(argv...)
	}
	u, err := osuser.Lookup(account)
	if err != nil {
		return "", err
	}
	full := append([]string{"-u", account, "env", "HOME=" + u.HomeDir, "XDG_RUNTIME_DIR=/run/user/" + u.Uid}, argv...)
	return run(append([]string{"sudo"}, full...)...)
}

// run runs a command and returns its output; the error carries stderr.
func run(argv ...string) (string, error) {
	cmd := exec.Command(argv[0], argv[1:]...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(errb.String())
		if detail == "" {
			detail = err.Error()
		}
		return out.String(), fmt.Errorf("%s: %s", strings.Join(argv, " "), detail)
	}
	return out.String(), nil
}

// loginPodman undoes what install added for the login user's podman (ADR 0102),
// as recorded in login-podman: only those pieces, never a file zero did not write.
func (e *env) loginPodman() error {
	raw, err := os.ReadFile(filepath.Join(VarDir, "login-podman"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	dir := filepath.Join(e.home, ".config", "containers")
	kinds := strings.Fields(string(raw))
	// The socket is disabled before lingering goes: disabling linger stops the
	// user's manager, and then there is no bus to disable the socket on.
	if slices.Contains(kinds, "socket") {
		if _, err := e.runAs(e.login, "systemctl", "--user", "disable", "--now", "podman.socket"); err != nil {
			// No bus (no session, no lingering): the socket is not running; go on.
			fmt.Fprintf(e.out, "podman.socket of %s not stopped (%v); if it runs: systemctl --user disable --now podman.socket\n", e.login, err)
		} else {
			fmt.Fprintf(e.out, "disabled podman.socket for %s\n", e.login)
			e.count++
		}
	}
	for _, kind := range kinds {
		switch kind {
		case "conf":
			if err := e.remove(filepath.Join(dir, "containers.conf"), "login user's containers.conf"); err != nil {
				return err
			}
		case "policy":
			if err := e.remove(filepath.Join(dir, "policy.json"), "login user's policy.json"); err != nil {
				return err
			}
		case "linger":
			if _, err := run("loginctl", "disable-linger", e.login); err != nil {
				return fmt.Errorf("zero uninstall: disable lingering for %s: %w", e.login, err)
			}
			fmt.Fprintf(e.out, "disabled lingering for %s\n", e.login)
			e.count++
		}
	}
	// zero created the directory only if it is now empty; a user's own files stay.
	if entries, err := os.ReadDir(dir); err == nil && len(entries) == 0 {
		if err := e.remove(dir, "empty "+dir); err != nil {
			return err
		}
	}
	return nil
}
