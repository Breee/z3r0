package zero

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Breee/z3r0/internal/ops"
	"github.com/Breee/z3r0/internal/policy"
	"github.com/Breee/z3r0/internal/workspace"
)

// startFirstRunServer starts the real API on a real socket for one workspace
// with a repo and no policy yet: the first run is due. The sandbox work is a
// fake (sandboxUp); the questions, the socket and the client are real.
func startFirstRunServer(t *testing.T) (name string, ups *int) {
	t.Helper()
	isolateHome(t)
	// The API socket lives under XDG_RUNTIME_DIR, and a unix socket path is
	// limited to about 108 bytes. t.TempDir embeds the test name, so a long
	// TMPDIR or test name overflows it: use a short runtime dir instead.
	rtDir, err := os.MkdirTemp("/tmp", "zr")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(rtDir) })
	t.Setenv("XDG_RUNTIME_DIR", rtDir)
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
	p := policy.Policy{Capabilities: c.Workspaces[name].Policy.Capabilities}
	p.Network.Allow = c.Workspaces[name].Policy.Network.Allow
	return p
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
	if p := policyOf(t, name); len(p.Capabilities) == 0 || len(p.Network.Allow) == 0 {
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

// TestTwoUpsStepLinesStayWithTheirOperation: two workspaces are brought up at
// the same time through the API. Each operation's step lines reach its own
// progress only (the writer is per operation, not process-wide); with one
// writer the two workspaces' lines crossed. Run under -race.
func TestTwoUpsStepLinesStayWithTheirOperation(t *testing.T) {
	isolateHome(t)
	rt := filepath.Join(t.TempDir(), "runtimes")
	if err := os.WriteFile(rt, []byte("podman\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	oldRT := runtimesFile
	runtimesFile = rt
	t.Cleanup(func() { runtimesFile = oldRT })
	c := &workspace.Config{Workspaces: map[string]*workspace.Workspace{}, IDs: map[string]string{}}
	for _, name := range []string{"alpha", "beta"} {
		repo := t.TempDir()
		if err := exec.Command("git", "-C", repo, "init", "-q").Run(); err != nil {
			t.Fatal(err)
		}
		if err := exec.Command("git", "-C", repo, "-c", "user.email=t@t", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "init").Run(); err != nil {
			t.Fatal(err)
		}
		c.Workspaces[name] = &workspace.Workspace{Directories: []string{repo}}
	}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"alpha", "beta"} {
		if err := ensureID(c, name, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	// both ups are in the sandbox work at once before either writes a step
	var inWork sync.WaitGroup
	inWork.Add(2)
	oldUp := sandboxUp
	sandboxUp = func(s *Sandbox, out io.Writer) (int, error) {
		inWork.Done()
		waitOrTimeout(&inWork, 10*time.Second)
		for i := 0; i < 20; i++ {
			end := s.step(s.Workspace + " step " + strconv.Itoa(i))
			io.WriteString(out, s.Workspace+" line\n")
			end(nil)
		}
		return 41000, nil
	}
	t.Cleanup(func() { sandboxUp = oldUp })

	var wg sync.WaitGroup
	results := map[string]*ops.Operation{}
	var mu sync.Mutex
	for _, name := range []string{"alpha", "beta"} {
		wg.Add(1)
		go func(name string) {
			defer wg.Done()
			s := sandboxOf(c, name)
			op := store.Start(c.IDs[name], "up", func(ask func(string, []string) bool, out io.Writer) error {
				s.prog = newProgressSink(out)
				err := s.upAsk(UpRequest{Approve: true}, ask, out)
				if err != nil {
					t.Logf("upAsk: %v", err)
				}
				return err
			})
			for deadline := time.Now().Add(10 * time.Second); ; {
				got, _ := store.Get(op.ID)
				if time.Now().After(deadline) {
					t.Errorf("%s did not finish: %s", name, got.State)
					return
				}
				if got.State != ops.Running {
					mu.Lock()
					results[name] = &got
					mu.Unlock()
					return
				}
				time.Sleep(time.Millisecond)
			}
		}(name)
	}
	wg.Wait()
	for name, op := range results {
		if op.State != ops.Succeeded {
			t.Fatalf("%s ended %s: %+v", name, op.State, op.Error)
		}
		progress := strings.Join(op.Progress, "\n")
		other := map[string]string{"alpha": "beta", "beta": "alpha"}[name]
		if strings.Contains(progress, other) {
			t.Errorf("%s progress has the other workspace's lines", name)
		}
		for i := 0; i < 20; i++ {
			if want := name + " step " + strconv.Itoa(i); !strings.Contains(progress, want) {
				t.Errorf("%s progress lost %q", name, want)
				break
			}
		}
	}
}

// waitOrTimeout waits for wg, or gives up after d: a test must fail, not hang.
func waitOrTimeout(wg *sync.WaitGroup, d time.Duration) {
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(d):
	}
}
