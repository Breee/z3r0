package main

import (
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/zero"
)

func TestRuntimeFlag(t *testing.T) {
	rt, args := runtimeFlag("up", []string{"up", "--approve", "--docker-rootless", "--max-input", "200"})
	if rt != "docker-rootless" || strings.Join(args, " ") != "up --approve --max-input 200" {
		t.Errorf("runtimeFlag: %q %v", rt, args)
	}
	if rt, args := runtimeFlag("copilot", []string{"copilot", "-p", "fix it"}); rt != "" || strings.Join(args, " ") != "copilot -p fix it" {
		t.Errorf("no flag: %q %v", rt, args)
	}
	// The prompt of run is free text: a flag after its first word stays.
	if rt, args := runtimeFlag("run", []string{"--docker", "explain", "this"}); rt != "docker" || strings.Join(args, " ") != "explain this" {
		t.Errorf("run flag: %q %v", rt, args)
	}
	if rt, args := runtimeFlag("run", []string{"explain", "--docker"}); rt != "" || strings.Join(args, " ") != "explain --docker" {
		t.Errorf("run prompt with a flag: %q %v", rt, args)
	}
	if err := checkRuntimeFlags("run", []string{"explain", "--docker"}); err != nil {
		t.Errorf("run prompt with a flag: %v", err)
	}
	t.Setenv("Z3R0_DRIVER", "vm")
	if err := checkRuntimeFlags("up", []string{"--podman"}); err == nil || !strings.Contains(err.Error(), "cannot be combined") {
		t.Errorf("vm env with --podman: %v", err)
	}
}

func TestSandboxBackendFlag(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
		left string
	}{
		{[]string{"--sandbox-backend", "vm"}, "vm", ""},
		{[]string{"--sandbox-backend=vm", "--approve"}, "vm", "--approve"},
		{[]string{"--docker", "--approve"}, "docker", "--approve"},
		{[]string{"--sandbox-backend", "vm", "explain", "--docker"}, "vm", "explain --docker"},
	} {
		rt, args := runtimeFlag("up", c.args)
		if rt != c.want || strings.Join(args, " ") != c.left {
			t.Errorf("%v: got %q %v, want %q %q", c.args, rt, args, c.want, c.left)
		}
	}
	if rt, args := runtimeFlag("run", []string{"explain", "--sandbox-backend", "vm"}); rt != "" || strings.Join(args, " ") != "explain --sandbox-backend vm" {
		t.Errorf("run prompt with a backend flag: %q %v", rt, args)
	}
	if err := checkRuntimeFlags("up", []string{"--sandbox-backend", "vm"}); err != nil {
		t.Errorf("vm alone: %v", err)
	}
	if err := checkRuntimeFlags("up", []string{"--sandbox-backend", "vm", "--podman"}); err == nil {
		t.Error("two backends accepted")
	}
	if err := checkRuntimeFlags("up", []string{"--sandbox-backend", "gvisor"}); err == nil || !strings.Contains(err.Error(), "takes one of") {
		t.Errorf("unknown backend: %v", err)
	}
	if err := checkRuntimeFlags("up", []string{"--vm"}); err != nil {
		t.Errorf("--vm is no longer checked here: %v", err)
	}
}

func TestInstallRuntimes(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{nil, ""},
		{[]string{"--podman"}, "podman"},
		{[]string{"--docker"}, "docker"},
		{[]string{"--docker", "--podman"}, "podman docker"},
		{[]string{"--docker-rootless", "--podman", "--docker"}, "podman docker-rootless docker"},
		{[]string{"--podman", "--podman"}, "podman"},
		{[]string{"--podman", "--vm"}, "podman vm"},
	}
	for _, c := range cases {
		if got := strings.Join(installRuntimes(c.args), " "); got != c.want {
			t.Errorf("%v: got %q, want %q", c.args, got, c.want)
		}
	}
}

func TestInstallUser(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{nil, ""},
		{[]string{"--user", "zero"}, "zero"},
		{[]string{"--podman", "--user", "zb"}, "zb"},
		{[]string{"--user"}, ""},
	}
	for _, c := range cases {
		if got := installUser(c.args); got != c.want {
			t.Errorf("%v: got %q, want %q", c.args, got, c.want)
		}
	}
}

func TestStyledHelpSameText(t *testing.T) {
	styled := zero.StyleHelp(usageText)
	if styled == usageText {
		t.Fatal("help not styled")
	}
	if got := regexp.MustCompile(`\x1b\[[0-9;]*m`).ReplaceAllString(styled, ""); got != usageText {
		t.Errorf("styled help differs from the plain text:\n%s", got)
	}
	if !strings.Contains(styled, "\x1b[36mopencode\x1b[0m") || !strings.Contains(styled, "\x1b[1mWorkspaces\x1b[0m") || !strings.Contains(styled, "\x1b[1mUsage:\x1b[0m") || strings.Contains(styled, "\x1b[36mcd\x1b[0m") {
		t.Errorf("command or heading not coloured:\n%q", styled)
	}
}

