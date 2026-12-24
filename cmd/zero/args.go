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

// backendFlag is the workspace's sandbox backend for a new sandbox: a value
// from core.Runtimes, as "--sandbox-backend vm" or "--sandbox-backend=vm".
const backendFlag = "--sandbox-backend"

// checkRuntimeFlags refuses two backend flags, an unknown backend, or a backend
// flag with Z3R0_DRIVER=vm.
func checkRuntimeFlags(cmd string, args []string) error {
	pre := flagsBefore(cmd, args)
	n := 0
	for i := 0; i < len(pre); i++ {
		if isRuntimeFlag(pre[i]) {
			n++
		} else if v, k, ok := backendAt(pre, i); ok {
			if !slices.Contains(core.Runtimes, v) {
				return usageError("zero " + cmd + ": " + backendFlag + " takes one of " + strings.Join(core.Runtimes, ", "))
			}
			n++
			i += k - 1
		}
	}
	if n > 1 {
		return usageError("zero " + cmd + ": one backend flag at a time (--podman, --docker-rootless, --docker, " + backendFlag + ")")
	}
	if n == 1 && os.Getenv("Z3R0_DRIVER") == "vm" {
		return usageError("zero " + cmd + ": Z3R0_DRIVER=vm and a backend flag cannot be combined")
	}
	return nil
}

// flagsBefore is args up to the first word that is not a flag. The prompt of
// `run` is free text: a backend flag after it belongs to the prompt.
func flagsBefore(cmd string, args []string) []string {
	if cmd != "run" {
		return args
	}
	for i := 0; i < len(args); i++ {
		if args[i] == backendFlag {
			i++ // its value is not a word of the prompt
			continue
		}
		if !strings.HasPrefix(args[i], "-") {
			return args[:i]
		}
	}
	return args
}

// backendAt reads a --sandbox-backend flag at args[i]: its value and how many
// words it takes. A missing value is "" and fails the check of the value.
func backendAt(args []string, i int) (string, int, bool) {
	a := args[i]
	if a == backendFlag {
		if i+1 < len(args) {
			return args[i+1], 2, true
		}
		return "", 1, true
	}
	if v, ok := strings.CutPrefix(a, backendFlag+"="); ok {
		return v, 1, true
	}
	return "", 0, false
}

// isRuntimeFlag is a container runtime flag. vm has no flag of its own: it is
// chosen with --sandbox-backend vm (ADR 0061, amended).
func isRuntimeFlag(a string) bool {
	rt := strings.TrimPrefix(a, "--")
	return strings.HasPrefix(a, "--") && rt != "vm" && slices.Contains(core.Runtimes, rt)
}

// runtimeFlag takes the backend flag out of args, if there is one. For run only
// a flag before the first word of the prompt counts: `zero run explain --docker`
// keeps --docker in the prompt.
func runtimeFlag(cmd string, args []string) (string, []string) {
	pre := flagsBefore(cmd, args)
	for i := 0; i < len(pre); i++ {
		if isRuntimeFlag(pre[i]) {
			return strings.TrimPrefix(pre[i], "--"), slices.Delete(slices.Clone(args), i, i+1)
		}
		if v, k, ok := backendAt(pre, i); ok {
			return v, slices.Delete(slices.Clone(args), i, i+k)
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
