// Package openshell runs sandboxes through an OpenShell gateway.
package openshell

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/Breee/z3r0/internal/core"
)

// Provider is the OpenShell sandbox system, bound to one gateway. Every call
// names that gateway with --gateway, so no process-wide variable decides
// which sandbox service answers (#205).
type Provider struct {
	Gateway string
	// Phase receives this provider's create phase lines; nil: PhaseLine.
	Phase func(string)
}

// For returns the provider of a gateway; "" is the podman gateway.
func For(gw string) Provider {
	return Provider{Gateway: GatewayName(gw)}
}

// Bin is the openshell CLI. zero and zero-cp set it from install's record
// (ADR 0073), so they run the binary install checked.
var Bin = "openshell"

// BinVersion asks an OpenShell binary (the CLI or the gateway) for its
// version; empty when it cannot answer within a few seconds.
func BinVersion(bin string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "--version").Output()
	if err != nil {
		return ""
	}
	return parseVersion(string(out))
}

// parseVersion is the last word of the first line of `--version`.
func parseVersion(out string) string {
	f := strings.Fields(strings.SplitN(out, "\n", 2)[0])
	if len(f) == 0 {
		return ""
	}
	return strings.TrimPrefix(f[len(f)-1], "v")
}

// args is the argument list of an openshell call against this gateway.
func (p Provider) args(args ...string) []string {
	if p.Gateway == "" {
		return args
	}
	return append([]string{"--gateway", p.Gateway}, args...)
}

// sh runs the openshell CLI against this provider's gateway.
func (p Provider) sh(args ...string) (string, error) {
	return core.Sh(Bin, p.args(args...)...)
}

// VMGateway is the second OpenShell gateway with the MicroVM driver (E3, ADR 0015).
const VMGateway = "openshell-vm"

// DefaultGateway is the podman gateway. State from before ADR 0061 records it as "".
const DefaultGateway = "openshell"

// Gateways maps a runtime to the gateway that holds its sandboxes (ADR 0061).
var Gateways = map[string]string{
	"podman":          DefaultGateway,
	"docker-rootless": "openshell-docker",
	"docker":          "openshell-docker-root",
	"vm":              VMGateway,
}

// GatewayName is the openshell gateway for a recorded state value. zero always
// names the gateway, so OPENSHELL_GATEWAY of the caller and `openshell gateway
// select` do not decide where a sandbox is looked up.
func GatewayName(gw string) string {
	if gw == "" {
		return DefaultGateway
	}
	return gw
}

func (p Provider) Name() string { return "openshell" }

func (p Provider) Exists(name string) bool {
	_, err := p.sh("sandbox", "get", name)
	return err == nil
}

func (p Provider) Reachable() bool {
	_, err := p.sh("gateway", "info")
	return err == nil
}

// ReachableWithin is Reachable bounded by d; a background probe must not hold
// its caller longer.
func (p Provider) ReachableWithin(d time.Duration) bool {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	return exec.CommandContext(ctx, Bin, p.args("gateway", "info")...).Run() == nil
}

// ID is the sandbox id the gateway gave the sandbox name.
func (p Provider) ID(name string) (string, error) {
	out, err := p.sh("sandbox", "get", name, "--output", "json")
	if err != nil {
		return "", err
	}
	var r struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil || r.ID == "" {
		return "", fmt.Errorf("no sandbox id in the answer of openshell sandbox get")
	}
	return r.ID, nil
}

func (p Provider) List() ([]string, error) {
	out, err := p.sh("sandbox", "list", "--names", "--page-size", "1000")
	if err != nil {
		return nil, fmt.Errorf("list sandboxes: %w", err)
	}
	return strings.Fields(out), nil
}

// PhaseLine receives progress lines from a create. The CLI sets it so the
// lines do not collide with a spinner; by default they go to stderr.
var PhaseLine = func(s string) { fmt.Fprintln(os.Stderr, s) }

func (p Provider) Create(name, image, policyFile string, creds, env []string, mountSrc, mountDst string) error {
	args := []string{"sandbox", "create", "--name", name, "--from", image, "--policy", policyFile, "--detach"}
	for _, c := range creds {
		args = append(args, "--provider", c)
	}
	for _, e := range env {
		args = append(args, "--env", e)
	}
	if mountSrc != "" {
		type mount struct {
			Type     string `json:"type"`
			Source   string `json:"source"`
			Target   string `json:"target"`
			ReadOnly bool   `json:"read_only"`
		}
		drv, err := p.ComputeDriverOf()
		if err != nil {
			return err
		}
		b, _ := json.Marshal(map[string]any{drv: map[string]any{"mounts": []mount{{"bind", mountSrc, mountDst, true}}}})
		args = append(args, "--driver-config-json", string(b))
	}
	// create returns before the sandbox is ready and prints nothing until
	// then. Its phase is polled meanwhile, and each change is printed as an
	// indented line under the create step.
	type result struct{ err error }
	res := make(chan result, 1)
	go func() {
		_, err := p.sh(args...)
		res <- result{err}
	}()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	last := ""
	for {
		select {
		case r := <-res:
			if r.err != nil {
				return r.err
			}
			// create --detach returns while the sandbox is still provisioning.
			// Nothing may use it (ssh admission, upload) before it is Ready (#402).
			return p.awaitReady(name, &last)
		case <-tick.C:
			if ph, _ := p.sandboxPhase(name); ph != "" && ph != last {
				last = ph
				if p.Phase != nil {
					p.Phase("  sandbox " + ph)
				} else {
					PhaseLine("  sandbox " + ph)
				}
			}
		}
	}
}

