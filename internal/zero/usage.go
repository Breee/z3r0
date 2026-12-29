package zero

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Breee/z3r0/internal/core"
)

// The usage of a sandbox (#393, #394): which agent runs in it, and its CPU and
// memory. zero-cp samples these in the background and caches the answer; the
// overview only reads the cache, so it never waits for a sandbox. Sandbox and
// container-tool output is untrusted: it is capped, cleaned and matched against
// fixed forms; only fixed words or matched numbers leave this file. A sample
// only reads: no command writes and no process is signalled.

const (
	usageDeadline = 10 * time.Second // one overall deadline per sample
	usageOutCap   = 64 << 10         // bytes read from any command
	usageLineCap  = 2000             // lines kept from the /proc scan
	usageWorkers  = 4                // samples in flight at once
	usageMaxAge   = 30 * time.Second // a cached value older than this is sampled again
)

// Usage is the sampled usage of one workspace (schema Row: agent, cpu, mem, usage).
type Usage struct {
	Agent string // opencode, vscode, none, unknown, pending, or "-" when the workspace is not running
	CPU   string // e.g. 12.50%, "n/a" until known, or "-"
	Mem   string // e.g. 290.8MiB / 2GiB, "n/a" until known, or "-"
	Note  string // why a value is n/a or unknown, one short line; "" when all are known
}

// pending is the usage of a workspace whose sample has not come back yet.
var pending = Usage{Agent: "pending", CPU: "n/a", Mem: "n/a", Note: "not sampled yet"}

// agentScript prints the command line of every process, one per line. It only
// reads /proc; no ps is needed in the image.
const agentScript = `for f in /proc/[0-9]*/cmdline; do tr '\0' ' ' < "$f" 2>/dev/null; echo; done`

// agentOf names the agent from the sandbox's command lines. opencode wins when
// both run. The lines are matched, never shown.
func agentOf(cmdlines string) string {
	opencode, vscode := false, false
	for _, line := range strings.Split(core.Clean(cmdlines), "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		switch filepath.Base(f[0]) {
		case "opencode", "opencode.exe": // the packaged CLI runs as opencode.exe
			opencode = true
		case "node":
			// VS Code's server runs node from its own directory
			if strings.Contains(line, "/.vscode-server/") {
				vscode = true
			}
		}
	}
	switch {
	case opencode:
		return "opencode"
	case vscode:
		return "vscode"
	}
	return "none"
}

var (
	cpuRe = regexp.MustCompile(`^[0-9]{1,5}(\.[0-9]{1,2})?%$`)
	memRe = regexp.MustCompile(`^[0-9]{1,6}(\.[0-9]{1,3})?[A-Za-z]{1,3} / [0-9]{1,6}(\.[0-9]{1,3})?[A-Za-z]{1,3}$`)
)

// statsOf reads the line of `stats --no-stream --format {{.CPUPerc}}|{{.MemUsage}}`.
// Any other text is not shown: ok is false.
func statsOf(line string) (cpu, mem string, ok bool) {
	c, m, found := strings.Cut(strings.TrimSpace(core.Clean(line)), "|")
	if !found || !cpuRe.MatchString(c) || !memRe.MatchString(m) {
		return "", "", false
	}
	return c, m, true
}

// containerOf is the container of the sandbox name, "" when none holds it.
func containerOf(names, sandbox string) string {
	if sandbox == "" {
		return ""
	}
	for _, n := range strings.Split(core.Clean(names), "\n") {
		n = strings.TrimSpace(n)
		if strings.Contains(n, sandbox) {
			return n
		}
	}
	return ""
}

// toolEnv is the container tool of a runtime and its environment: a rootless
// docker answers on its socket in the user's runtime dir.
func toolEnv(runtime string) (bin string, env []string) {
	if runtime == "docker-rootless" {
		if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
			return "docker", []string{"DOCKER_HOST=unix://" + filepath.Join(dir, "docker.sock")}
		}
		return "docker", nil
	}
	return runtime, nil
}

// capBuf keeps at most max bytes and reports the rest as dropped; it never
// fails, so a command that writes more is not stopped by a write error.
type capBuf struct {
	buf bytes.Buffer
	max int
}

func (c *capBuf) Write(p []byte) (int, error) {
	if room := c.max - c.buf.Len(); room > 0 {
		if len(p) > room {
			c.buf.Write(p[:room])
		} else {
			c.buf.Write(p)
		}
	}
	return len(p), nil
}

// run runs a command under ctx with stdout capped at usageOutCap. A child that
// holds stdout cannot keep it waiting: WaitDelay closes the pipes, and the
// whole process group is killed at the deadline.
func run(ctx context.Context, env []string, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdin = nil
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 500 * time.Millisecond
	out := &capBuf{max: usageOutCap}
	cmd.Stdout = out
	cmd.Stderr = io.Discard
	err := cmd.Start()
	if err == nil {
		startedGroup(cmd.Process.Pid)
		err = cmd.Wait()
	}
	// The command exited, but a child it left behind held stdout: the pipes
	// were closed after WaitDelay. The output is complete when the command
	// itself exited 0.
	if errors.Is(err, exec.ErrWaitDelay) && cmd.ProcessState != nil && cmd.ProcessState.Success() {
		err = nil
		// The child left behind is still in the group and would survive the
		// sample (one every 30 seconds): end the group. ESRCH means it is gone.
		if kerr := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); kerr != nil && !errors.Is(kerr, syscall.ESRCH) {
			err = kerr
		}
	}
	return out.buf.String(), err
}

