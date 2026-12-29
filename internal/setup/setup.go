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
	"strconv"
	"strings"
	"syscall"

	"go.yaml.in/yaml/v3"
)

const (
	File      = "/etc/zero/setup.yaml"
	PathsFile = "/var/lib/zero/paths"

	// MinVersion is the oldest OpenShell zero runs with: the integrated
	// openshelld package (ADR 0094, PoC 55). Stable 0.1.14 is not yet
	// published; the prerelease is the oldest that ships openshelld.
	MinVersion = "0.1.15-pre.5"
	// TestedVersion is the newest OpenShell zero was checked with; newer
	// ones get a warning, not a refusal.
	TestedVersion = "0.1.15-pre.5"
)

// OpenShell names the OpenShell binaries; empty means found on PATH.
type OpenShell struct {
	CLI    string `yaml:"cli,omitempty"`
	Daemon string `yaml:"daemon,omitempty"`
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
}

// Paths is what install resolved and checked, and where each came from.
// Daemon is openshelld: one process serves every sandbox runtime (ADR 0094).
type Paths struct {
	CLI, CLIFrom       string
	Daemon, DaemonFrom string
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
		{"openshell.daemon", s.OpenShell.Daemon},
	} {
		if p.val != "" && !filepath.IsAbs(p.val) {
			return nil, fmt.Errorf("%s: %s must be an absolute path, got %q", file, p.key, p.val)
		}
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
		"install SPIRE (distro package, release tarball or container)"); err != nil {
		return p, err
	}
	if p.SpireAgent, p.SpireAgentFrom, err = pick("spire-agent", "identity.spire_agent", "ZERO_SPIRE_AGENT_BIN", env, s.Identity.SpireAgent, look,
		"install SPIRE (distro package, release tarball or container)"); err != nil {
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
		"install SPIRE (distro package, release tarball or container)"); err != nil {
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

// Resolve finds the CLI and the daemon: an explicit override (env), then the
// setup file, then PATH. The daemon serves every runtime, so no driver list.
func (s *Setup) Resolve(env func(string) string, look func(string) (string, error)) (Paths, error) {
	var p Paths
	var err error
	if p.CLI, p.CLIFrom, err = pick("openshell", "openshell.cli", "ZERO_OPENSHELL_BIN", env, s.OpenShell.CLI, look,
		"install it: uniget install openshell"); err != nil {
		return p, err
	}
	if p.Daemon, p.DaemonFrom, err = pick("openshelld", "openshell.daemon", "ZERO_OPENSHELLD_BIN", env, s.OpenShell.Daemon, look,
		"install it: uniget install openshell"); err != nil {
		return p, err
	}
	return p, nil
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

// CheckVersions refuses a CLI and gateway that differ or are older than
// MinVersion; a version newer than TestedVersion is a warning.
func CheckVersions(cli, daemon string) (warning string, err error) {
	if cli == "" || daemon == "" {
		return "", fmt.Errorf("openshell or openshelld does not report its version; install OpenShell again (e.g. uniget install openshell)")
	}
	if cli != daemon {
		return "", fmt.Errorf("openshell %s and openshelld %s differ; install both from the same OpenShell release", cli, daemon)
	}
	c, err := compare(cli, MinVersion)
	if err != nil {
		return "", fmt.Errorf("openshell version %q: %w", cli, err)
	}
	if c < 0 {
		return "", fmt.Errorf("OpenShell %s is older than %s, the oldest zero runs with; update it: uniget install openshell", cli, MinVersion)
	}
	if c, _ := compare(cli, TestedVersion); c > 0 {
		return fmt.Sprintf("OpenShell %s is newer than %s, the newest zero was tested with", cli, TestedVersion), nil
	}
	return "", nil
}

// compare orders two versions: the dotted numeric core, then the prerelease
// (`0.1.15-pre.5` sorts before `0.1.15`; prerelease parts compare numerically
// when both are numbers, else as text). A leading "v" is ignored.
func compare(a, b string) (int, error) {
	ca, pa, err := splitVersion(a)
	if err != nil {
		return 0, err
	}
	cb, pb, err := splitVersion(b)
	if err != nil {
		return 0, err
	}
	for i := 0; i < max(len(ca), len(cb)); i++ {
		x, y := 0, 0
		if i < len(ca) {
			x = ca[i]
		}
		if i < len(cb) {
			y = cb[i]
		}
		if x != y {
			return sign(x - y), nil
		}
	}
	switch {
	case pa == "" && pb == "":
		return 0, nil
	case pa == "":
		return 1, nil
	case pb == "":
		return -1, nil
	}
	return comparePre(pa, pb), nil
}

func sign(n int) int {
	switch {
	case n < 0:
		return -1
	case n > 0:
		return 1
	}
	return 0
}

// splitVersion returns the numeric core and the prerelease (empty for a release).
func splitVersion(v string) ([]int, string, error) {
	v = strings.TrimPrefix(v, "v")
	if i := strings.IndexByte(v, '+'); i >= 0 {
		v = v[:i]
	}
	core, pre, _ := strings.Cut(v, "-")
	var nums []int
	for _, p := range strings.Split(core, ".") {
		n, err := strconv.Atoi(p)
		if err != nil {
			return nil, "", fmt.Errorf("not a version")
		}
		nums = append(nums, n)
	}
	return nums, pre, nil
}

// comparePre orders two prerelease labels dot part by dot part.
func comparePre(a, b string) int {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < min(len(pa), len(pb)); i++ {
		x, errx := strconv.Atoi(pa[i])
		y, erry := strconv.Atoi(pb[i])
		switch {
		case errx == nil && erry == nil:
			if x != y {
				return sign(x - y)
			}
		case pa[i] != pb[i]:
			if pa[i] < pb[i] {
				return -1
			}
			return 1
		}
	}
	return sign(len(pa) - len(pb))
}

// WritePaths records what install resolved; it replaces the file at once.
func WritePaths(file string, p Paths) error {
	body := fmt.Sprintf("cli=%s\ncli_from=%s\ndaemon=%s\ndaemon_from=%s\n"+
		"spire_server=%s\nspire_server_from=%s\nspire_agent=%s\nspire_agent_from=%s\ntrust_domain=%s\nspire_external=%t\n",
		p.CLI, p.CLIFrom, p.Daemon, p.DaemonFrom,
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
		case "daemon":
			p.Daemon = v
		case "daemon_from":
			p.DaemonFrom = v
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