// Readiness is how long awaitReady waits for a sandbox to become Ready
// after create returned, and how often it polls the phase.
var (
	ReadyTimeout = 10 * time.Minute
	readyPoll    = time.Second
)

// maxPhaseErrors is how many failed phase reads in a row end the wait.
const maxPhaseErrors = 3

// awaitReady polls until the sandbox is Ready. An Error or unknown terminal
// phase fails at once; a sandbox still provisioning after ReadyTimeout fails
// with the last phase seen. last holds the phase already printed.
func (p Provider) awaitReady(name string, last *string) error {
	deadline := time.Now().Add(ReadyTimeout)
	errs := 0
	for {
		ph, err := p.sandboxPhase(name)
		if err != nil {
			// a few failed reads in a row mean openshell is not answering: stop
			// now with its error, not after ReadyTimeout (#402)
			errs++
			if errs >= maxPhaseErrors {
				return fmt.Errorf("sandbox %s: openshell does not answer (%w); check: zero doctor", name, err)
			}
			time.Sleep(readyPoll)
			continue
		}
		errs = 0
		if ph != "" && ph != *last {
			*last = ph
			if p.Phase != nil {
				p.Phase("  sandbox " + ph)
			} else {
				PhaseLine("  sandbox " + ph)
			}
		}
		switch ph {
		case "Ready":
			return nil
		case "Error", "Failed":
			return fmt.Errorf("sandbox %s failed to provision (phase %s); check: openshell --gateway %s sandbox get %s", name, ph, p.gatewayName(), name)
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("sandbox %s not ready %s after create (phase %q); check: zero doctor", name, ReadyTimeout, ph)
		}
		time.Sleep(readyPoll)
	}
}

func (p Provider) gatewayName() string {
	if p.Gateway == "" {
		return DefaultGateway
	}
	return p.Gateway
}

func (p Provider) Delete(name string) error {
	_, err := p.sh("sandbox", "delete", name)
	return err
}

func (p Provider) Stop(name string) error {
	_, err := p.sh("sandbox", "stop", name)
	return err
}

// Start waits until the sandbox is ready again.
func (p Provider) Start(name string) error {
	if _, err := p.sh("sandbox", "start", name); err != nil {
		return err
	}
	ph := ""
	for i := 0; i < 60; i++ {
		var err error
		if ph, err = p.sandboxPhase(name); err == nil && ph == "Ready" {
			return nil
		}
		time.Sleep(time.Second)
	}
	return fmt.Errorf("sandbox %s not ready 60s after start (phase %s); check: zero doctor", name, ph)
}

// Stopped reports a sandbox that is not running: openshell stops it (Stopped)
// or suspends it (Suspended). Both need zero up to run again.
func (p Provider) Stopped(name string) bool {
	ph, _ := p.sandboxPhase(name)
	return ph == "Stopped" || ph == "Suspended"
}

// sandboxPhase is the phase of the sandbox, or "" with the error when
// openshell did not answer. The error is returned, not dropped: a gateway that
// is down looked like an empty phase and waited the full ReadyTimeout (#402).
func (p Provider) sandboxPhase(name string) (string, error) {
	out, err := p.sh("sandbox", "get", name)
	if err != nil {
		return "", err
	}
	return phaseOf(out), nil
}

