package setup

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// fakeInfo reports a chosen owner and permissions for a real file.
type fakeInfo struct {
	name string
	mode fs.FileMode
	uid  uint32
}

func (f fakeInfo) Name() string       { return f.name }
func (f fakeInfo) Size() int64        { return 0 }
func (f fakeInfo) Mode() fs.FileMode  { return f.mode }
func (f fakeInfo) ModTime() time.Time { return time.Time{} }
func (f fakeInfo) IsDir() bool        { return f.mode.IsDir() }
func (f fakeInfo) Sys() any           { return &syscall.Stat_t{Uid: f.uid} }

// host makes a temp tree that counts as root-owned and 0755/0644, except
// paths marked with notRoot or writable. Everything outside it is a root-owned
// 0755 directory, so the real /tmp above the tree does not interfere.
type host struct {
	root     string
	notRoot  map[string]bool
	writable map[string]bool
}

func newHost(t *testing.T) *host {
	t.Helper()
	h := &host{root: t.TempDir(), notRoot: map[string]bool{}, writable: map[string]bool{}}
	old := stat
	stat = func(p string) (fs.FileInfo, error) {
		if !strings.HasPrefix(p, h.root) {
			return fakeInfo{name: filepath.Base(p), mode: fs.ModeDir | 0o755}, nil
		}
		fi, err := os.Stat(p)
		if err != nil {
			return nil, err
		}
		mode := fi.Mode().Type() | fi.Mode().Perm()&^0o022
		if h.writable[p] {
			mode |= 0o002
		}
		var uid uint32
		if h.notRoot[p] {
			uid = 1000
		}
		return fakeInfo{name: fi.Name(), mode: mode, uid: uid}, nil
	}
	t.Cleanup(func() { stat = old })
	return h
}

func (h *host) path(rel string) string { return filepath.Join(h.root, rel) }

func (h *host) file(t *testing.T, rel, body string, mode fs.FileMode) string {
	t.Helper()
	p := h.path(rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
	return p
}

// install lays out an OpenShell like a /usr/local install: PREFIX/bin/openshell
// and PREFIX/bin/openshelld, the one daemon (ADR 0094).
func (h *host) install(t *testing.T, prefix string) (cli, daemon string) {
	cli = h.file(t, prefix+"/bin/openshell", "", 0o755)
	daemon = h.file(t, prefix+"/bin/openshelld", "", 0o755)
	return cli, daemon
}

func noEnv(string) string { return "" }

func lookIn(dir string) func(string) (string, error) {
	return func(name string) (string, error) {
		p := filepath.Join(dir, name)
		if _, err := os.Stat(p); err != nil {
			return "", errors.New("not found")
		}
		return p, nil
	}
}

func TestLoadMissingIsDefault(t *testing.T) {
	h := newHost(t)
	s, err := Load(h.path("etc/zero/setup.yaml"))
	if err != nil || s.OpenShell.CLI != "" || s.OpenShell.Daemon != "" || s.Identity.Enabled != nil {
		t.Fatalf("got %+v, %v; want default setup", s, err)
	}
}

func TestLoad(t *testing.T) {
	h := newHost(t)
	f := h.file(t, "etc/zero/setup.yaml", "# host setup\nopenshell:\n  daemon: /opt/os/bin/openshelld\n", 0o644)
	s, err := Load(f)
	if err != nil {
		t.Fatal(err)
	}
	if s.OpenShell.Daemon != "/opt/os/bin/openshelld" || s.OpenShell.CLI != "" {
		t.Fatalf("got %+v", s.OpenShell)
	}
}

func TestLoadRefuses(t *testing.T) {
	cases := []struct {
		name, body, want string
		mark             func(h *host, f string)
	}{
		{"unknown key", "system_user: zero\n", "system_user", nil},
		{"relative path", "openshell:\n  cli: bin/openshell\n", "must be an absolute path", nil},
		{"not owned by root", "openshell: {}\n", "not owned by root; fix: sudo chown root:root", func(h *host, f string) { h.notRoot[f] = true }},
		{"writable by others", "openshell: {}\n", "writable by others than root", func(h *host, f string) { h.writable[f] = true }},
		{"directory writable by others", "openshell: {}\n", "writable by others than root", func(h *host, f string) { h.writable[filepath.Dir(f)] = true }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHost(t)
			f := h.file(t, "etc/zero/setup.yaml", c.body, 0o644)
			if c.mark != nil {
				c.mark(h, f)
			}
			_, err := Load(f)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want error containing %q", err, c.want)
			}
		})
	}
}

