package install

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	osuser "os/user"
	"path/filepath"
	"strings"
	"time"

	"github.com/Breee/z3r0/internal/doctor"
)

// loginPodmanFile records what zero added for the login user's podman, so
// `sudo zero uninstall` removes exactly that (ADR 0102). One word per line:
// conf, policy, socket, linger.
const loginPodmanFile = "/var/lib/zero/login-podman"

// helperConf is the containers.conf zero writes: uniget's helpers first, then
// the distribution's, so an older netavark or aardvark-dns never wins (C65).
const helperConf = `[engine]
helper_binaries_dir = ["/usr/local/bin", "/usr/local/libexec/podman", "/usr/libexec/podman", "/usr/lib/podman"]
`

// The commands zero prints for a user who answers no or has no terminal: the
// same files, written by the user.
const (
	loginConfCmd   = `mkdir -p ~/.config/containers && printf '[engine]\nhelper_binaries_dir = ["/usr/local/bin", "/usr/local/libexec/podman", "/usr/libexec/podman", "/usr/lib/podman"]\n' > ~/.config/containers/containers.conf`
	loginPolicyCmd = `mkdir -p ~/.config/containers && printf '{"default":[{"type":"insecureAcceptAnything"}]}\n' > ~/.config/containers/policy.json`
)

// openPolicy accepts every image without a signature check. It is written
// only after an explicit yes: it removes the check the user may want.
const openPolicy = `{"default":[{"type":"insecureAcceptAnything"}]}
`

// loginPodman sets up podman for the login user, not only the service user
// (#447), the way rootless podman's own docs and uniget's helpers expect.
//
//   - containers.conf, policy.json and lingering change the login user's config
//     or the system: each is asked for (default No). Without a terminal nothing
//     is changed; the exact command is printed.
//   - podman.socket is enabled for the login user after lingering, because the
//     user's bus exists only once the user manager runs; a user-level step, done always.
//
// An existing file is never overwritten. What zero adds is recorded in
// loginPodmanFile, which uninstall reads.
func loginPodman(lu string, in io.Reader, out io.Writer, terminal bool) error {
	u, err := osuser.Lookup(lu)
	if err != nil {
		return fmt.Errorf("zero install: %w", err)
	}
	userRun := func(stdin string, argv ...string) (string, error) {
		return runIn(stdin, append([]string{"sudo", "-u", lu, "env", "HOME=" + u.HomeDir,
			"XDG_RUNTIME_DIR=/run/user/" + u.Uid}, argv...)...)
	}
	answers := bufio.NewReader(in)
	ask := func(q string) bool {
		if !terminal {
			return false
		}
		fmt.Fprint(out, q+" [y/N] ")
		a, _ := answers.ReadString('\n')
		t := strings.ToLower(strings.TrimSpace(a))
		return t == "y" || t == "yes"
	}
	dir := filepath.Join(u.HomeDir, ".config", "containers")

	if _, err := os.Stat(filepath.Join(dir, "containers.conf")); os.IsNotExist(err) {
		if ask("zero install: write " + filepath.Join(dir, "containers.conf") + " so podman uses uniget's helpers?") {
			if err := writeUserFile(userRun, dir, "containers.conf", helperConf); err != nil {
				return err
			}
			if err := recordLoginPodman("conf"); err != nil {
				return err
			}
		} else {
			fmt.Fprintf(out, "zero install: not written. As %s, run: %s\n", lu, loginConfCmd)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "policy.json")); os.IsNotExist(err) {
		if ask("zero install: write " + filepath.Join(dir, "policy.json") + ", which accepts every image without a signature check?") {
			if err := writeUserFile(userRun, dir, "policy.json", openPolicy); err != nil {
				return err
			}
			if err := recordLoginPodman("policy"); err != nil {
				return err
			}
		} else {
			fmt.Fprintf(out, "zero install: not written. As %s, run: %s\n", lu, loginPolicyCmd)
		}
	}
	if !lingering(lu) {
		if ask("zero install: enable lingering for " + lu + " so podman keeps running after logout?") {
			if _, err := runIn("", "loginctl", "enable-linger", lu); err != nil {
				return err
			}
			if err := recordLoginPodman("linger"); err != nil {
				return err
			}
		} else {
			fmt.Fprintf(out, "zero install: linger not enabled. Run: %s\n", strings.ReplaceAll(doctor.LoginLingerFix, "USER", lu))
		}
	}
	if active, _ := userRun("", "systemctl", "--user", "is-active", "podman.socket"); active != "active" {
		waitBus(u.Uid)
		if err := enableSocket(lu, userRun); err != nil {
			return err
		}
		if err := recordLoginPodman("socket"); err != nil {
			return err
		}
	}
	return nil
}

// enableSocket starts podman.socket for the login user. Without it podman does
// not run for that user, so a failure is an install failure: zero install never
// exits 0 while zero doctor still reports the socket as failed.
func enableSocket(lu string, userRun func(string, ...string) (string, error)) error {
	if _, err := userRun("", "systemctl", "--user", "enable", "--now", "podman.socket"); err != nil {
		return fmt.Errorf("podman.socket for %s did not start (%v); fix: log in as %s, then: %s", lu, err, lu, doctor.LoginSocketFix)
	}
	return nil
}

// waitBus gives the login user's manager up to 15 s to open its bus: lingering
// starts it, and the bus socket appears a moment later.
func waitBus(uid string) {
	bus := filepath.Join("/run/user", uid, "bus")
	for i := 0; i < 30; i++ {
		if _, err := os.Stat(bus); err == nil {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// writeUserFile creates dir and writes name in it as the login user.
func writeUserFile(userRun func(string, ...string) (string, error), dir, name, body string) error {
	_, err := userRun(body, "sh", "-c", `mkdir -p "$1" && cat > "$1/$2"`, "sh", dir, name)
	return err
}

// lingering reports whether the login user's manager runs without a login.
func lingering(lu string) bool {
	out, err := runIn("", "loginctl", "show-user", lu, "--property=Linger", "--value")
	return err == nil && out == "yes"
}

// runIn runs argv with stdin and returns trimmed stdout; stderr is the error.
func runIn(stdin string, argv ...string) (string, error) {
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdin = strings.NewReader(stdin)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(errb.String())
		if detail == "" {
			detail = err.Error()
		}
		return strings.TrimSpace(out.String()), fmt.Errorf("%s: %s", strings.Join(argv, " "), detail)
	}
	return strings.TrimSpace(out.String()), nil
}

// recordLoginPodman adds one piece to loginPodmanFile, once.
func recordLoginPodman(kind string) error {
	prev, _ := os.ReadFile(loginPodmanFile)
	all := append(strings.Fields(string(prev)), kind)
	seen := map[string]bool{}
	var keep []string
	for _, k := range all {
		if !seen[k] {
			seen[k] = true
			keep = append(keep, k)
		}
	}
	return os.WriteFile(loginPodmanFile, []byte(strings.Join(keep, "\n")+"\n"), 0o644)
}