// phaseOf reads the Phase line of openshell sandbox get.
func phaseOf(out string) string {
	for _, l := range strings.Split(out, "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(l), "Phase:"); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func (p Provider) SSHConfig(name string) (string, error) {
	return p.sh("sandbox", "ssh-config", name)
}

func (p Provider) HostAlias(name string) string { return "openshell-" + name + ".default" }

func (p Provider) Upload(name, src, dst string) error {
	_, err := p.sh("sandbox", "upload", name, src, dst)
	return err
}

func (p Provider) AllowEgress(name, rule, binary, access string, hosts []string) error {
	// One endpoint per call; each --wait costs seconds, so only the last waits.
	for i, h := range hosts {
		args := []string{"policy", "update", name,
			"--rule-name", rule,
			"--binary", binary,
			"--add-endpoint", h + ":443:" + access + ":rest:enforce"}
		if i == len(hosts)-1 {
			args = append(args, "--wait")
		}
		if _, err := p.sh(args...); err != nil {
			return fmt.Errorf("%s: %w", h, err)
		}
	}
	return nil
}

func (p Provider) SetRule(name, rule string, spec map[string]any) error {
	out, err := p.sh("policy", "get", name, "--base")
	if err != nil {
		return err
	}
	_, base, ok := strings.Cut(out, "\n---\n")
	if !ok {
		return fmt.Errorf("policy get %s: no policy in the answer", name)
	}
	b, err := PolicyWith([]byte(base), rule, spec)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp("", name+"-policy-*.yaml")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		return err
	}
	tmp.Close()
	if _, err := p.sh("policy", "set", name, "--policy", tmp.Name(), "--wait"); err != nil {
		return fmt.Errorf("apply rule %s to %s (%w); check: zero doctor, then run zero up again", rule, name, err)
	}
	return nil
}

// ImportCredentialType imports a provider profile. `profile update` needs a
// resource_version, so an existing profile is kept; after editing one run
// `openshell profile delete <id>` once.
func (p Provider) ImportCredentialType(t core.CredentialType) error {
	spec, err := ProfileYAML(t)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp("", t.ID+"-*.yaml")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(spec); err != nil {
		return err
	}
	tmp.Close()
	if _, err := p.sh("profile", "import", "-f", tmp.Name()); err != nil &&
		!strings.Contains(err.Error(), "already exists") {
		return err
	}
	return nil
}

// BindCredential passes the secret via env lookup, never in argv.
func (p Provider) BindCredential(id, typ, env, secret string) error {
	p.sh("provider", "delete", id)
	cmd := exec.Command(Bin, p.args("provider", "create", "--name", id, "--type", typ, "--credential", env)...)
	cmd.Env = append(os.Environ(), env+"="+secret)
	if b, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("provider create: %v: %s", err, strings.TrimSpace(string(b)))
	}
	return nil
}

// BindGrant makes a provider whose credential the supervisor fetches itself.
func (p Provider) BindGrant(id, typ string) error {
	p.sh("provider", "delete", id)
	if _, err := p.sh("provider", "create", "--name", id, "--type", typ, "--runtime-credentials"); err != nil {
		return fmt.Errorf("provider create: %w", err)
	}
	return nil
}

// UnbindCredential deletes the binding; the error says it may still hold its secret.
func (p Provider) UnbindCredential(id string) error {
	if _, err := p.sh("provider", "delete", id); err != nil {
		return fmt.Errorf("provider delete %s: %w", id, err)
	}
	return nil
}

// CredentialBound asks openshell for the binding on this gateway. Only the
// answer "provider not found" means absent; any other failure is an error.
func (p Provider) CredentialBound(id string) (bool, error) {
	_, err := p.sh("provider", "get", id)
	if err == nil {
		return true, nil
	}
	if strings.Contains(err.Error(), "provider not found") {
		return false, nil
	}
	return false, fmt.Errorf("provider get %s on gateway %s: %w", id, p.gatewayName(), err)
}

// RotateCredential passes the secret via env lookup, never in argv.
func (p Provider) RotateCredential(id, env, secret string) error {
	cmd := exec.Command(Bin, p.args("provider", "update", id, "--credential", env)...)
	cmd.Env = append(os.Environ(), env+"="+secret)
	if b, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("provider update: %v: %s", err, strings.TrimSpace(string(b)))
	}
	return nil
}

// AttachCredential does not wait: until a rule binds the credential to a
// host the sandbox withholds it, and the rule can only name an attached one
// (PoC 20).
func (p Provider) AttachCredential(name, id string) error {
	_, err := p.sh("sandbox", "provider", "attach", name, id)
	return err
}

func (p Provider) DetachCredential(name, id string) {
	p.sh("sandbox", "provider", "detach", "--wait", name, id)
}

func (p Provider) CredentialReady(name, id string) error {
	_, err := p.sh("sandbox", "provider", "status", "--wait", name, id)
	return err
}

// ComputeDriverOf names this gateway's compute driver (podman, docker or vm);
// the mount settings are passed under that name (ADR 0057).
func (p Provider) ComputeDriverOf() (string, error) {
	out, err := p.sh("gateway", "info")
	if err != nil {
		return "", err
	}
	if d := ParseComputeDriver(out); d != "" {
		return d, nil
	}
	return "", fmt.Errorf("openshell gateway info names no compute driver zero knows (podman, docker, vm)")
}

func ParseComputeDriver(info string) string {
	lines := strings.Split(info, "\n")
	for i, l := range lines {
		if strings.TrimSpace(l) == "Compute drivers:" && i+1 < len(lines) {
			if d := strings.TrimSpace(lines[i+1]); d == "docker" || d == "podman" || d == "vm" {
				return d
			}
		}
	}
	return ""
}
