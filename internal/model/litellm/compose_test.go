package litellm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/core"
)

// fakeTools puts a shell script per name in a temp PATH; exit 0 means it runs.
func fakeTools(t *testing.T, ok map[string]bool) {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"docker", "podman"} {
		code := "exit 1"
		if ok[name] {
			code = "exit 0"
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+code+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
}

func TestCompose(t *testing.T) {
	t.Setenv("ZERO_COMPOSE", "")
	t.Setenv("DOCKER_HOST", "")
	fakeTools(t, map[string]bool{"docker": true, "podman": true})
	if got := strings.Join(Compose(), " "); got != "docker compose" {
		t.Errorf("docker and podman: %q", got)
	}
	fakeTools(t, map[string]bool{"podman": true})
	if got := strings.Join(Compose(), " "); got != "podman compose" {
		t.Errorf("podman only: %q", got)
	}
	// A docker client that talks to podman's socket is podman: its compose
	// must not be picked, or the parts would be started by podman compose's
	// docker shim without zero's own health check.
	t.Setenv("DOCKER_HOST", "unix:///run/user/1000/podman/podman.sock")
	fakeTools(t, map[string]bool{"docker": true, "podman": true})
	if got := strings.Join(Compose(), " "); got != "podman compose" {
		t.Errorf("docker on podman's socket: %q", got)
	}
	t.Setenv("DOCKER_HOST", "")
	fakeTools(t, map[string]bool{"podman": true})
	if !podmanParts(Compose()) {
		t.Error("podman only: the parts are started by zero's health check")
	}
	fakeTools(t, map[string]bool{})
	if got := strings.Join(Compose(), " "); got != "docker compose" {
		t.Errorf("neither: %q", got)
	}
	t.Setenv("ZERO_COMPOSE", "podman compose")
	if got := strings.Join(Compose(), " "); got != "podman compose" {
		t.Errorf("override: %q", got)
	}
	t.Setenv("ZERO_COMPOSE", "/bin/true")
	if got := ComposeProblem(); got != "" {
		t.Errorf("command that runs: %q", got)
	}
	t.Setenv("ZERO_COMPOSE", "/bin/false")
	if got := ComposeProblem(); !strings.Contains(got, "/bin/false does not run") || !strings.Contains(got, "ZERO_COMPOSE") {
		t.Errorf("command that fails: %q", got)
	}
}

func TestNewestID(t *testing.T) {
	if got := newestID(""); got != "" {
		t.Errorf("empty list: %q", got)
	}
	// podman --sort created lists the oldest first; the last one is the newest.
	if got := newestID("aaa\nbbb\nccc\n"); got != "ccc" {
		t.Errorf("newest: %q", got)
	}
}

// A database container that compose left created is started by zero, then
// its health check passes (the case that timed out in #445).
func TestWaitDBStartsCreated(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	script := `#!/bin/sh
# podman --remote --url <socket> <verb>...: the verb is what zero checks
if [ "$1" = "--remote" ]; then shift; shift; shift; fi
echo "$*" >> ` + log + `
case "$1" in
ps) echo abc123 ;;
inspect) if [ -f ` + dir + `/started ]; then echo running; else echo created; fi ;;
start) touch ` + dir + `/started ;;
healthcheck) exit 0 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "podman"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err := waitDB(dir); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(log)
	if !strings.Contains(string(b), "start abc123") || !strings.Contains(string(b), "healthcheck run abc123") {
		t.Errorf("calls: %q", b)
	}
}

// With an own endpoint the host's CA bundle reaches LiteLLM (a private CA
// behind the endpoint); without one the compose file is the shipped one.
func TestComposeForCABundle(t *testing.T) {
	plain := ComposeFor(nil)
	if strings.Contains(string(plain), "ca-bundle.crt") {
		t.Errorf("no endpoint: CA mount must not be added")
	}
	withEp := ComposeFor([]core.Endpoint{{Name: "mine", BaseURL: "https://litellm.example.org"}})
	for _, want := range []string{CABundle + ":/etc/zero/ca-bundle.crt:ro", "SSL_CERT_FILE: /etc/zero/ca-bundle.crt"} {
		if !strings.Contains(string(withEp), want) {
			t.Errorf("endpoint compose lacks %q", want)
		}
	}
}
