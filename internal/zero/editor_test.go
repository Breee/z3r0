package zero

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/sandbox/openshell"
	"github.com/Breee/z3r0/internal/workspace"
)

// The editor and agent paths of zero open (VS Code) and zero opencode (the
// attach) run the real code with stub binaries on PATH: ssh and code write
// their argv to a log. The sandbox work is faked (sandboxUp), as in the
// first-run tests; the host config and the argv are real (ADR 0096, item 3).

// stubBin puts a logging stub named name on PATH; it writes its argv, one line
// per call, to log.
func stubBin(t *testing.T, name, log string) {
	t.Helper()
	dir := t.TempDir()
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> " + log + "\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// editorSandbox is a workspace with the given directories whose sandbox is
// up in the fake: its ssh.conf exists and the runtime is installed.
func editorSandbox(t *testing.T, dirs []string) *Sandbox {
	t.Helper()
	isolateHome(t)
	rt := filepath.Join(t.TempDir(), "runtimes")
	if err := os.WriteFile(rt, []byte("podman\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := runtimesFile
	runtimesFile = rt
	t.Cleanup(func() { runtimesFile = old })
	name := "editor"
	c := &workspace.Config{Workspaces: map[string]*workspace.Workspace{name: {Directories: dirs}}, IDs: map[string]string{}}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	if err := ensureID(c, name, true); err != nil {
		t.Fatal(err)
	}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	oldUp := sandboxUp
	sandboxUp = func(s *Sandbox, out io.Writer) (int, error) { return 41000, nil }
	t.Cleanup(func() { sandboxUp = oldUp })
	s := sandboxOf(c, name)
	if err := os.MkdirAll(s.State, 0o700); err != nil {
		t.Fatal(err)
	}
	// the sandbox's Copilot rules are in place (they need the gateway, and the
	// rules are the sandbox's own work, not the editor path's)
	if err := s.write("copilot.done", "1", 0o600); err != nil {
		t.Fatal(err)
	}
	s.Host = "z-editor.openshell"
	if err := os.WriteFile(s.path("ssh.conf"), []byte("Host "+s.Host+"\n  HostName 127.0.0.1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fakeForward(t, s)
	return s
}

// fakeForward makes the sandbox's forward live for currentForward: a process
// whose command line is the forward spec, recorded as fwd.pid. The guard in
// agentUp reads exactly this; nothing bypasses it.
func fakeForward(t *testing.T, s *Sandbox) {
	t.Helper()
	s.runtime = upRuntime{Runtime: openshell.For(""), name: s.Name}
	spec := fmt.Sprintf("127.0.0.1:41000:127.0.0.1:%d", servePort)
	// sh keeps running; the spec is its $0, so it is in the cmdline like a tunnel's
	cmd := exec.Command("sh", "-c", "sleep 60", spec)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // the sleep is a child: kill the group, not only sh
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); cmd.Wait() })
	if err := s.write("fwd.pid", strconv.Itoa(cmd.Process.Pid), 0o600); err != nil {
		t.Fatal(err)
	}
	// the process must show the spec in its cmdline before the test relies on it
	// (sh execs its argv only after start): wait for it, not sleep
	for i := 0; ; i++ {
		b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", cmd.Process.Pid))
		if strings.Contains(string(b), spec) {
			return
		}
		if i > 500 {
			t.Fatal("the stand-in forward never showed its spec")
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func logLines(t *testing.T, log string) []string {
	t.Helper()
	b, _ := os.ReadFile(log)
	return strings.Split(strings.TrimRight(string(b), "\n"), "\n")
}

// zero vscode with one directory opens the folder over the sandbox's Host.
func TestCodeOneFolderArgv(t *testing.T) {
	dir, err := filepathReal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := editorSandbox(t, []string{dir})
	log := filepath.Join(t.TempDir(), "code.log")
	stubBin(t, "code", log)
	if err := s.Code(io.Discard); err != nil {
		t.Fatalf("code: %v", err)
	}
	got := logLines(t, log)
	want := "--folder-uri vscode-remote://ssh-remote+" + s.Host + sandboxDir(dir)
	if len(got) != 1 || got[0] != want {
		t.Fatalf("code argv %q, want %q", got, want)
	}
}

// zero vscode with several directories opens a multi-root workspace file.
func TestCodeManyFoldersArgv(t *testing.T) {
	a, _ := filepathReal(t.TempDir())
	b, _ := filepathReal(t.TempDir())
	s := editorSandbox(t, []string{a, b})
	log := filepath.Join(t.TempDir(), "code.log")
	stubBin(t, "code", log)
	stubBin(t, "ssh", filepath.Join(t.TempDir(), "ssh.log"))
	if err := s.Code(io.Discard); err != nil {
		t.Fatalf("code: %v", err)
	}
	got := logLines(t, log)
	if len(got) != 1 || !strings.HasPrefix(got[0], "--file-uri vscode-remote://ssh-remote+"+s.Host+"/tmp/zero/zero.code-workspace") {
		t.Fatalf("code argv %q, want a multi-root workspace file", got)
	}
}

// the host ssh config gets one entry for the sandbox, and a second run keeps
// one (the entry is replaced, not added).
func TestEditorHostSSHConfigEntry(t *testing.T) {
	dir, _ := filepathReal(t.TempDir())
	s := editorSandbox(t, []string{dir})
	stubBin(t, "code", filepath.Join(t.TempDir(), "code.log"))
	for i := 0; i < 2; i++ {
		if err := s.ensureHostSSHConfig(); err != nil {
			t.Fatal(err)
		}
	}
	cfg := filepath.Join(os.Getenv("HOME"), ".config", "openshell", "ssh_config")
	b, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(b), "Host "+s.Host+"\n"); n != 1 {
		t.Fatalf("%d entries for %s after two runs, want one:\n%s", n, s.Host, b)
	}
}

// zero opencode attaches over ssh with a terminal: ssh -t with the sandbox's
// config, its Host, the checkout, and the opencode command. Without a terminal
// it refuses before it runs anything (the test host has none).
func TestAttachArgv(t *testing.T) {
	dir, _ := filepathReal(t.TempDir())
	s := editorSandbox(t, []string{dir})
	got := attachArgv(s)
	want := []string{"ssh", "-t", "-F", s.path("ssh.conf"), s.Host, "cd " + core.ShellQuote(s.Dir) + " && OPENCODE_DISABLE_PROJECT_CONFIG=1 exec opencode"}
	if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("attach argv:\n%q\nwant\n%q", got, want)
	}
	stubBin(t, "ssh", filepath.Join(t.TempDir(), "ssh.log"))
	if err := s.Attach(io.Discard); err == nil || !strings.Contains(err.Error(), "needs a terminal") {
		t.Fatalf("attach without a terminal: %v", err)
	}
}

func filepathReal(p string) (string, error) { return filepath.EvalSymlinks(p) }

// upRuntime is a runtime where the sandbox exists and runs (the API's up made
// it). The other methods are the real provider's, not called by these tests.
type upRuntime struct {
	core.Runtime
	name string
}

func (r upRuntime) Exists(n string) bool { return n == r.name }
func (r upRuntime) Stopped(string) bool  { return false }
