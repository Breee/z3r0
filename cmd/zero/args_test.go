package main

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/zero"
)

func TestCheckArgs(t *testing.T) {
	ok := [][]string{
		{"up"}, {"up", "--approve", "--vm", "--max-input", "200"},
		{"up", "--podman"}, {"up", "--docker-rootless", "--approve"}, {"up", "--docker"},
		{"opencode"}, {"opencode", "--tui"}, {"opencode", "--web"}, {"opencode", "--podman"},
		{"vscode"}, {"vscode", "--docker"}, {"web"}, {"status"}, {"stop"}, {"pause"},
		{"copilot", "--podman", "-p", "fix it"}, {"claude", "--docker-rootless", "--model", "a/b"},
		{"logs"}, {"logs", "-f"}, {"logs", "--follow"},
		{"rm"}, {"rm", "-y"}, {"ls"}, {"switch"}, {"switch", "api"},
		{"completion", "bash"}, {"install"}, {"install", "--podman"}, {"install", "--docker-rootless"}, {"install", "--docker"},
		{"install", "--podman", "--docker-rootless"}, {"install", "--podman", "--docker"}, {"install", "--docker-rootless", "--docker"},
		{"install", "--user", "zero"}, {"install", "--user", "sandbox_user-1", "--podman"},
		{"install", "--docker", "--podman", "--docker-rootless"}, {"doctor"}, {"version"}, {"help"},
		{"tutorial"}, {"tutorial", "--offer"}, {"tutorial", "--plain"},
		{"run", "fix", "--the", "bug"}, {"copilot"}, {"copilot", "-p", "fix it", "--allow-all-tools"},
		{"claude", "--model", "a/b", "-p", "fix it"},
		{"ctx"}, {"ctx", "list"}, {"ctx", "--prompt"}, {"ctx", "use", "api"},
		{"ctx", "new", "api"}, {"ctx", "new", "api", ".", "../b"},
		{"ctx", "add"}, {"ctx", "add", "."}, {"ctx", "remove", "../b"},
		{"ctx", "rm", "api"}, {"ctx", "rm", "-y", "api"}, {"ctx", "rm", "api", "-y"},
	}
	for _, c := range ok {
		if err := checkArgs(c[0], c[1:]); err != nil {
			t.Errorf("%v: %v", c, err)
		}
	}
	bad := []struct {
		args []string
		want string
	}{
		{[]string{"up", "--bogus"}, `zero up: unknown option "--bogus" (options: --approve, --vm, --podman, --docker-rootless, --docker, --max-input N)`},
		{[]string{"opencode", "--tui", "--web"}, "--tui or --web, not both"},
		{[]string{"up", "--podman", "--docker"}, "one runtime flag at a time"},
		{[]string{"opencode", "--podman", "--docker-rootless"}, "one runtime flag at a time"},
		{[]string{"copilot", "--docker", "--podman"}, "one runtime flag at a time"},
		{[]string{"up", "--podman", "--vm"}, "--vm and a runtime flag cannot be combined"},
		{[]string{"up", "--aprove"}, `unknown option "--aprove"`},
		{[]string{"up", "x"}, `zero up: takes no argument, got "x"`},
		{[]string{"up", "--max-input"}, "--max-input needs a value"},
		{[]string{"up", "--max-input", "big"}, "needs a number above 0"},
		{[]string{"up", "--max-input", "0"}, "needs a number above 0"},
		{[]string{"opencode", "-x"}, `zero opencode: unknown option "-x" (options: --tui, --web, --podman, --docker-rootless, --docker)`},
		{[]string{"vscode", "x"}, "takes no argument"},
		{[]string{"web", "--x"}, "unknown option"},
		{[]string{"status", "-v"}, "unknown option"},
		{[]string{"stop", "now"}, "takes no argument"},
		{[]string{"pause", "-y"}, "unknown option"},
		{[]string{"logs", "-F"}, `(options: -f, --follow)`},
		{[]string{"rm", "--yes"}, `zero rm: unknown option "--yes" (options: -y)`},
		{[]string{"rm", "api"}, "takes no argument"},
		{[]string{"ls", "x"}, "takes no argument"},
		{[]string{"ls", "-a"}, "unknown option"},
		{[]string{"switch", "a", "b"}, "usage: zero switch [NAME]"},
		{[]string{"switch", "-x"}, "unknown option"},
		{[]string{"completion"}, "usage: zero completion bash"},
		{[]string{"completion", "bash", "x"}, "usage: zero completion bash"},
		{[]string{"install", "-f"}, "unknown option"},
		{[]string{"install", "--user"}, "--user needs a value"},
		{[]string{"install", "--bogus"}, `zero install: unknown option "--bogus" (options: --podman, --docker-rootless, --docker, --plain, --identity, --no-identity, --user N)`},
		{[]string{"doctor", "x"}, "takes no argument"},
		{[]string{"tutorial", "--podman"}, "unknown option"},
		{[]string{"tutorial", "x"}, "takes no argument"},
		{[]string{"version", "-v"}, "unknown option"},
		{[]string{"help", "--bogus"}, "unknown option"},
		{[]string{"run"}, "needs a prompt"},
		{[]string{"ctx", "nope"}, `unknown subcommand "nope"`},
		{[]string{"ctx", "--prompt", "x"}, "takes no argument"},
		{[]string{"ctx", "list", "x"}, "takes no argument"},
		{[]string{"ctx", "use"}, "usage: zero ctx use NAME"},
		{[]string{"ctx", "use", "-x"}, "unknown option"},
		{[]string{"ctx", "new"}, "usage: zero ctx new NAME [PATH...]"},
		{[]string{"ctx", "new", "-f", "a"}, "unknown option"},
		{[]string{"ctx", "add", "-y"}, "unknown option"},
		{[]string{"ctx", "remove", "--all"}, "unknown option"},
		{[]string{"ctx", "rm"}, "usage: zero ctx rm [-y] NAME"},
		{[]string{"ctx", "rm", "-f", "api"}, `(options: -y)`},
	}
	for _, c := range bad {
		err := checkArgs(c.args[0], c.args[1:])
		var u usageError
		if !errors.As(err, &u) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: got %v, want %q", c.args, err, c.want)
		}
	}
	for cmd := range argSpecs {
		if strings.HasPrefix(cmd, "ctx ") {
			continue
		}
		if n := strings.Count(usageText, "\n"); n > 40 {
			t.Fatalf("usage text has %d lines, want at most 40", n)
		}
		if !strings.Contains(usageText, "\n  "+cmd) {
			t.Errorf("%s is not in the usage text", cmd)
		}
	}
}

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
	if err := checkArgs("run", []string{"explain", "--docker"}); err != nil {
		t.Errorf("run prompt with a flag: %v", err)
	}
	t.Setenv("Z3R0_DRIVER", "vm")
	if err := checkArgs("up", []string{"--podman"}); err == nil || !strings.Contains(err.Error(), "cannot be combined") {
		t.Errorf("vm env with --podman: %v", err)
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

func TestContextFlag(t *testing.T) {
	ctx, rest, err := contextFlag([]string{"-c", "api", "run", "-c", "x"})
	if err != nil || ctx != "api" || strings.Join(rest, " ") != "run -c x" {
		t.Errorf("got %q %v %v", ctx, rest, err)
	}
	ctx, rest, err = contextFlag([]string{"-c", "api", "copilot", "-c", "x"})
	if err != nil || ctx != "api" || strings.Join(rest, " ") != "copilot -c x" {
		t.Errorf("got %q %v %v", ctx, rest, err)
	}
	ctx, rest, err = contextFlag([]string{"-c", "api", "claude", "-c", "x"})
	if err != nil || ctx != "api" || strings.Join(rest, " ") != "claude -c x" {
		t.Errorf("got %q %v %v", ctx, rest, err)
	}
	ctx, rest, err = contextFlag([]string{"up", "--context=api", "--vm"})
	if err != nil || ctx != "api" || strings.Join(rest, " ") != "up --vm" {
		t.Errorf("got %q %v %v", ctx, rest, err)
	}
	for _, in := range [][]string{{"up", "-c"}, {"-c", "--vm", "up"}, {"--context=", "up"}, {"--context", "-y", "rm"}} {
		var u usageError
		if _, _, err := contextFlag(in); !errors.As(err, &u) {
			t.Errorf("%v: got %v, want a usage error", in, err)
		}
	}
}

func TestTutorialCompletion(t *testing.T) {
	if !strings.Contains(bashCompletion, "tutorial") || !strings.Contains(bashCompletion, "--offer --plain") {
		t.Error("bash completion does not know zero tutorial")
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

func TestCommandHelp(t *testing.T) {
	for cmd, s := range argSpecs {
		if s.help == "" {
			t.Errorf("%s has no help", cmd)
		}
		for _, f := range append(slices.Clone(s.flags), s.values...) {
			if !strings.Contains(s.help, f) && !strings.Contains(toolHelp, f) {
				t.Errorf("%s: help does not explain %s", cmd, f)
			}
		}
	}
	for _, c := range []struct {
		cmd  string
		args []string
		want string
	}{
		{"up", []string{"--help"}, "up"}, {"ctx", []string{"rename", "-h"}, "ctx rename"},
		{"copilot", []string{"--help"}, "copilot"}, {"copilot", []string{"-p", "--help"}, ""},
		{"run", []string{"fix", "--help"}, ""}, {"status", nil, ""},
	} {
		if got := helpWanted(c.cmd, c.args); got != c.want {
			t.Errorf("%s %v: %q, want %q", c.cmd, c.args, got, c.want)
		}
	}
}
