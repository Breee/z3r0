package zero

import (
	"bytes"
	"context"
	"errors"
	"fmt"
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
// overview only reads the cache, so it never waits for a sandbox. One bounded
// ssh exec runs in the sandbox and reads /proc: the agent from the command
// lines, CPU from two samples of each process's utime and stime, and MEM from
// VmRSS. The numbers are approximate: they cover the processes the sandbox
// user can see. The output is untrusted: it is capped and parsed strictly as
// numbers and fixed words; only those leave this file. A sample only reads: no
// command writes and no process is signalled.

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
	Mem   string // approximate, e.g. 159.5MiB (no limit), "n/a" until known, or "-"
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
	return runIn(ctx, env, "", name, args...)
}

// runIn is run with stdin: the input is fed to the command (a sandbox script
// is sent this way, so no quoting reaches the remote login shell).
func runIn(ctx context.Context, env []string, stdin, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), env...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	} else {
		cmd.Stdin = nil
	}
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

// probeScript runs in the sandbox as the sandbox user, once per sample. It
// prints the command lines (one per process), then the summed utime+stime of
// every visible process at two instants one second apart, then each process's
// VmRSS in kB. Only numbers and the ticks/clock leave it; the command lines are
// read by agentOf and never shown.
const probeScript = `snap() { for p in /proc/[0-9]*; do
  st=$(cat "$p/stat" 2>/dev/null) || continue
  case "$st" in *") "*) ;; *) continue ;; esac
  rest=${st##*) }
  set -- $rest
  echo "${p#/proc/} ${12:-x} ${13:-x}"
done; }
for f in /proc/[0-9]*/cmdline; do tr '\0' ' ' < "$f" 2>/dev/null; echo; done
echo ===
a=$(snap); sleep 1; b=$(snap)
echo "ticks $(getconf CLK_TCK)"
printf 'A\n%s\nB\n%s\n' "$a" "$b" | awk '/^A$/{m="a";next} /^B$/{m="b";next} m=="a"{u[$1]=$2; s[$1]=$3; next} m=="b" && ($1 in u){print "cpu", $1, u[$1], s[$1], $2, $3}'
for p in /proc/[0-9]*; do r=$(awk '/^VmRSS:/{print $2}' "$p/status" 2>/dev/null) && [ -n "$r" ] && echo "rss ${p#/proc/} $r"; done
echo done
`

// sampleUsage samples one running sandbox under one deadline, over its ssh
// config. A VM driver reports no usage (the probe is not run for it).
func sampleUsage(s *Sandbox, gw string) Usage {
	ctx, cancel := context.WithTimeout(context.Background(), usageDeadline)
	defer cancel()
	u := Usage{Agent: "unknown", CPU: "n/a", Mem: "n/a"}
	if isVM(gw) {
		u.Agent = "unknown"
		return withNote(u, "the vm driver reports no CPU or memory")
	}
	// -- ends the ssh options, so the host alias can never be read as an option.
	out, err := runIn(ctx, nil, probeScript, "ssh", "-F", s.path("ssh.conf"), "--", s.Host, "sh", "-s")
	if err != nil {
		return withNote(u, "the sandbox did not answer over ssh; check: zero doctor")
	}
	procs, cpu, mem, ok := parseProbe(capLines(out))
	if !ok {
		return withNote(u, "unreadable /proc output from the sandbox")
	}
	u.Agent = agentOf(procs)
	u.CPU, u.Mem = cpu, mem
	u.Note = "approximate: visible processes only"
	return u
}

var (
	numRe   = regexp.MustCompile(`^[0-9]{1,12}$`)
	cpuLine = regexp.MustCompile(`^cpu [0-9]{1,7} [0-9]{1,12} [0-9]{1,12} [0-9]{1,12} [0-9]{1,12}$`)
	rssLine = regexp.MustCompile(`^rss [0-9]{1,7} [0-9]{1,12}$`)
)

// parseProbe reads the probe's output: the command lines (before ===), then
// "ticks N", "cpu PID u1 s1 u2 s2" for each process seen twice, and "rss PID
// KB". Anything else is refused; ok is false when the probe is not complete.
// CPU is the summed ticks over the one-second window as a percent of one core
// (approximate: only the visible processes); MEM is the summed VmRSS as MiB.
// The process list is returned for agentOf. A limit is never shown: /proc has
// no sandbox limit.
func parseProbe(out string) (procs, cpu, mem string, ok bool) {
	// the separator is a line of its own: "===" at the start or after a newline
	var head, body string
	switch {
	case strings.HasPrefix(out, "===\n"):
		body = out[len("===\n"):]
	default:
		i := strings.Index(out, "\n===\n")
		if i < 0 {
			return "", "", "", false
		}
		head, body = out[:i], out[i+len("\n===\n"):]
	}
	// the probe ends with "done": without it the output was cut (a cap or a
	// dropped connection), and the sums would be low; that is refused
	body = strings.TrimSuffix(body, "\n")
	if !strings.HasSuffix(body, "\ndone") && body != "done" {
		return "", "", "", false
	}
	body = strings.TrimSuffix(strings.TrimSuffix(body, "done"), "\n")
	var sumTicks, sumKB int64
	var clk int64
	seenTicks, seenCPU, seenRSS := false, false, false
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "":
		case strings.HasPrefix(line, "ticks "):
			n := strings.TrimPrefix(line, "ticks ")
			if !numRe.MatchString(n) {
				return "", "", "", false
			}
			clk = atoi(n)
			seenTicks = true
		case strings.HasPrefix(line, "cpu "):
			if !cpuLine.MatchString(line) {
				return "", "", "", false
			}
			f := strings.Fields(line)
			d := (atoi(f[4]) + atoi(f[5])) - (atoi(f[2]) + atoi(f[3]))
			if d < 0 {
				d = 0 // a process that exited and came back under the same pid
			}
			sumTicks += d

			seenCPU = true
		case strings.HasPrefix(line, "rss "):
			if !rssLine.MatchString(line) {
				return "", "", "", false
			}
			sumKB += atoi(strings.Fields(line)[2])
			seenRSS = true
		default:
			return "", "", "", false
		}
	}
	if !seenTicks || clk <= 0 || !seenCPU || !seenRSS {
		return "", "", "", false
	}
	// one second window: percent of one core = ticks / clk * 100
	pct := float64(sumTicks) / float64(clk) * 100
	return core.Clean(head), fmt.Sprintf("%.2f%%", pct), fmt.Sprintf("%.1fMiB", float64(sumKB)/1024), true
}

func atoi(s string) int64 {
	var n int64
	for _, c := range s {
		n = n*10 + int64(c-'0')
	}
	return n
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

// job is one sample to take: the sandbox and its gateway.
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

// take runs one sample when a worker slot is free, and stores the answer. The
// queued mark is cleared even if the sample panics, so the sandbox is sampled
// again later instead of never.
func (s *sampler) take(j job) {
	s.sem <- struct{}{}
	defer func() { <-s.sem }()
	defer func() {
		s.mu.Lock()
		delete(s.queued, j.id)
		s.mu.Unlock()
	}()
	u := sampleUsage(j.s, j.gw)
	s.mu.Lock()
	s.cache[j.id] = cached{u: u, when: time.Now()}
	s.mu.Unlock()
}
