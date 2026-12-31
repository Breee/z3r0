// Package zero implements the zero CLI: a per-repo OpenShell sandbox running
// `opencode serve`, with a local SSH forward for the web UI; the terminal UI runs inside the sandbox over ssh (ADR 0048).
package zero

import (
	_ "embed"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/policy"
	"github.com/Breee/z3r0/internal/sandbox/openshell"
	"github.com/Breee/z3r0/internal/workspace"
)

//go:embed policy.yaml
var policyYAML []byte

// servePort is where opencode serve listens inside the sandbox; the local
// forward maps a host port onto it.
const servePort = 4096

// Sandbox is the per-repo zero environment: one OpenShell sandbox plus local
// state (port, forward pid, ssh config) under the state dir.
type Sandbox struct {
	Name      string // the workspace's ID: sandbox, state, providers (ADR 0077)
	Workspace string // the workspace's name, for people
	// Runtime is the workspace's sandbox backend from its config, updated to the
	// one chosen for this sandbox at up. WantRuntime is the flag of this command.
	Runtime      string
	WantRuntime  string
	Directories  []string         // host directories of the workspace
	Tools        []string         // forge MCP tools of the workspace, "default" expanded
	MCPServers   []core.MCPServer // remote MCP servers behind the host relay (ADR 0098)
	Caps         []string         // policy.capabilities of the workspace
	Allow        []string         // policy.network.allow of the workspace
	Instructions []string         // instruction files on the host, absolute
	Skills       []string         // skill directories on the host, absolute
	// litellmSkills are the skill folders fetched from the LiteLLM sign-in at
	// this up (litellm_skills.go); set by up, never read from config.
	litellmSkills []string
	// Models the agents may use through the model proxy (exact names, ADR
	// 0105). ModelsAll: the workspace has no models key and litellm is set, so
	// the models are every model the user's sign-in lists at the proxy.
	// ModelsNone: an explicit models: [] (no models).
	Models     []string
	ModelsAll  bool
	ModelsNone bool
	Model      string
	// Image is the workspace's image: key, any reference; empty: devImage.
	Image string
	// preImage is the reference prepared by the CLI for this up (PrepareImage);
	// when set the server does not run podman for the image.
	preImage string
	// Build is the workspace's build: key; BuildApproved the hash the user approved.
	Build         *workspace.Build
	BuildApproved string
	// LiteLLM is the external LiteLLM's URL (config litellm, ADR 0105), or "".
	LiteLLM string
	Repo    string        // basename of the first directory
	Top     string        // first directory on the host
	Dir     string        // checkout path of the first directory inside the sandbox
	State   string        // local state dir (0700)
	Host    string        // ssh host alias from `openshell sandbox ssh-config`
	gw      string        // OpenShell gateway that holds this sandbox, always by name
	runtime core.Runtime  // set by tests only; nil: the provider of gw
	prog    *progressSink // this operation's step lines; nil: stderr (the CLI)

	Approve bool
	// decision is the user's yes for this operation (ADR 0096).
	decision *decision
	fresh    bool // the sandbox was made or started in this run
	keptKey  bool // the model key was kept in this run: nothing restarted opencode
	// MaxInput is the size limit for input directories in bytes; 0 means the default.
	MaxInput int64 // --approve: accept a wider policy without asking
}

// setGateway routes every openshell call (and ssh ProxyCommand) to gw. An old
// empty state value becomes the podman gateway by name.
func (s *Sandbox) setGateway(gw string) {
	s.gw = openshell.GatewayName(gw)
}

// rt is the sandbox system of this sandbox: the provider of its own gateway,
// unless a test has set another one.
func (s *Sandbox) rt() core.Runtime {
	if s.runtime != nil {
		return s.runtime
	}
	p := openshell.For(s.gw)
	p.Phase = s.phaseLine
	return p
}

