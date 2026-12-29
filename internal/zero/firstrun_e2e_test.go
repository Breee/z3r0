package zero

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Breee/z3r0/internal/policy"
	"github.com/Breee/z3r0/internal/workspace"
)

// startFirstRunServer starts the real API on a real socket for one workspace
// with a repo and no policy yet: the first run is due. The sandbox work is a
// fake (sandboxUp); the questions, the socket and the client are real.
func startFirstRunServer(t *testing.T) (name string, ups *int) {
	t.Helper()
	isolateHome(t)
	repo := t.TempDir()
	if err := exec.Command("git", "-C", repo, "init", "-q").Run(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("git", "-C", repo, "-c", "user.email=t@t", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "init").Run(); err != nil {
		t.Fatal(err)
	}
	// a runtime is installed here: the sandbox work is faked below
	rt := filepath.Join(t.TempDir(), "runtimes")
	if err := os.WriteFile(rt, []byte("podman\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	oldRT := runtimesFile
	runtimesFile = rt
	t.Cleanup(func() { runtimesFile = oldRT })
	name = "first"
	c := &workspace.Config{Workspaces: map[string]*workspace.Workspace{name: {Directories: []string{repo}}}, IDs: map[string]string{}}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	if err := ensureID(c, name, true); err != nil {
		t.Fatal(err)
	}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	n := 0
	oldUp := sandboxUp
	sandboxUp = func(s *Sandbox, out io.Writer) (int, error) {
		mu.Lock()
		n++
		mu.Unlock()
		io.WriteString(out, "check gateway ...\n")
		io.WriteString(out, "check gateway: done (0.1s)\n")
		return 41000, nil
	}
	t.Cleanup(func() { sandboxUp = oldUp })

	sock, err := SocketPath()
	if err != nil {
		t.Fatal(err)
	}
	l, err := listenSock(sock)
	if err != nil {
		t.Fatal(err)
	}
	go apiServer(l)
	t.Cleanup(func() { l.Close() })
	serving[sock] = l
	return name, &n
}

// serving is the listener of each test server, so a test can stop one.
var serving = map[string]interface{ Close() error }{}

// stopServer closes the test server on sock, so the socket answers nothing.
func stopServer(t *testing.T, sock string) {
	t.Helper()
	l, ok := serving[sock]
	if !ok {
		t.Fatalf("no server on %s", sock)
	}
	l.Close()
	delete(serving, sock)
}

// policyOf reads the workspace's saved policy block.
func policyOf(t *testing.T, name string) policy.Policy {
	t.Helper()
	c, err := workspace.Load()
	if err != nil {
		t.Fatal(err)
	}
	return policy.Policy{Capabilities: c.Workspaces[name].Policy.Capabilities}
}

// drive runs the real client against the server: it asks with answer and
// returns what the operation ended with.
func drive(t *testing.T, name string, yes bool) (string, error, []string) {
	t.Helper()
	var asked []string
	var lines []string
	out, err := doAction("up", name, UpRequest{}, func(op Operation) bool {
		if op.Result != nil {
			asked = append(asked, op.Result.Kind)
		}
		return yes
	}, func(l string) { lines = append(lines, l) })
	// the outcome the user sees: the last progress line, or the result when it is not one
	if out == "" && len(lines) > 0 {
		out = lines[len(lines)-1]
	}
	return out, err, asked
}

// TestFirstRunYesEndToEnd: the first run is a question of the operation; a
// yes writes the proposed policy and the sandbox comes up.
func TestFirstRunYesEndToEnd(t *testing.T) {
	name, ups := startFirstRunServer(t)
	out, err, asked := drive(t, name, true)
	if err != nil {
		t.Fatalf("yes: %v", err)
	}
	if !slices.Equal(asked, []string{"first_run"}) {
		t.Fatalf("questions asked: %v, want one first run", asked)
	}
	if *ups != 1 {
		t.Fatalf("sandbox up %d times, want once", *ups)
	}
	if out == "" {
		t.Error("no outcome line")
	}
	if p := policyOf(t, name); len(p.Capabilities) == 0 {
		t.Error("yes wrote no policy")
	}
}

// TestFirstRunNoEndToEnd: a no writes nothing and the sandbox does not come up.
func TestFirstRunNoEndToEnd(t *testing.T) {
	name, ups := startFirstRunServer(t)
	_, err, asked := drive(t, name, false)
	if err == nil {
		t.Fatal("no: the operation succeeded")
	}
	if !slices.Equal(asked, []string{"first_run"}) {
		t.Fatalf("questions asked: %v, want one first run", asked)
	}
	if *ups != 0 {
		t.Fatalf("sandbox up %d times after a no", *ups)
	}
	if p := policyOf(t, name); len(p.Capabilities) != 0 {
		t.Errorf("no wrote a policy: %v", p.Capabilities)
	}
	if !strings.Contains(err.Error(), "not confirmed") {
		t.Errorf("no did not say so: %v", err)
	}
}
