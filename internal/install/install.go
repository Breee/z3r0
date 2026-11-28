package install

import (
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/Breee/z3r0/internal/core"

	"charm.land/huh/v2"
)

//go:embed install.sh
var installScript string

// Runtime is a sandbox engine zero can set up a gateway for.
type Runtime struct {
	Name string
	Text string
}

// Found lists the runtimes this host can run, in the order zero offers them.
func Found() []Runtime {
	var out []Runtime
	if _, err := exec.LookPath("podman"); err == nil {
		out = append(out, Runtime{"podman", "the user's podman socket and the image allowlist"})
	}
	if _, err := exec.LookPath("dockerd-rootless.sh"); err == nil {
		if _, err := exec.LookPath("rootlesskit"); err == nil {
			out = append(out, Runtime{"docker-rootless", "Docker as the gateway user, without root"})
		}
	}
	if _, err := exec.LookPath("docker"); err == nil {
		if _, err := os.Stat("/var/run/docker.sock"); err == nil {
			out = append(out, Runtime{"docker", "DANGER: the gateway's user gets the root daemon's socket: root on this host"})
		}
	}
	return out
}

// Install sets up the host (one OpenShell gateway per runtime) for the user
// who invoked sudo. It must run as root. Empty runtimes keeps the recorded
// set, or asks on a first install at a terminal; without a terminal it takes
// every safe runtime found (ADR 0061).
func Install(runtimes []string) error {
	lu := os.Getenv("SUDO_USER")
	if os.Geteuid() != 0 || lu == "" || lu == "root" {
		return fmt.Errorf("run as: sudo zero install")
	}
	if len(runtimes) == 0 {
		if _, err := os.Stat("/var/lib/zero/runtimes"); errors.Is(err, os.ErrNotExist) {
			if core.IsTerminal(os.Stdin) && core.IsTerminal(os.Stderr) {
				var err error
				runtimes, err = ask()
				if err != nil {
					return err
				}
			} else {
				// Rootful Docker is only ever set up when asked for explicitly.
				for _, r := range Found() {
					if r.Name != "docker" {
						runtimes = append(runtimes, r.Name)
					}
				}
			}
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command("sh", "-s", lu, exe, strings.Join(runtimes, " "))
	cmd.Stdin = strings.NewReader(installScript)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

// ask is the first-install question at a terminal. Podman and rootless Docker
// are ticked; rootful Docker is left off and labelled with its danger.
func ask() ([]string, error) {
	found := Found()
	if len(found) == 0 {
		return nil, fmt.Errorf("no runtime found; name one: sudo zero install --podman | --docker-rootless | --docker")
	}
	var opts []huh.Option[string]
	chosen := []string{}
	for _, r := range found {
		on := r.Name != "docker"
		opts = append(opts, huh.NewOption(r.Text, r.Name).Selected(on))
		if on {
			chosen = append(chosen, r.Name)
		}
	}
	// Without Height, huh hides options (caveat C63).
	field := huh.NewMultiSelect[string]().Title("Runtimes to set up").
		Options(opts...).Height(2*len(opts) + 5).Value(&chosen).
		Validate(func(v []string) error {
			if len(v) == 0 {
				return errors.New("select at least one runtime")
			}
			return nil
		})
	if err := huh.NewForm(huh.NewGroup(field)).WithOutput(os.Stderr).Run(); err != nil {
		if errors.Is(err, huh.ErrUserAborted) {
			return nil, errors.New("stopped; nothing changed")
		}
		return nil, err
	}
	return chosen, nil
}
