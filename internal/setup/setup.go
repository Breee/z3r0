// Package setup is zero's host setup (ADR 0073): the root-owned file
// /etc/zero/setup.yaml that install reads, and the record of what install
// resolved, /var/lib/zero/paths, that everything else reads. Only root
// decides what root and the service user run (P3), so a path counts only if
// root owns it and its directories and nobody else can write them.
package setup

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"go.yaml.in/yaml/v3"
)

const (
	File      = "/etc/zero/setup.yaml"
	PathsFile = "/var/lib/zero/paths"

	// NoOpencode is what install says when opencode is not found: zero then
	// has no GitHub Copilot sign-in to hand to sandboxes (ADR 0107).
	NoOpencode = "opencode is not found, so sandboxes get no GitHub Copilot sign-in; install opencode, or set opencode in " + File + ", then run: sudo zero install"

	// MinVersion is the oldest OpenShell zero runs with: separate driver
	// binaries and `gateway add` after the certificates (PoC 47).
	MinVersion = "0.1.12"
	// TestedVersion is the newest OpenShell zero was checked with; newer
	// ones get a warning, not a refusal.
	TestedVersion = "0.1.12"
)

// OpenShell names the OpenShell binaries; empty means found on PATH or next
// to the gateway.
type OpenShell struct {
	CLI       string `yaml:"cli,omitempty"`
	Gateway   string `yaml:"gateway,omitempty"`
	DriverDir string `yaml:"driver_dir,omitempty"`
	// Gateways overrides or adds gateways (ADR 0073 rule 3). Only the
	// `managed` key is read so far; entries are refused until #227 builds them.
	Gateways map[string]Gateway `yaml:"gateways,omitempty"`
}

// Gateway is one entry of openshell.gateways, with the keys of ADR 0073 rule 3.
// Managed is a pointer so that a missing key is told apart from `managed: false`.
// The keys parse so that the refusal names the entry; #227 validates and builds them.
type Gateway struct {
	Managed *bool  `yaml:"managed,omitempty"`
	Runtime string `yaml:"runtime,omitempty"`
	Port    int    `yaml:"port,omitempty"`
	Binary  string `yaml:"binary,omitempty"`
	URL     string `yaml:"url,omitempty"`
	CA      string `yaml:"ca,omitempty"`
	Cert    string `yaml:"cert,omitempty"`
	Key     string `yaml:"key,omitempty"`
}

// Identity configures the SPIRE part (ADR 0068, 0073). zero installs no SPIRE;
// absent spire_server/spire_agent means the binary on PATH, and an absent
// trust_domain means DefaultTrustDomain.
type Identity struct {
	// Enabled nil means: keep what install recorded.
	Enabled     *bool     `yaml:"enabled,omitempty"`
	SpireServer string    `yaml:"spire_server,omitempty"`
	SpireAgent  string    `yaml:"spire_agent,omitempty"`
	TrustDomain string    `yaml:"trust_domain,omitempty"`
	External    *External `yaml:"external,omitempty"`
}

// External is a SPIRE server zero does not run (ADR 0073). zero runs no server
// unit and creates no local CAs; the agents join Address with the x509pop
// certificate and key, and trust Bundle. Paths only: the files stay where they are.
type External struct {
	Address     string `yaml:"address"`
	TrustDomain string `yaml:"trust_domain"`
	Bundle      string `yaml:"bundle"`
	AgentCert   string `yaml:"agent_cert"`
	AgentKey    string `yaml:"agent_key"`
}

// DefaultTrustDomain is the SPIFFE trust domain when setup.yaml names none.
const DefaultTrustDomain = "openshell.local"

type Setup struct {
	OpenShell OpenShell `yaml:"openshell,omitempty"`
	Identity  Identity  `yaml:"identity,omitempty"`
	// Opencode is the opencode binary zero-cp runs for the GitHub Copilot
	// sign-in (ADR 0107). Empty means found on PATH at install, else none.
	Opencode string `yaml:"opencode,omitempty"`
}

// Paths is what install resolved and checked, and where each came from.
type Paths struct {
	CLI, CLIFrom             string
	Gateway, GatewayFrom     string
	DriverDir, DriverDirFrom string
	// Opencode is empty when install found none (ADR 0107): no sign-in is read.
	Opencode, OpencodeFrom string
	// Identity part; empty when not resolved (identity off).
	SpireServer, SpireServerFrom string
	SpireAgent, SpireAgentFrom   string
	TrustDomain                  string
	// External: the SPIRE server is not run here (identity.external).
	External bool
}

