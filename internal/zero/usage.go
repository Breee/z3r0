package zero

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Breee/z3r0/internal/core"
)

// The usage of a sandbox (#393, #394): which agent runs in it, and its CPU and
// memory. zero-cp samples these for the overview; the screens and zero ps read
// the answer. Everything the sandbox or the container tool prints is untrusted:
// it is cleaned and matched against fixed forms, and only fixed words or
// matched numbers leave this file. A sample only reads: no command writes and
// no process is signalled.

// usageTimeout bounds one command of a sample, so a slow sandbox shows n/a and
// does not hold the overview.
const usageTimeout = 4 * time.Second

// Usage is the sampled usage of one workspace (schema Row: agent, cpu, mem, usage).
type Usage struct {
	Agent string // opencode, vscode, none, unknown, or "-" when the sandbox is not running
	CPU   string // e.g. 12.50%, "n/a" or "-"
	Mem   string // e.g. 290.8MiB / 2GiB, "n/a" or "-"
	Note  string // why a value is n/a or unknown, one short line; "" when all are known
}

// agentScript prints the command line of every process, NUL-separated words
// turned to spaces. It only reads /proc; no ps is needed in the image.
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
		case "opencode":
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
	for _, n := range strings.Fields(core.Clean(names)) {
		if sandbox != "" && strings.Contains(n, sandbox) {
			return n
		}
	}
	return ""
}

// toolEnv is the environment of the container tool of a runtime: a rootless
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

// run runs a command within usageTimeout and returns its output. The caller
// cleans the output it shows.
func run(env []string, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), usageTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.Output()
	return string(out), err
}

// sampleUsage samples one running workspace: the agent over the sandbox's ssh
// config, and the CPU and memory of its container from the container tool.
// runtime is the container tool ("" for a VM); gw its gateway.
func sampleUsage(s *Sandbox, runtime, gw string) Usage {
	u := Usage{Agent: "unknown", CPU: "n/a", Mem: "n/a"}
	if out, err := run(nil, "ssh", "-F", s.path("ssh.conf"), s.Host, agentScript); err == nil {
		u.Agent = agentOf(out)
	} else {
		u.Note = "the sandbox did not answer over ssh; check: zero doctor"
	}
	if isVM(gw) || runtime == "" {
		return withNote(u, "the vm driver reports no CPU or memory")
	}
	bin, env := toolEnv(runtime)
	names, err := run(env, bin, "ps", "--format", "{{.Names}}")
	name := containerOf(names, s.Name)
	if err != nil || name == "" {
		return withNote(u, "no container of the sandbox; check: zero doctor")
	}
	line, err := run(env, bin, "stats", "--no-stream", "--format", "{{.CPUPerc}}|{{.MemUsage}}", name)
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

// usageOf samples the running workspaces of the overview in parallel, keyed by
// name. A workspace that is not running shows "-".
func usageOf(o *overview) map[string]Usage {
	out := map[string]Usage{}
	type res struct {
		name string
		u    Usage
	}
	ch := make(chan res)
	n := 0
	for _, r := range o.rows {
		if r.Status != "running" {
			out[r.Name] = Usage{Agent: "-", CPU: "-", Mem: "-"}
			continue
		}
		n++
		s := sandboxOf(o.c, r.Name)
		rt := r.Runtime
		gw := r.gateway
		go func(name string) { ch <- res{name, sampleUsage(s, rt, gw)} }(r.Name)
	}
	for range n {
		x := <-ch
		out[x.name] = x.u
	}
	return out
}