// cli runs one command line through the same tree as zero and returns what
// it printed and the error it returned, without running any command.
func cli(t *testing.T, args ...string) (string, error) {
	t.Helper()
	root := newRoot()
	var out strings.Builder
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(args)
	err := root.Execute()
	return out.String(), err
}

func TestWrongCommandLineExits2(t *testing.T) {
	for _, args := range [][]string{
		{"up", "--nope"}, {"up", "extra"}, {"workspace", "bogus"},
		{"nonsense"}, {"stop"}, {"switch", "web"}, {"workspace", "use", "web"}, {"run"}, {"up", "--max-input", "0"}, {"up", "--podman", "--docker"},
		{"-w"}, {"opencode", "--tui", "--web"}, {"completion", "tcsh"}, {"ps", "-o", "xml"}, {"workspace", "ls", "-o", "xml"},
		{"web"}, {"status"}, {"ls"}, {"attach"}, {"code"}, {"pause"}, {"workspace", "list"}, {"workspace", "new", "x"},
	} {
		_, err := cli(t, args...)
		var u usageError
		if !errors.As(err, &u) {
			t.Errorf("%v: want a usage error, got %v", args, err)
		}
	}
}

func TestHelpPerCommand(t *testing.T) {
	for _, args := range [][]string{
		{"up", "--help"}, {"help", "up"}, {"workspace", "rename", "--help"}, {"help", "workspace", "rename"},
		{"down", "--help"}, {"copilot", "--help"}, {"workspace", "inspect", "--help"}, {"ps", "--help"},
	} {
		out, err := cli(t, args...)
		if err != nil || !strings.Contains(out, "Usage:") {
			t.Errorf("%v: %v\n%s", args, err, out)
		}
	}
}

// ADR 0097: the removed names are not aliases; they resolve to nothing.
func TestRemovedNamesAreNotAliases(t *testing.T) {
	root := newRoot()
	for _, gone := range []string{"attach", "code", "pause", "web", "status", "ls"} {
		if c, _, err := root.Find([]string{gone}); err == nil && c.Name() == gone {
			t.Errorf("%s is still a command", gone)
		} else if err == nil && c.Name() != "zero" {
			t.Errorf("%s is an alias of %s; ADR 0097 has none", gone, c.Name())
		}
	}
}

// zero rm NAME is refused and names the -w form (ADR 0083).
func TestRmWithNameNamesDashW(t *testing.T) {
	_, err := cli(t, "rm", "web")
	var u usageError
	if !errors.As(err, &u) {
		t.Fatalf("want a usage error, got %v", err)
	}
	if !strings.Contains(err.Error(), "use: zero -w web rm") {
		t.Errorf("message does not name the fix: %v", err)
	}
}

func TestWorkspaceVerbsRefuseDashW(t *testing.T) {
	for _, tc := range []struct {
		args []string
		hint string
	}{
		{[]string{"-w", "app", "workspace", "rename", "new"}, "zero workspace rename"},
		{[]string{"-w", "app", "workspace", "rm"}, "zero workspace rm"},
		{[]string{"-w", "app", "workspace", "inspect"}, "zero workspace inspect"},
		{[]string{"-w", "app", "workspace", "create", "app", "/tmp"}, "zero workspace create"},
		{[]string{"-w", "app", "workspace", "ls"}, "zero workspace ls"},
	} {
		_, err := cli(t, tc.args...)
		var u usageError
		if !errors.As(err, &u) || !strings.Contains(err.Error(), "the workspace is named, not -w") || !strings.Contains(err.Error(), tc.hint) {
			t.Errorf("%v: want the -w refusal naming %q, got %v", tc.args, tc.hint, err)
		}
	}
}

func TestWorkspaceVerbsNeedTheirArguments(t *testing.T) {
	for _, args := range [][]string{
		{"workspace", "rename", "old"}, {"workspace", "rename", "a", "b", "c"}, {"workspace", "rm"},
		{"workspace", "rm", "a", "b"}, {"workspace", "inspect"}, {"workspace", "create"},
		{"workspace", "add"}, {"workspace", "drop"}, {"workspace", "ls", "extra"},
	} {
		_, err := cli(t, args...)
		var u usageError
		if !errors.As(err, &u) {
			t.Errorf("%v: want a usage error, got %v", args, err)
		}
	}
}