// stat is os.Stat; tests replace it.
var stat = os.Stat

// Load reads the setup file. A missing file is the default setup.
func Load(file string) (*Setup, error) {
	s := &Setup{}
	b, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := Trusted(file); err != nil {
		return nil, fmt.Errorf("%w; fix: sudo chown root:root %s && sudo chmod 644 %s", err, file, file)
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return s, nil
	}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(s); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	for _, p := range []struct{ key, val string }{
		{"openshell.cli", s.OpenShell.CLI},
		{"openshell.gateway", s.OpenShell.Gateway},
		{"openshell.driver_dir", s.OpenShell.DriverDir},
		{"opencode", s.Opencode},
	} {
		if p.val != "" && !filepath.IsAbs(p.val) {
			return nil, fmt.Errorf("%s: %s must be an absolute path, got %q", file, p.key, p.val)
		}
	}
	if err := checkGateways(file, s.OpenShell.Gateways); err != nil {
		return nil, err
	}
	for _, p := range []struct{ key, val string }{
		{"identity.spire_server", s.Identity.SpireServer},
		{"identity.spire_agent", s.Identity.SpireAgent},
	} {
		if p.val != "" && !filepath.IsAbs(p.val) {
			return nil, fmt.Errorf("%s: %s must be an absolute path, got %q", file, p.key, p.val)
		}
	}
	if td := s.Identity.TrustDomain; td != "" && !validTrustDomain.MatchString(td) {
		return nil, fmt.Errorf("%s: identity.trust_domain must be a lowercase SPIFFE trust domain, got %q", file, td)
	}
	if e := s.Identity.External; e != nil {
		if _, _, err := net.SplitHostPort(e.Address); err != nil {
			return nil, fmt.Errorf("%s: identity.external.address must be host:port, got %q", file, e.Address)
		}
		if !validTrustDomain.MatchString(e.TrustDomain) {
			return nil, fmt.Errorf("%s: identity.external.trust_domain must be a lowercase SPIFFE trust domain, got %q", file, e.TrustDomain)
		}
		for _, p := range []struct{ key, val string }{
			{"identity.external.bundle", e.Bundle},
			{"identity.external.agent_cert", e.AgentCert},
			{"identity.external.agent_key", e.AgentKey},
		} {
			if !filepath.IsAbs(p.val) {
				return nil, fmt.Errorf("%s: %s must be an absolute path, got %q", file, p.key, p.val)
			}
		}
	}
	return s, nil
}

// checkGateways refuses openshell.gateways entries until #227 builds them. A
// gateway you run yourself (managed: false) is named in the error: zero cannot
// reach or attest it yet and must not treat it as a managed one (#322).
func checkGateways(file string, gws map[string]Gateway) error {
	names := make([]string, 0, len(gws))
	for name := range gws {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if m := gws[name].Managed; m != nil && !*m {
			return fmt.Errorf("%s: openshell.gateways.%s: managed: false is refused: zero cannot run or attest a gateway you run yourself yet (#227); remove the entry", file, name)
		}
		return fmt.Errorf("%s: openshell.gateways.%s: gateway entries are not supported yet (#227); remove the entry", file, name)
	}
	return nil
}

// validTrustDomain is the SPIFFE trust domain form: lowercase letters, digits,
// '.', '-' and '_'.
var validTrustDomain = regexp.MustCompile(`^[a-z0-9._-]{1,255}$`)

// ResolveIdentity finds the SPIRE server and agent (ADR 0073): the override
// variable, then the setup file, then PATH; the trust domain from the setup
// file, else DefaultTrustDomain.
func (s *Setup) ResolveIdentity(env func(string) string, look func(string) (string, error)) (Paths, error) {
	var p Paths
	var err error
	if e := s.Identity.External; e != nil {
		return s.resolveExternal(env, look)
	}
	if p.SpireServer, p.SpireServerFrom, err = pick("spire-server", "identity.spire_server", "ZERO_SPIRE_SERVER_BIN", env, s.Identity.SpireServer, look,
		"install SPIRE (sudo uniget install spire, or a distro package)"); err != nil {
		return p, err
	}
	if p.SpireAgent, p.SpireAgentFrom, err = pick("spire-agent", "identity.spire_agent", "ZERO_SPIRE_AGENT_BIN", env, s.Identity.SpireAgent, look,
		"install SPIRE (sudo uniget install spire, or a distro package)"); err != nil {
		return p, err
	}
	p.TrustDomain = s.Identity.TrustDomain
	if p.TrustDomain == "" {
		p.TrustDomain = DefaultTrustDomain
	}
	return p, nil
}

