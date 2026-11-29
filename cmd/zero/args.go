package main

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/Breee/z3r0/internal/core"
)

// argSpec says what a command accepts: options without a value, options
// with one, and how many other arguments.
type argSpec struct {
	flags    []string
	values   []string
	min, max int
	names    string
}

// createCommands act on a sandbox; they take a runtime flag.
var createCommands = []string{"up", "opencode", "vscode", "copilot", "claude", "run"}

var argSpecs = map[string]argSpec{
	"up":         {flags: []string{"--approve", "--vm", "--podman", "--docker-rootless", "--docker"}, values: []string{"--max-input"}},
	"opencode":   {flags: []string{"--tui", "--web", "--podman", "--docker-rootless", "--docker"}},
	"vscode":     {flags: []string{"--podman", "--docker-rootless", "--docker"}},
	"web":        {},
	"status":     {},
	"stop":       {},
	"logs":       {flags: []string{"-f", "--follow"}},
	"pause":      {},
	"rm":         {flags: []string{"-y"}},
	"ls":         {},
	"ui":         {},
	"switch":     {max: 1, names: "NAME"},
	"completion": {min: 1, max: 1, names: "bash"},
	"install":    {flags: []string{"--podman", "--docker-rootless", "--docker", "--plain", "--identity", "--no-identity"}, values: []string{"--user"}},
	"doctor":     {},
	"tutorial":   {flags: []string{"--offer", "--plain"}},
	"version":    {},
	"help":       {},
	"ctx":        {},
	"ctx list":   {},
	"ctx use":    {min: 1, max: 1, names: "NAME"},
	"ctx new":    {min: 1, max: -1, names: "NAME [PATH...]"},
	"ctx add":    {max: -1, names: "[PATH...]"},
	"ctx remove": {max: -1, names: "[PATH...]"},
	"ctx rm":     {flags: []string{"-y"}, min: 1, max: 1, names: "NAME"},
}

// usageError is a mistake in the command line; zero exits with 2.
type usageError string

func (e usageError) Error() string { return string(e) }

// checkArgs refuses what a command does not know, before anything runs.
// The prompt of `run` is free text.
func checkArgs(cmd string, args []string) error {
	if slices.Contains(createCommands, cmd) {
		if err := checkRuntimeFlags(cmd, args); err != nil {
			return err
		}
	}
	if cmd == "copilot" || cmd == "claude" {
		return nil // arguments go to the tool
	}
	if cmd == "run" {
		if len(args) == 0 {
			return usageError("zero run: needs a prompt")
		}
		return nil
	}
	if cmd == "opencode" && slices.Contains(args, "--tui") && slices.Contains(args, "--web") {
		return usageError("zero opencode: --tui or --web, not both")
	}
	if cmd == "ctx" && len(args) > 0 {
		if args[0] == "--prompt" {
			args = args[1:]
		} else if _, ok := argSpecs["ctx "+args[0]]; ok {
			cmd, args = "ctx "+args[0], args[1:]
		} else {
			return usageError(fmt.Sprintf("zero ctx: unknown subcommand %q (subcommands: use, new, add, remove, rm)", args[0]))
		}
	}
	spec := argSpecs[cmd]
	n := 0
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case contains(spec.flags, a):
		case contains(spec.values, a):
			i++
			if i == len(args) {
				return usageError(fmt.Sprintf("zero %s: %s needs a value", cmd, a))
			}
			if a == "--user" {
				continue // a name, checked by install
			}
			if v, err := strconv.Atoi(args[i]); err != nil || v <= 0 {
				return usageError(fmt.Sprintf("zero %s: %s needs a number above 0, got %q", cmd, a, args[i]))
			}
		case strings.HasPrefix(a, "-"):
			return usageError(fmt.Sprintf("zero %s: unknown option %q (options: %s)", cmd, a, spec.options()))
		default:
			n++
		}
	}
	if n < spec.min || spec.max >= 0 && n > spec.max {
		if spec.names == "" {
			return usageError(fmt.Sprintf("zero %s: takes no argument, got %q (options: %s)", cmd, strings.Join(args, " "), spec.options()))
		}
		return usageError(fmt.Sprintf("usage: zero %s %s", cmd, strings.TrimSpace(spec.optionUsage()+" "+spec.names)))
	}
	return nil
}

func (s argSpec) options() string {
	all := append([]string{}, s.flags...)
	for _, v := range s.values {
		all = append(all, v+" N")
	}
	if len(all) == 0 {
		return "none"
	}
	return strings.Join(all, ", ")
}

func (s argSpec) optionUsage() string {
	out := ""
	for _, f := range s.flags {
		out += "[" + f + "] "
	}
	return strings.TrimSpace(out)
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
	for _, rt := range core.Runtimes {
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

func contains(list []string, a string) bool {
	for _, x := range list {
		if x == a {
			return true
		}
	}
	return false
}
