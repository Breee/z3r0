package main

import (
	"os"
	"slices"
	"strings"

	"github.com/Breee/z3r0/internal/core"
)

// usageError is a mistake in the command line; zero exits with 2.
type usageError string

func (e usageError) Error() string { return string(e) }

// createCommands act on a sandbox; they take a runtime flag.
var createCommands = []string{"up", "opencode", "vscode", "copilot", "claude", "run"}

// checkRuntimeFlags refuses two runtime flags, or a runtime flag with --vm.
func checkRuntimeFlags(cmd string, args []string) error {
	n := 0
	for _, a := range flagsBefore(cmd, args) {
		if isRuntimeFlag(a) {
			n++
		}
	}
	if n > 1 {
		return usageError("zero " + cmd + ": one runtime flag at a time (--podman, --docker-rootless, --docker)")
	}
	if n == 1 && (slices.Contains(flagsBefore(cmd, args), "--vm") || os.Getenv("Z3R0_DRIVER") == "vm") {
		return usageError("zero " + cmd + ": --vm and a runtime flag cannot be combined")
	}
	return nil
}

// flagsBefore is args up to the first word that is not a flag. The prompt of
// `run` is free text: a runtime flag after it belongs to the prompt.
func flagsBefore(cmd string, args []string) []string {
	if cmd != "run" {
		return args
	}
	for i, a := range args {
		if !strings.HasPrefix(a, "-") {
			return args[:i]
		}
	}
	return args
}

func isRuntimeFlag(a string) bool {
	return strings.HasPrefix(a, "--") && slices.Contains(core.Runtimes, strings.TrimPrefix(a, "--"))
}

// runtimeFlag takes the runtime flag out of args, if there is one. For run only
// a flag before the first word of the prompt counts: `zero run explain --docker`
// keeps --docker in the prompt.
func runtimeFlag(cmd string, args []string) (string, []string) {
	for i, a := range flagsBefore(cmd, args) {
		if isRuntimeFlag(a) {
			return strings.TrimPrefix(a, "--"), slices.Delete(slices.Clone(args), i, i+1)
		}
	}
	return "", args
}

// installRuntimes maps the install flags to runtime names, once each.
func installRuntimes(args []string) []string {
	var out []string
	for _, rt := range core.Services {
		if slices.Contains(args, "--"+rt) {
			out = append(out, rt)
		}
	}
	return out
}

// installUser is the name install should give the system user, or empty.
func installUser(args []string) string {
	if i := slices.Index(args, "--user"); i >= 0 && i+1 < len(args) {
		return args[i+1]
	}
	return ""
}

// installIdentity says whether install switches the identity part on or off;
// empty keeps what the last install chose.
func installIdentity(args []string) string {
	switch {
	case slices.Contains(args, "--no-identity"):
		return "off"
	case slices.Contains(args, "--identity"):
		return "on"
	}
	return ""
}