func TestResolveDefaultLayout(t *testing.T) {
	h := newHost(t)
	cli, d := h.install(t, "usr/local")
	p, err := (&Setup{}).Resolve(noEnv, lookIn(h.path("usr/local/bin")))
	if err != nil {
		t.Fatal(err)
	}
	want := Paths{CLI: cli, CLIFrom: "PATH", Daemon: d, DaemonFrom: "PATH"}
	if p != want {
		t.Fatalf("got %+v, want %+v", p, want)
	}
}

func TestResolveConfiguredAndOverride(t *testing.T) {
	h := newHost(t)
	h.install(t, "usr/local")
	_, d := h.install(t, "opt/os")
	cli2 := h.file(t, "opt/other/openshell", "", 0o755)
	s := &Setup{OpenShell: OpenShell{Daemon: d}}
	env := func(k string) string {
		if k == "ZERO_OPENSHELL_BIN" {
			return cli2
		}
		return ""
	}
	p, err := s.Resolve(env, lookIn(h.path("usr/local/bin")))
	if err != nil {
		t.Fatal(err)
	}
	if p.CLI != cli2 || p.CLIFrom != "ZERO_OPENSHELL_BIN" || p.Daemon != d || p.DaemonFrom != File {
		t.Fatalf("got %+v", p)
	}
}

func TestResolveOverrideRefused(t *testing.T) {
	h := newHost(t)
	h.install(t, "usr/local")
	bad := h.file(t, "home/u/openshell", "", 0o755)
	h.notRoot[bad] = true
	plain := h.file(t, "opt/x/openshell", "", 0o644)
	for val, want := range map[string]string{
		"bin/openshell": "ZERO_OPENSHELL_BIN must be an absolute path",
		bad:             "not owned by root; install it owned by root, or fix ZERO_OPENSHELL_BIN, or leave it unset",
		plain:           "is not an executable file; fix ZERO_OPENSHELL_BIN, or leave it unset",
	} {
		env := func(k string) string {
			if k == "ZERO_OPENSHELL_BIN" {
				return val
			}
			return ""
		}
		if _, err := (&Setup{}).Resolve(env, lookIn(h.path("usr/local/bin"))); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", val, err, want)
		}
	}
}

func TestResolveRefuses(t *testing.T) {
	cases := []struct {
		name, want string
		prep       func(t *testing.T, h *host) *Setup
	}{
		{"no daemon", "openshelld not found; install it: uniget install openshell, or set openshell.daemon in", func(t *testing.T, h *host) *Setup {
			h.file(t, "usr/local/bin/openshell", "", 0o755)
			return &Setup{}
		}},
		{"no cli", "openshell not found; install it: uniget install openshell", func(t *testing.T, h *host) *Setup {
			return &Setup{}
		}},
		{"daemon not executable", "is not an executable file; fix openshell.daemon in " + File + ", or remove it to use openshelld from PATH", func(t *testing.T, h *host) *Setup {
			h.install(t, "usr/local")
			return &Setup{OpenShell: OpenShell{Daemon: h.file(t, "opt/od", "", 0o644)}}
		}},
		{"daemon in a directory others can write", "writable by others than root; install it owned by root", func(t *testing.T, h *host) *Setup {
			h.install(t, "usr/local")
			d := h.file(t, "home/u/bin/openshelld", "", 0o755)
			h.writable[h.path("home/u")] = true
			return &Setup{OpenShell: OpenShell{Daemon: d}}
		}},
		{"daemon owned by a user", "not owned by root; install it owned by root, or fix openshell.daemon in", func(t *testing.T, h *host) *Setup {
			h.install(t, "usr/local")
			d := h.file(t, "home/u/bin/openshelld", "", 0o755)
			h.notRoot[d] = true
			return &Setup{OpenShell: OpenShell{Daemon: d}}
		}},
		{"link into a place others can write", "writable by others than root", func(t *testing.T, h *host) *Setup {
			h.install(t, "usr/local")
			target := h.file(t, "home/u/openshelld", "", 0o755)
			h.writable[h.path("home/u")] = true
			link := h.path("opt/bin/openshelld")
			os.MkdirAll(filepath.Dir(link), 0o755)
			if err := os.Symlink(target, link); err != nil {
				t.Fatal(err)
			}
			return &Setup{OpenShell: OpenShell{Daemon: link}}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHost(t)
			s := c.prep(t, h)
			_, err := s.Resolve(noEnv, lookIn(h.path("usr/local/bin")))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want error containing %q", err, c.want)
			}
		})
	}
}