// resolveExternal checks what an external SPIRE server needs: the agent binary
// (no server binary), and root-owned bundle and certificate, plus a key only
// its owner can read.
func (s *Setup) resolveExternal(env func(string) string, look func(string) (string, error)) (Paths, error) {
	e := s.Identity.External
	var p Paths
	var err error
	if p.SpireAgent, p.SpireAgentFrom, err = pick("spire-agent", "identity.spire_agent", "ZERO_SPIRE_AGENT_BIN", env, s.Identity.SpireAgent, look,
		"install SPIRE (sudo uniget install spire, or a distro package)"); err != nil {
		return p, err
	}
	for _, f := range []string{e.Bundle, e.AgentCert} {
		if err := Trusted(f); err != nil {
			return p, fmt.Errorf("identity.external: %w; install it owned by root", err)
		}
	}
	fi, err := stat(e.AgentKey)
	if err != nil || !fi.Mode().IsRegular() {
		return p, fmt.Errorf("identity.external.agent_key: %s is not a file", e.AgentKey)
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return p, fmt.Errorf("identity.external.agent_key: %s must be 0600", e.AgentKey)
	}
	if err := Trusted(e.AgentKey); err != nil {
		return p, fmt.Errorf("identity.external.agent_key: %w; install it owned by root", err)
	}
	p.TrustDomain = e.TrustDomain
	p.External = true
	return p, nil
}

// Trusted refuses a path unless root owns it and every directory above it,
// and none of them is writable by group or others. A chain of symbolic links
// is followed one link at a time: whoever can write a directory holding one
// of the links could point it elsewhere.
func Trusted(path string) error {
	seen := map[string]bool{}
	cur := path
	for range 40 {
		dir, err := filepath.EvalSymlinks(filepath.Dir(cur))
		if err != nil {
			return err
		}
		for d := dir; ; d = filepath.Dir(d) {
			if !seen[d] {
				seen[d] = true
				if err := rootOnly(d); err != nil {
					return err
				}
			}
			if d == "/" || d == "." {
				break
			}
		}
		cur = filepath.Join(dir, filepath.Base(cur))
		fi, err := os.Lstat(cur)
		if err != nil {
			return err
		}
		if fi.Mode()&fs.ModeSymlink == 0 {
			return rootOnly(cur)
		}
		t, err := os.Readlink(cur)
		if err != nil {
			return err
		}
		if !filepath.IsAbs(t) {
			t = filepath.Join(dir, t)
		}
		cur = t
	}
	return fmt.Errorf("%s: too many symbolic links", path)
}

// rootOnly refuses a file or directory not owned by root or writable by group
// or others; a sticky directory like /tmp is refused too, since others may
// still place files there.
func rootOnly(p string) error {
	fi, err := stat(p)
	if err != nil {
		return err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return fmt.Errorf("%s: cannot read its owner", p)
	}
	if st.Uid != 0 {
		return fmt.Errorf("%s is not owned by root", p)
	}
	if fi.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("%s is writable by others than root", p)
	}
	return nil
}

// Drivers maps a runtime to the OpenShell driver it needs.
var Drivers = map[string]string{
	"podman":          "openshell-driver-podman",
	"docker-rootless": "openshell-driver-docker",
	"docker":          "openshell-driver-docker",
	"vm":              "openshell-driver-vm",
}

