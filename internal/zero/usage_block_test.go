package zero

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/Breee/z3r0/internal/workspace"
)

// reapGroups kills every process group the test's commands started, so no
// sleep outlives the test. Each run is its own group (Setpgid), so the group
// id is the pid of the command.
var groups sync.Map // pid -> struct{}

func init() { startedGroup = func(pid int) { groups.Store(pid, struct{}{}) } }

func reapAll(t *testing.T) {
	groups.Range(func(k, _ any) bool {
		pgid := k.(int)
		if err := syscall.Kill(-pgid, syscall.SIGKILL); err != nil && err != syscall.ESRCH && t != nil {
			t.Errorf("reap group %d: %v", pgid, err)
		}
		groups.Delete(k)
		return true
	})
}

// usageFake writes an executable script named name into a temp dir and returns
// the dir; the test puts it first on PATH. No real tool is run.
func usageFake(t *testing.T, name, body string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// isolate points HOME and XDG_RUNTIME_DIR at temp dirs and PATH at the fakes.
func isolate(t *testing.T, path string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	t.Setenv("PATH", path+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// A command that exits 0 but leaves a child holding its stdout is a success:
// the output is complete and the child is killed when its pipes close.
func TestExitZeroWithChildHoldingStdout(t *testing.T) {
	t.Cleanup(func() { reapAll(t) })
	isolate(t, usageFake(t, "leaver", `(sleep 30) &
echo ready
exit 0`))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	start := time.Now()
	out, err := run(ctx, nil, "leaver")
	if err != nil {
		t.Errorf("exit 0 with a child holding stdout must be success, got %v", err)
	}
	if strings.TrimSpace(out) != "ready" {
		t.Errorf("output = %q, want ready", out)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("run waited %v, want about WaitDelay", d)
	}
}

// Oversized sandbox output is capped: a flood of lines is read up to the cap
// and no more, and the scan keeps at most usageLineCap lines.
func TestOversizedOutputCapped(t *testing.T) {
	isolate(t, usageFake(t, "flood", `head -c 10000000 /dev/zero | tr '\0' 'a'`))
	out, err := run(context.Background(), nil, "flood")
	if err != nil {
		t.Fatal(err)
	}
	if len(out) > usageOutCap {
		t.Errorf("output %d bytes, cap %d", len(out), usageOutCap)
	}
	lines := strings.Repeat("opencode\n", usageLineCap+500)
	if n := strings.Count(capLines(lines), "\n"); n > usageLineCap {
		t.Errorf("capLines kept %d lines, cap %d", n, usageLineCap)
	}
	// a huge line in the scan is still just text: not an agent
	if got := agentOf(capLines(strings.Repeat("x", 1<<20))); got != "none" {
		t.Errorf("agent = %q", got)
	}
}

// A child that holds stdout after the shell exits cannot keep run waiting past
// the deadline: the group is killed and the pipes closed.
func TestStalledChildHoldingStdout(t *testing.T) {
	t.Cleanup(func() { reapAll(t) })
	isolate(t, usageFake(t, "holder", `(sleep 60) &
echo started
sleep 60`))
	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
	defer cancel()
	start := time.Now()
	_, err := run(ctx, nil, "holder")
	if err == nil {
		t.Error("a stalled command must fail at the deadline")
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("run took %v past a 1s deadline", d)
	}
}

// Sampling never blocks the overview: usageOf returns at once with pending
// values for a sandbox not sampled yet, and the sample runs in the background.
func TestOverviewDoesNotBlock(t *testing.T) {
	t.Cleanup(func() { reapAll(t) })
	isolate(t, usageFake(t, "ssh", "sleep 30"))
	samples = &sampler{cache: map[string]cached{}, queued: map[string]bool{}, sem: make(chan struct{}, usageWorkers)}
	t.Cleanup(func() { samples.wait() })
	o := &overview{rows: []wsRow{{ID: "wsid", Name: "dev", Status: "running", Runtime: "podman"}}}
	o.c = emptyConfigFor("dev")
	done := make(chan map[string]Usage, 1)
	go func() { done <- usageOf(o) }()
	select {
	case u := <-done:
		if u["dev"].Agent != "pending" || u["dev"].CPU != "n/a" {
			t.Errorf("pending usage = %+v", u["dev"])
		}
	case <-time.After(2 * time.Second):
		t.Fatal("usageOf blocked on a sample")
	}
}

// A sampler answers from its cache and asks for a sample only once per ID.
func TestSamplerQueuesOncePerID(t *testing.T) {
	s := &sampler{cache: map[string]cached{}, queued: map[string]bool{}, sem: make(chan struct{}, usageWorkers)}
	sb := &Sandbox{Name: "a"}
	isolate(t, usageFake(t, "ssh", "sleep 30"))
	s.want([]job{{id: "a", s: sb}, {id: "a", s: sb}})
	s.mu.Lock()
	n := len(s.queued)
	s.mu.Unlock()
	if n != 1 {
		t.Errorf("queued %d samples for one id", n)
	}
}

// emptyConfigFor is a config with one workspace, enough for sandboxOf.
func emptyConfigFor(name string) *workspace.Config {
	return &workspace.Config{Workspaces: map[string]*workspace.Workspace{name: {Directories: []string{"/tmp/x"}}}, IDs: map[string]string{name: "wsid"}}
}

// wait returns when no sample is queued or running: a test ends with its
// background samples finished and their processes reaped. A sample still
// running is cut short by reaping its groups, so the test does not wait for
// the sample deadline.
func (s *sampler) wait() {
	for {
		reapAll(nil) // kill each group as soon as its command starts
		s.mu.Lock()
		n := len(s.queued)
		s.mu.Unlock()
		if n == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}