func TestCheckVersions(t *testing.T) {
	cases := []struct {
		cli, gw, warn, err string
	}{
		{MinVersion, MinVersion, "", ""},
		{"0.1.10", "0.1.10", "", "older than " + MinVersion},
		{"0.1.12", "0.1.10", "", "differ"},
		{"0.2.0", "0.2.0", "newer than " + TestedVersion, ""},
		{"dev", "dev", "", "not a version"},
		{"", MinVersion, "", "does not report its version"},
		{MinVersion, "0.1.14", "", "differ"},
	}
	for _, c := range cases {
		warn, err := CheckVersions(c.cli, c.gw)
		if c.err == "" && err != nil || c.err != "" && (err == nil || !strings.Contains(err.Error(), c.err)) {
			t.Errorf("%s/%s: err %v, want %q", c.cli, c.gw, err, c.err)
		}
		if !strings.Contains(warn, c.warn) || c.warn == "" && warn != "" {
			t.Errorf("%s/%s: warning %q, want %q", c.cli, c.gw, warn, c.warn)
		}
	}
}

func TestPathsRecord(t *testing.T) {
	f := filepath.Join(t.TempDir(), "paths")
	if p, err := ReadPaths(f); err != nil || p != (Paths{}) {
		t.Fatalf("missing record: %+v, %v", p, err)
	}
	want := Paths{CLI: "/usr/bin/openshell", CLIFrom: "PATH", Daemon: "/usr/bin/openshelld", DaemonFrom: File}
	if err := WritePaths(f, want); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadPaths(f); err != nil || got != want {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestLoadIdentity(t *testing.T) {
	h := newHost(t)
	f := h.file(t, "etc/zero/setup.yaml", "identity:\n  spire_server: /opt/spire/bin/spire-server\n  spire_agent: /opt/spire/bin/spire-agent\n  trust_domain: corp.example\n", 0o644)
	s, err := Load(f)
	if err != nil {
		t.Fatal(err)
	}
	want := Identity{SpireServer: "/opt/spire/bin/spire-server", SpireAgent: "/opt/spire/bin/spire-agent", TrustDomain: "corp.example"}
	if s.Identity != want {
		t.Fatalf("got %+v, want %+v", s.Identity, want)
	}
}

func TestLoadIdentityRefuses(t *testing.T) {
	for name, body := range map[string]string{
		"relative server": "identity:\n  spire_server: spire-server\n",
		"relative agent":  "identity:\n  spire_agent: bin/spire-agent\n",
		"bad domain":      "identity:\n  trust_domain: Corp.Example/x\n",
		"unknown key":     "identity:\n  spire_bin: /x\n",
	} {
		t.Run(name, func(t *testing.T) {
			h := newHost(t)
			if _, err := Load(h.file(t, "etc/zero/setup.yaml", body, 0o644)); err == nil {
				t.Fatal("want refusal")
			}
		})
	}
}

func TestResolveIdentityDefaults(t *testing.T) {
	h := newHost(t)
	srv := h.file(t, "usr/bin/spire-server", "", 0o755)
	agt := h.file(t, "usr/bin/spire-agent", "", 0o755)
	p, err := (&Setup{}).ResolveIdentity(noEnv, lookIn(h.path("usr/bin")))
	if err != nil {
		t.Fatal(err)
	}
	want := Paths{SpireServer: srv, SpireServerFrom: "PATH", SpireAgent: agt, SpireAgentFrom: "PATH", TrustDomain: "openshell.local"}
	if p != want {
		t.Fatalf("got %+v, want %+v", p, want)
	}
}

func TestResolveIdentityConfiguredAndOverride(t *testing.T) {
	h := newHost(t)
	cfgSrv := h.file(t, "opt/spire/spire-server", "", 0o755)
	agt := h.file(t, "opt/spire/spire-agent", "", 0o755)
	envSrv := h.file(t, "opt/other/spire-server", "", 0o755)
	s := &Setup{Identity: Identity{SpireServer: cfgSrv, SpireAgent: agt, TrustDomain: "corp.example"}}
	env := func(k string) string {
		if k == "ZERO_SPIRE_SERVER_BIN" {
			return envSrv
		}
		return ""
	}
	p, err := s.ResolveIdentity(env, lookIn(h.path("usr/bin")))
	if err != nil {
		t.Fatal(err)
	}
	if p.SpireServer != envSrv || p.SpireServerFrom != "ZERO_SPIRE_SERVER_BIN" ||
		p.SpireAgent != agt || p.SpireAgentFrom != File || p.TrustDomain != "corp.example" {
		t.Fatalf("got %+v", p)
	}
}

func TestResolveIdentityRefuses(t *testing.T) {
	h := newHost(t)
	h.file(t, "usr/bin/spire-agent", "", 0o755)
	if _, err := (&Setup{}).ResolveIdentity(noEnv, lookIn(h.path("usr/bin"))); err == nil || !strings.Contains(err.Error(), "spire-server not found") {
		t.Fatalf("want spire-server not found, got %v", err)
	}
	bad := h.file(t, "opt/spire-server", "", 0o755)
	h.notRoot[bad] = true
	s := &Setup{Identity: Identity{SpireServer: bad, SpireAgent: h.path("usr/bin/spire-agent")}}
	if _, err := s.ResolveIdentity(noEnv, nil); err == nil || !strings.Contains(err.Error(), "not owned by root") {
		t.Fatalf("want root-owner refusal, got %v", err)
	}
}

func TestPathsRecordIdentity(t *testing.T) {
	f := filepath.Join(t.TempDir(), "paths")
	want := Paths{SpireServer: "/usr/bin/spire-server", SpireServerFrom: "PATH", SpireAgent: "/usr/bin/spire-agent",
		SpireAgentFrom: File, TrustDomain: "corp.example"}
	if err := WritePaths(f, want); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadPaths(f); err != nil || got != want {
		t.Fatalf("got %+v, %v", got, err)
	}
}

const externalBody = "identity:\n  enabled: true\n  spire_agent: %s\n  external:\n    address: spire.corp.example:8081\n    trust_domain: corp.example\n    bundle: %s\n    agent_cert: %s\n    agent_key: %s\n"

func TestLoadIdentityEnabled(t *testing.T) {
	h := newHost(t)
	s, err := Load(h.file(t, "etc/zero/setup.yaml", "identity:\n  enabled: false\n", 0o644))
	if err != nil {
		t.Fatal(err)
	}
	if s.Identity.Enabled == nil || *s.Identity.Enabled {
		t.Fatalf("want enabled=false, got %v", s.Identity.Enabled)
	}
	s, err = Load(h.file(t, "etc/zero/other.yaml", "identity:\n  spire_agent: /x\n", 0o644))
	if err != nil {
		t.Fatal(err)
	}
	if s.Identity.Enabled != nil {
		t.Fatal("absent enabled must stay nil: keep what was recorded")
	}
}

func TestLoadExternal(t *testing.T) {
	h := newHost(t)
	agt := h.file(t, "usr/bin/spire-agent", "", 0o755)
	body := fmt.Sprintf(externalBody, agt, h.path("etc/zero/spire/bundle.crt"), h.path("etc/zero/spire/agent.crt"), h.path("etc/zero/spire/agent.key"))
	s, err := Load(h.file(t, "etc/zero/setup.yaml", body, 0o644))
	if err != nil {
		t.Fatal(err)
	}
	if e := s.Identity.External; e == nil || e.Address != "spire.corp.example:8081" || e.TrustDomain != "corp.example" {
		t.Fatalf("got %+v", s.Identity.External)
	}
}

func TestLoadExternalRefuses(t *testing.T) {
	for name, ext := range map[string]string{
		"no port":         "    address: spire.corp.example\n    trust_domain: corp.example\n    bundle: /b\n    agent_cert: /c\n    agent_key: /k\n",
		"relative bundle": "    address: spire.corp.example:8081\n    trust_domain: corp.example\n    bundle: b.crt\n    agent_cert: /c\n    agent_key: /k\n",
		"bad domain":      "    address: spire.corp.example:8081\n    trust_domain: Corp/x\n    bundle: /b\n    agent_cert: /c\n    agent_key: /k\n",
	} {
		t.Run(name, func(t *testing.T) {
			h := newHost(t)
			body := "identity:\n  external:\n" + ext
			if _, err := Load(h.file(t, "etc/zero/setup.yaml", body, 0o644)); err == nil {
				t.Fatal("want refusal")
			}
		})
	}
}

func TestResolveExternal(t *testing.T) {
	h := newHost(t)
	agt := h.file(t, "usr/bin/spire-agent", "", 0o755)
	bundle := h.file(t, "etc/zero/spire/bundle.crt", "", 0o644)
	cert := h.file(t, "etc/zero/spire/agent.crt", "", 0o644)
	key := h.file(t, "etc/zero/spire/agent.key", "", 0o600)
	s := &Setup{Identity: Identity{SpireAgent: agt, External: &External{Address: "spire.corp.example:8081", TrustDomain: "corp.example", Bundle: bundle, AgentCert: cert, AgentKey: key}}}
	p, err := s.ResolveIdentity(noEnv, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !p.External || p.SpireAgent != agt || p.SpireServer != "" || p.TrustDomain != "corp.example" {
		t.Fatalf("got %+v", p)
	}
}

func TestResolveExternalRefuses(t *testing.T) {
	h := newHost(t)
	agt := h.file(t, "usr/bin/spire-agent", "", 0o755)
	bundle := h.file(t, "etc/zero/spire/bundle.crt", "", 0o644)
	cert := h.file(t, "etc/zero/spire/agent.crt", "", 0o644)
	key := h.file(t, "etc/zero/spire/agent.key", "", 0o644)
	ext := &External{Address: "spire.corp.example:8081", TrustDomain: "corp.example", Bundle: bundle, AgentCert: cert, AgentKey: key}
	if _, err := (&Setup{Identity: Identity{SpireAgent: agt, External: ext}}).ResolveIdentity(noEnv, nil); err == nil || !strings.Contains(err.Error(), "must be 0600") {
		t.Fatalf("want 0600 refusal, got %v", err)
	}
	ext.AgentKey = bundle
	h.notRoot[cert] = true
	if _, err := (&Setup{Identity: Identity{SpireAgent: agt, External: ext}}).ResolveIdentity(noEnv, nil); err == nil || !strings.Contains(err.Error(), "not owned by root") {
		t.Fatalf("want root-owner refusal, got %v", err)
	}
}

// Prerelease ordering: MinVersion is 0.1.15-pre.5, so 0.1.14 is older, the
// prerelease is accepted, and the release sorts after its prereleases.
func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.1.14", "0.1.15-pre.5", -1},
		{"0.1.15-pre.5", "0.1.15-pre.5", 0},
		{"0.1.15-pre.4", "0.1.15-pre.5", -1},
		{"0.1.15-pre.10", "0.1.15-pre.5", 1},
		{"0.1.15", "0.1.15-pre.5", 1},
		{"0.1.15-pre.5", "0.1.15", -1},
		{"v0.1.15-pre.5", "0.1.15-pre.5", 0},
		{"0.1.15+build.7", "0.1.15", 0},
		{"0.2.0", "0.1.99", 1},
	}
	for _, c := range cases {
		got, err := compare(c.a, c.b)
		if err != nil || got != c.want {
			t.Errorf("compare(%s, %s) = %d, %v; want %d", c.a, c.b, got, err, c.want)
		}
	}
	if _, err := compare("dev", "0.1.15"); err == nil {
		t.Errorf("compare(dev) did not refuse")
	}
}