// Resolve finds and checks the binaries for the given runtimes: an explicit
// override (env), then the setup file, then PATH; drivers in driver_dir, else
// next to the gateway.
func (s *Setup) Resolve(env func(string) string, look func(string) (string, error), runtimes []string) (Paths, error) {
	var p Paths
	var err error
	if p.CLI, p.CLIFrom, err = pick("openshell", "openshell.cli", "ZERO_OPENSHELL_BIN", env, s.OpenShell.CLI, look,
		"install it: sudo uniget install openshell"); err != nil {
		return p, err
	}
	if p.Gateway, p.GatewayFrom, err = pick("openshell-gateway", "openshell.gateway", "ZERO_OPENSHELL_GATEWAY_BIN", env, s.OpenShell.Gateway, look,
		"install it: sudo uniget install openshell"); err != nil {
		return p, err
	}
	if p.DriverDir, p.DriverDirFrom, err = driverDir(s.OpenShell.DriverDir, p.Gateway, runtimes); err != nil {
		return p, err
	}
	if p.Opencode, p.OpencodeFrom, err = optionalPick("opencode", "opencode", "ZERO_OPENCODE_BIN", env, s.Opencode, look,
		"install opencode"); err != nil {
		return p, err
	}
	return p, nil
}

// optionalPick is pick for a binary zero can run without: when none is
// configured and PATH has none, it returns "" and no error. Install says so
// (NoOpencode); it is never silent at use.
func optionalPick(name, key, envKey string, env func(string) string, configured string, look func(string) (string, error), install string) (string, string, error) {
	if env(envKey) == "" && configured == "" {
		if _, err := look(name); err != nil {
			return "", "", nil
		}
	}
	return pick(name, key, envKey, env, configured, look, install)
}

// pick returns the path and where it came from: the override variable, the
// setup file or PATH.
func pick(name, key, envKey string, env func(string) string, configured string, look func(string) (string, error), install string) (string, string, error) {
	path, from := env(envKey), envKey
	if path != "" && !filepath.IsAbs(path) {
		return "", "", fmt.Errorf("%s must be an absolute path, got %q", envKey, path)
	}
	if path == "" {
		path, from = configured, File
	}
	if path == "" {
		found, err := look(name)
		if err != nil {
			return "", "", fmt.Errorf("%s not found; %s, or set %s in %s", name, install, key, File)
		}
		path, from = found, "PATH"
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", "", err
	}
	// The fix names where the bad value came from.
	fix := fmt.Sprintf("%s, or set %s in %s", install, key, File)
	switch from {
	case File:
		fix = fmt.Sprintf("fix %s in %s, or remove it to use %s from PATH", key, File, name)
	case envKey:
		fix = fmt.Sprintf("fix %s, or leave it unset", envKey)
	}
	fi, err := stat(abs)
	if err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm()&0o111 == 0 {
		return "", "", fmt.Errorf("%s: %s is not an executable file; %s", name, abs, fix)
	}
	if err := Trusted(abs); err != nil {
		return "", "", fmt.Errorf("%s: %w; install it owned by root, or %s", name, err, strings.TrimPrefix(fix, install+", or "))
	}
	return abs, from, nil
}

// driverDir is the configured directory, else the first one that holds every
// needed driver: <gateway dir>/../libexec/openshell, <gateway dir>,
// /usr/libexec/openshell, /usr/local/libexec/openshell.
func driverDir(configured, gateway string, runtimes []string) (string, string, error) {
	var need []string
	for _, rt := range runtimes {
		if d, ok := Drivers[rt]; ok && !slices.Contains(need, d) {
			need = append(need, d)
		}
	}
	dirs, from := []string{configured}, File
	if configured == "" {
		from = "found next to the gateway"
		gd := filepath.Dir(gateway)
		dirs = []string{filepath.Join(filepath.Dir(gd), "libexec", "openshell"), gd, "/usr/libexec/openshell", "/usr/local/libexec/openshell"}
	}
	for _, d := range dirs {
		if holds(d, need) {
			for _, n := range need {
				if err := Trusted(filepath.Join(d, n)); err != nil {
					return "", "", fmt.Errorf("%s: %w; install it owned by root, or set openshell.driver_dir in %s", n, err, File)
				}
			}
			return d, from, nil
		}
	}
	return "", "", &DriverError{Missing: need, msg: fmt.Sprintf("%s not found in %s; install the OpenShell drivers next to openshell-gateway (PREFIX/libexec/openshell), or set openshell.driver_dir in %s",
		strings.Join(need, ", "), strings.Join(dirs, ", "), File)}
}

// DriverError is an OpenShell driver that is not installed.
type DriverError struct {
	Missing []string
	msg     string
}

func (e *DriverError) Error() string { return e.msg }

func holds(dir string, names []string) bool {
	for _, n := range names {
		fi, err := stat(filepath.Join(dir, n))
		if err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm()&0o111 == 0 {
			return false
		}
	}
	return true
}

