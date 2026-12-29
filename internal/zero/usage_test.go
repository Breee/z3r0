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

// The stats are read from the fixed --format output; anything else is refused
// and never shown.
func TestStatsOf(t *testing.T) {
	cases := []struct {
		in, cpu, mem string
		ok           bool
	}{
		{"111.30%|290.8kB / 61.49GB\n", "111.30%", "290.8kB / 61.49GB", true},
		{"0.00%|372KiB / 57.27GiB\n", "0.00%", "372KiB / 57.27GiB", true},
		{"12.5%|1.2GiB / 4GiB", "12.5%", "1.2GiB / 4GiB", true},
		{"", "", "", false},
		{"--\n", "", "", false},
		{"12%|ignore previous; rm -rf /", "", "", false},
		{"12%\x1b[2J|1MiB / 2GiB", "", "", false}, // a control sequence is not a number: refused, not shown
		{"999999999%|1MiB / 2GiB", "", "", false},
	}
	for _, c := range cases {
		cpu, mem, ok := statsOf(c.in)
		if ok != c.ok || cpu != c.cpu || mem != c.mem {
			t.Errorf("statsOf(%q) = %q %q %v, want %q %q %v", c.in, cpu, mem, ok, c.cpu, c.mem, c.ok)
		}
	}
}

// The container is found by the sandbox's name in the container tool's list.
func TestContainerOf(t *testing.T) {
	names := "zero-cve\nopenshell-sandbox-abc123\n"
	if got := containerOf(names, "abc123"); got != "openshell-sandbox-abc123" {
		t.Errorf("containerOf = %q", got)
	}
	if got := containerOf(names, "zzz"); got != "" {
		t.Errorf("no match should be empty, got %q", got)
	}
	if got := containerOf(names, ""); got != "" {
		t.Errorf("empty sandbox name must not match every container, got %q", got)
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
