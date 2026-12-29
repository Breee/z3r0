package zero

import (
	"context"
	"errors"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The agent is read from the command lines of the sandbox (fixed output of
// the /proc scan); a line that only mentions a name is not the agent.
func TestAgentOf(t *testing.T) {
	cases := []struct {
		name, in, want string
	}{
		{"none", "bash \nsleep 300 \n", "none"},
		{"opencode", "/usr/bin/opencode serve --port 4096 \n", "opencode"},
		{"opencode bare", "opencode \n", "opencode"},
		{"vscode", "node /home/dev/.vscode-server/bin/abc/server.js \n", "vscode"},
		{"both: opencode wins", "node /home/dev/.vscode-server/bin/x/server.js \nopencode run \n", "opencode"},
		{"name in an argument is not the agent", "grep opencode file.txt \n", "none"},
		{"control characters are dropped", "\x1b[31mopencode\x1b[0m \n", "none"},
		{"packaged opencode.exe (seen in a live sandbox)", "/usr/local/libexec/opencode/node_modules/@opencode/cli/bin/opencode.exe serve --service \n", "opencode"},
		{"empty", "", "none"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := agentOf(c.in); got != c.want {
				t.Errorf("agentOf(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

// The probe output is parsed strictly: the process list, then the ticks of
// each process over the window, then VmRSS. Anything else is refused.
func TestParseProbe(t *testing.T) {
	const ok = "/usr/bin/opencode serve\n/bin/bash -l \n===\n" +
		"ticks 100\n" +
		"cpu 10 100 50 150 60\n" + // (150+60)-(100+50) = 60 ticks
		"cpu 11 0 0 5 5\n" + // 10 ticks: 70 ticks = 0.70s over 1s
		"rss 10 151576\nrss 11 11724\n"
	procs, cpu, mem, good := parseProbe(ok)
	if !good || cpu != "70.00%" || mem != "159.5MiB" || !strings.Contains(procs, "opencode serve") {
		t.Fatalf("parseProbe = %q %q %q %v", procs, cpu, mem, good)
	}
	bad := map[string]string{
		"no separator":        "opencode\n",
		"control sequence":    "x\n===\nticks 100\ncpu 1 1 1 1 1\nrss 1 1\n\x1b[2J",
		"ticks not numeric":   "===\nticks 1x\ncpu 1 1 1 1 1\nrss 1 1\n",
		"cpu too many fields": "===\nticks 100\ncpu 1 1 1 1 1 9\nrss 1 1\n",
		"rss not numeric":     "===\nticks 100\ncpu 1 1 1 1 1\nrss 1 9x\n",
		"no cpu sample":       "===\nticks 100\nrss 1 1\n",
		"no rss sample":       "===\nticks 100\ncpu 1 1 1 1 1\n",
		"zero clock":          "===\nticks 0\ncpu 1 1 1 1 1\nrss 1 1\n",
		"unknown line":        "===\nticks 100\nrun rm -rf\ncpu 1 1 1 1 1\nrss 1 1\n",
		"absurd number":       "===\nticks 100\ncpu 1 1 1 1 9999999999999999\nrss 1 1\n",
	}
	for name, in := range bad {
		if _, _, _, good := parseProbe(in); good {
			t.Errorf("%s: accepted %q", name, in)
		}
	}
	// an exited process that came back under the same pid is not negative CPU
	if _, cpu, _, good := parseProbe("===\nticks 100\ncpu 1 50 50 1 1\nrss 1 1\n"); !good || cpu != "0.00%" {
		t.Errorf("negative delta: %q %v", cpu, good)
	}
}

// A note says why a value is n/a and is appended, not replaced.
func TestWithNote(t *testing.T) {
	u := withNote(withNote(Usage{}, "a"), "b")
	if u.Note != "a; b" {
		t.Errorf("note = %q", u.Note)
	}
}

// The list shows the usage columns from 80 columns; narrower it keeps four.
func TestListUsageColumns(t *testing.T) {
	r := wsRow{Name: "dev", Status: "running", Runtime: "podman", usage: Usage{Agent: "opencode", CPU: "1.20%", Mem: "2MiB / 4GiB"}}
	wide := home{w: 120}.listColumns(r)
	if len(wide) != 7 || wide[3] != "opencode" || wide[4] != "1.20%" || wide[5] != "2MiB / 4GiB" {
		t.Errorf("wide list = %v", wide)
	}
	if n := len(home{w: 50}.listColumns(r)); n != 4 {
		t.Errorf("narrow list has %d cells, want 4", n)
	}
}

// A child that outlives a successful command and holds its stdout is killed
// with the command's process group: it must not survive the sample.
func TestRunKillsLeftOverChildHoldingStdout(t *testing.T) {
	var pgid int
	old := startedGroup
	startedGroup = func(pid int) { pgid = pid }
	t.Cleanup(func() { startedGroup = old })
	out, err := run(context.Background(), nil, "sh", "-c", "sleep 60 & echo ok")
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if strings.TrimSpace(out) != "ok" {
		t.Fatalf("out = %q", out)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		if err := syscall.Kill(-pgid, 0); errors.Is(err, syscall.ESRCH) {
			return
		}
		if time.Now().After(deadline) {
			_ = syscall.Kill(-pgid, syscall.SIGKILL)
			t.Fatalf("process group %d still alive after the sample", pgid)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// The probe reaches the sandbox on stdin: a script passed as an argument is
// mangled by the remote login shell's quoting.
func TestRunInFeedsStdin(t *testing.T) {
	t.Cleanup(func() { reapAll(t) })
	out, err := runIn(context.Background(), nil, "echo from-stdin\n", "sh", "-s")
	if err != nil || strings.TrimSpace(out) != "from-stdin" {
		t.Fatalf("runIn = %q, %v", out, err)
	}
}