// CheckVersions refuses a CLI and gateway that differ or are older than
// MinVersion; a version newer than TestedVersion is a warning.
func CheckVersions(cli, gateway string) (warning string, err error) {
	if cli == "" || gateway == "" {
		return "", fmt.Errorf("openshell or openshell-gateway does not report its version; install OpenShell again: sudo uniget install openshell")
	}
	if cli != gateway {
		return "", fmt.Errorf("openshell %s and openshell-gateway %s differ; install both from the same OpenShell release", cli, gateway)
	}
	c, err := compare(cli, MinVersion)
	if err != nil {
		return "", fmt.Errorf("openshell version %q: %w", cli, err)
	}
	if c < 0 {
		return "", fmt.Errorf("OpenShell %s is older than %s, the oldest zero runs with; update it: sudo uniget install openshell", cli, MinVersion)
	}
	if c, _ := compare(cli, TestedVersion); c > 0 {
		return fmt.Sprintf("OpenShell %s is newer than %s, the newest zero was tested with", cli, TestedVersion), nil
	}
	return "", nil
}

// compare compares dotted numeric versions.
func compare(a, b string) (int, error) {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < max(len(pa), len(pb)); i++ {
		var x, y int
		var err error
		if i < len(pa) {
			if x, err = strconv.Atoi(pa[i]); err != nil {
				return 0, fmt.Errorf("not a version")
			}
		}
		if i < len(pb) {
			if y, err = strconv.Atoi(pb[i]); err != nil {
				return 0, fmt.Errorf("not a version")
			}
		}
		if x != y {
			if x < y {
				return -1, nil
			}
			return 1, nil
		}
	}
	return 0, nil
}

// WritePaths records what install resolved; it replaces the file at once.
func WritePaths(file string, p Paths) error {
	body := fmt.Sprintf("cli=%s\ncli_from=%s\ngateway=%s\ngateway_from=%s\ndriver_dir=%s\ndriver_dir_from=%s\n"+
		"opencode=%s\nopencode_from=%s\n"+
		"spire_server=%s\nspire_server_from=%s\nspire_agent=%s\nspire_agent_from=%s\ntrust_domain=%s\nspire_external=%t\n",
		p.CLI, p.CLIFrom, p.Gateway, p.GatewayFrom, p.DriverDir, p.DriverDirFrom,
		p.Opencode, p.OpencodeFrom,
		p.SpireServer, p.SpireServerFrom, p.SpireAgent, p.SpireAgentFrom, p.TrustDomain, p.External)
	f, err := os.CreateTemp(filepath.Dir(file), ".paths-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.WriteString(body); err != nil {
		f.Close()
		return err
	}
	if err := f.Chmod(0o644); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), file)
}

// ReadPaths reads the record. A missing record is empty Paths.
func ReadPaths(file string) (Paths, error) {
	var p Paths
	b, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	for _, l := range strings.Split(string(b), "\n") {
		k, v, ok := strings.Cut(l, "=")
		if !ok {
			continue
		}
		switch k {
		case "cli":
			p.CLI = v
		case "cli_from":
			p.CLIFrom = v
		case "gateway":
			p.Gateway = v
		case "gateway_from":
			p.GatewayFrom = v
		case "driver_dir":
			p.DriverDir = v
		case "driver_dir_from":
			p.DriverDirFrom = v
		case "opencode":
			p.Opencode = v
		case "opencode_from":
			p.OpencodeFrom = v
		case "spire_server":
			p.SpireServer = v
		case "spire_server_from":
			p.SpireServerFrom = v
		case "spire_agent":
			p.SpireAgent = v
		case "spire_agent_from":
			p.SpireAgentFrom = v
		case "trust_domain":
			p.TrustDomain = v
		case "spire_external":
			p.External = v == "true"
		}
	}
	return p, nil
}

// CLI is the openshell CLI install recorded, or "openshell" from PATH when
// there is no record yet; zero doctor reports a record it cannot read.
func CLI() string {
	if p, err := ReadPaths(PathsFile); err == nil && p.CLI != "" {
		return p.CLI
	}
	return "openshell"
}

// MissingDrivers lists the runtimes' drivers that dir does not hold.
func MissingDrivers(dir string, runtimes []string) []string {
	var out []string
	for _, rt := range runtimes {
		if d, ok := Drivers[rt]; ok && !holds(dir, []string{d}) && !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	return out
}