// resolveRuntime fixes the backend and gateway before a sandbox is made or
// brought up. An existing sandbox keeps the backend it was made with.
func (s *Sandbox) resolveRuntime() error {
	if s.WantRuntime == "vm" {
		if !isVM(s.gw) && s.exists() {
			return fmt.Errorf("%s exists on gateway %s; zero rm first", s.Name, s.gw)
		}
		s.Runtime = "vm"
		s.setGateway(openshell.VMGateway)
	}
	if isVM(s.gw) {
		if !slices.Contains(installedRuntimes(), "vm") {
			return fmt.Errorf("MicroVM is not set up; run: sudo zero install --vm")
		}
		// A container backend flag cannot move a sandbox that already runs
		// as a MicroVM.
		if s.WantRuntime != "" && s.WantRuntime != "vm" && s.exists() {
			return fmt.Errorf("workspace %s runs on the MicroVM gateway; zero rm first to change the sandbox backend", s.workspace())
		}
		return nil
	}
	recorded := ""
	if s.exists() {
		recorded = s.read("runtime")
	}
	rtName, err := chooseRuntime(s.workspace(), s.WantRuntime, s.Runtime, recorded, installedRuntimes())
	if err != nil {
		return err
	}
	s.Runtime = rtName
	s.setGateway(openshell.Gateways[rtName])
	return nil
}

func (s *Sandbox) path(parts ...string) string {
	if s.State == "" {
		return ""
	}
	return filepath.Join(append([]string{s.State}, parts...)...)
}

func (s *Sandbox) url(port int) string {
	return fmt.Sprintf("http://127.0.0.1:%d", port)
}

func (s *Sandbox) ensureState() error {
	if err := os.MkdirAll(s.State, 0o700); err != nil {
		return fmt.Errorf("state dir %s: %w", s.State, err)
	}
	return nil
}

// acquireLock takes an exclusive flock on the state dir so concurrent zero
// commands on the same repo cannot interleave sandbox mutations.
func (s *Sandbox) acquireLock() (*lock, error) {
	if err := s.ensureState(); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(s.path("lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, fmt.Errorf("another zero command is running for %s; run this one again when it has ended", s.Name)
	}
	return &lock{f: f}, nil
}

type lock struct{ f *os.File }

func (l *lock) release() {
	syscall.Flock(int(l.f.Fd()), syscall.LOCK_UN)
	l.f.Close()
}

func (s *Sandbox) read(name string) string {
	b, err := os.ReadFile(s.path(name))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func (s *Sandbox) write(name, val string, mode os.FileMode) error {
	return os.WriteFile(s.path(name), []byte(val), mode)
}

// port returns the local forward port: the stored one if still free,
// otherwise a freshly allocated port (guards against port collisions).
func (s *Sandbox) port() (int, error) {
	if raw := s.read("port"); raw != "" {
		if p, err := strconv.Atoi(raw); err == nil && portFree(p) {
			return p, nil
		}
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, fmt.Errorf("allocate port: %w", err)
	}
	p := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	if err := s.write("port", strconv.Itoa(p), 0o600); err != nil {
		return 0, err
	}
	return p, nil
}

func portFree(p int) bool {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
	if err != nil {
		return false
	}
	ln.Close()
	return true
}

func (s *Sandbox) exists() bool {
	return s.rt().Exists(s.Name)
}

// ssh runs a script on the sandbox via the generated ssh config. Output and
// error text come from the sandbox and are returned without control
// characters.
func (s *Sandbox) ssh(script string) (string, error) {
	out, err := core.Sh("ssh", "-F", s.path("ssh.conf"), s.Host, script)
	if err != nil {
		err = errors.New(core.Clean(err.Error()))
	}
	return core.Clean(out), err
}

// probeServe asks the API through the forward. Without a paired browser the
// service answers 401 as JSON; the web UI answers 200 HTML on other paths.
func probeServe(port int) error {
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/api/session", port))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
		return fmt.Errorf("HTTP %d, content type %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	return nil
}

// devImage is built and cosign-signed by .github/workflows/dev-image.yml (ADR 0028).
const devImage = "ghcr.io/breee/z3r0-dev@sha256:a6d406ae281bd0065f873b77a3521316f0d687df4cde3465298dc3163dfcf1af"

// workspacePolicy is the policy the workspace config holds (ADR 0082).
func (s *Sandbox) workspacePolicy() policy.Policy {
	var p policy.Policy
	p.Capabilities = slices.Clone(s.Caps)
	p.Network.Allow = slices.Clone(s.Allow)
	return p
}