// startedGroup is called with the process group id of every command run starts.
// Tests use it to reap groups a stalled command left behind; it does nothing else.
var startedGroup = func(pid int) {}

// capLines keeps the first usageLineCap lines of s.
func capLines(s string) string {
	lines := strings.SplitN(s, "\n", usageLineCap+1)
	if len(lines) > usageLineCap {
		lines = lines[:usageLineCap]
	}
	return strings.Join(lines, "\n")
}

// sampleUsage samples one running workspace under one deadline: the agent over
// the sandbox's ssh config, and the CPU and memory of its container from the
// container tool. runtime is the container tool ("" for a VM); gw its gateway.
func sampleUsage(s *Sandbox, runtime, gw string) Usage {
	ctx, cancel := context.WithTimeout(context.Background(), usageDeadline)
	defer cancel()
	u := Usage{Agent: "unknown", CPU: "n/a", Mem: "n/a"}
	// -- ends the ssh options, so the host alias can never be read as an option.
	if out, err := run(ctx, nil, "ssh", "-F", s.path("ssh.conf"), "--", s.Host, agentScript); err == nil {
		u.Agent = agentOf(capLines(out))
	} else {
		u.Note = "the sandbox did not answer over ssh; check: zero doctor"
	}
	if isVM(gw) || runtime == "" {
		return withNote(u, "the vm driver reports no CPU or memory")
	}
	bin, env := toolEnv(runtime)
	names, err := run(ctx, env, bin, "ps", "--format", "{{.Names}}")
	name := containerOf(names, s.Name)
	if err != nil || name == "" {
		return withNote(u, "no container of the sandbox; check: zero doctor")
	}
	line, err := run(ctx, env, bin, "stats", "--no-stream", "--format", "{{.CPUPerc}}|{{.MemUsage}}", name)
	if err != nil {
		return withNote(u, bin+" did not answer; check: zero doctor")
	}
	c, m, ok := statsOf(line)
	if !ok {
		return withNote(u, "unreadable stats from "+bin)
	}
	u.CPU, u.Mem = c, m
	return u
}

func withNote(u Usage, note string) Usage {
	if u.Note == "" {
		u.Note = note
	} else {
		u.Note += "; " + note
	}
	return u
}

// sampler keeps the last usage of each sandbox. It samples only when a client
// asks (want), in the background, with usageWorkers in flight at once. The
// overview reads the cache and never waits.
type sampler struct {
	mu     sync.Mutex
	cache  map[string]cached // by sandbox ID
	queued map[string]bool   // IDs with a sample queued or running
	sem    chan struct{}
}

type cached struct {
	u    Usage
	when time.Time
}

// samples is the process-wide sampler of zero-cp.
var samples = &sampler{cache: map[string]cached{}, queued: map[string]bool{}, sem: make(chan struct{}, usageWorkers)}

// job is one sample to take: the sandbox, its container tool and gateway.
type job struct {
	id, name, runtime, gw string
	s                     *Sandbox
}

// usageOf returns the cached usage of each running workspace and asks for a
// fresh sample of the ones that are missing or old. It never waits for a sample.
func usageOf(o *overview) map[string]Usage {
	out := map[string]Usage{}
	var jobs []job
	for _, r := range o.rows {
		if r.Status != "running" {
			out[r.Name] = Usage{Agent: "-", CPU: "-", Mem: "-"}
			continue
		}
		k := usageKey(r.Name, r.ID)
		u, fresh := samples.get(k)
		if !fresh {
			jobs = append(jobs, job{id: k, name: r.Name, runtime: r.Runtime, gw: r.gateway, s: sandboxOf(o.c, r.Name)})
		}
		out[r.Name] = u
	}
	samples.want(jobs)
	return out
}

// usageKey keys the cache and the queue by name and ID: an ID can be empty
// (workspace.Lookup finds none for a workspace without state), and two such
// workspaces must not share a slot.
func usageKey(name, id string) string { return name + "\x00" + id }

// get is the cached usage of id, and whether it is fresh. Unknown is pending.
func (s *sampler) get(id string) (Usage, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.cache[id]
	if !ok {
		return pending, false
	}
	return c.u, time.Since(c.when) < usageMaxAge
}

// want starts a background sample for each job that is not already queued.
func (s *sampler) want(jobs []job) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, j := range jobs {
		if j.s == nil || s.queued[j.id] {
			continue
		}
		s.queued[j.id] = true
		go s.take(j)
	}
}

// take runs one sample when a worker slot is free, and stores the answer.
func (s *sampler) take(j job) {
	s.sem <- struct{}{}
	u := sampleUsage(j.s, j.runtime, j.gw)
	<-s.sem
	s.mu.Lock()
	s.cache[j.id] = cached{u: u, when: time.Now()}
	delete(s.queued, j.id)
	s.mu.Unlock()
}
