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
// with one, and how many other arguments; help is its --help text.
type argSpec struct {
	flags    []string
	values   []string
	min, max int
	names    string
	help     string
}

// createCommands act on a sandbox; they take a runtime flag.
var createCommands = []string{"up", "opencode", "vscode", "copilot", "claude", "run"}

const toolHelp = `
  --podman, --docker-rootless, --docker   container tool of a new sandbox`

var argSpecs = map[string]argSpec{
	"up": {flags: []string{"--approve", "--vm", "--podman", "--docker-rootless", "--docker"}, values: []string{"--max-input"}, help: `Start or continue the workspace's sandbox.
  --approve        accept wider rules without asking
  --vm             a MicroVM sandbox instead of a container
  --max-input N    size limit for input directories, MiB` + toolHelp},
	"opencode": {flags: []string{"--tui", "--web", "--podman", "--docker-rootless", "--docker"}, help: `up, then the opencode agent here.
  --tui            the terminal interface (default)
  --web            open the agent in the browser` + toolHelp},
	"vscode":     {flags: []string{"--podman", "--docker-rootless", "--docker"}, help: "up, then VS Code on the sandbox." + toolHelp},
	"copilot":    {max: -1, names: "[ARGS...]", help: "up, then the Copilot CLI in the sandbox; ARGS go to it." + toolHelp},
	"claude":     {max: -1, names: "[ARGS...]", help: "up, then Claude Code in the sandbox; ARGS go to it." + toolHelp},
	"run":        {min: 1, max: -1, names: "PROMPT", help: "up, then one prompt to the agent." + toolHelp},
	"web":        {help: "Same as zero opencode --web."},
	"status":     {help: "Sandbox, access, rules and port forward of the workspace."},
	"stop":       {help: "End the port forward; the sandbox keeps running."},
	"logs":       {flags: []string{"-f", "--follow"}, help: "Agent log of the sandbox.\n  -f, --follow     keep printing new lines"},
	"down":       {help: "Stop the sandbox and revoke its access; files stay; zero up continues. Not for --vm sandboxes. Old name: pause."},
	"rm":         {flags: []string{"-y"}, help: "Delete the sandbox, after listing work not pushed.\n  -y               do not ask"},
	"ls":         {help: "All workspaces with status, access and rules; leftovers."},
	"ui":         {help: "Web page: workspaces, what each agent may reach, decisions."},
	"switch":     {max: 1, names: "[NAME]", help: "Make a workspace the current one; without NAME pick from the list."},
	"completion": {min: 1, max: 1, names: "bash", help: "Bash completion: source <(zero completion bash)"},
	"install": {flags: []string{"--podman", "--docker-rootless", "--docker", "--plain", "--identity", "--no-identity"}, values: []string{"--user"}, help: `Set up this computer (run with sudo); asks which container tools without flags.
  --podman, --docker-rootless, --docker   container tools to set up
  --plain          no screen, plain text
  --user NAME      name of the service user
  --identity, --no-identity   switch the identity part on or off`},
	"doctor":     {help: "Check the setup and, inside a repository, its GitLab project settings."},
	"tutorial":   {flags: []string{"--offer", "--plain"}, help: "Short guided start.\n  --plain          as plain text\n  --offer          ask first whether to start it"},
	"version":    {help: "Version of this build."},
	"help":       {max: 2, names: "[COMMAND]", help: "The overview, or the help of COMMAND."},
	"ctx":        {help: "Workspaces and their directories. Subcommands: list, use, new, add, remove, rename, rm; zero ctx SUB --help."},
	"ctx list":   {help: "List the workspaces; * current, + of this directory."},
	"ctx use":    {min: 1, max: 1, names: "NAME", help: "Make NAME the current workspace."},
	"ctx new":    {min: 1, max: -1, names: "NAME [PATH...]", help: "New workspace NAME with the directories PATH (default: here)."},
	"ctx add":    {max: -1, names: "[PATH...]", help: "Add directories to the workspace (default: here)."},
	"ctx remove": {max: -1, names: "[PATH...]", help: "Take directories out of the workspace (default: here)."},
	"ctx rename": {min: 2, max: 2, names: "OLD NEW", help: "Rename a workspace; its sandbox and access stay."},
	"ctx rm":     {flags: []string{"-y"}, min: 1, max: 1, names: "NAME", help: "Delete workspace NAME and its sandbox.\n  -y               do not ask"},
}

// commandHelp is the --help text of cmd ("ctx new" for a subcommand).
func commandHelp(cmd string) string {
	s := argSpecs[cmd]
	return "usage: zero [-c WORKSPACE] " + strings.Join(strings.Fields(cmd+" "+s.optionUsage()+" "+s.names), " ") + "\n" + s.help + "\n"
}

// helpWanted is the command whose help args ask for, or "".
// copilot, claude and run pass later arguments on, so only the first counts.
func helpWanted(cmd string, args []string) string {
	isHelp := func(a string) bool { return a == "-h" || a == "--help" }
	if cmd == "ctx" && len(args) > 0 {
		if _, ok := argSpecs["ctx "+args[0]]; ok {
			cmd, args = "ctx "+args[0], args[1:]
		}
	}
	if slices.Contains([]string{"copilot", "claude", "run"}, cmd) {
		if len(args) > 0 && isHelp(args[0]) {
			return cmd
		}
		return ""
	}
	if slices.ContainsFunc(args, isHelp) {
		return cmd
	}
	return ""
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
			return usageError(fmt.Sprintf("zero ctx: unknown subcommand %q (subcommands: list, use, new, add, remove, rename, rm); see: zero ctx --help", args[0]))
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
			return usageError(fmt.Sprintf("zero %s: unknown option %q (options: %s); see: zero %s --help", cmd, a, spec.options(), cmd))
		default:
			n++
		}
	}
	if n < spec.min || spec.max >= 0 && n > spec.max {
		if spec.names == "" {
			return usageError(fmt.Sprintf("zero %s: takes no argument, got %q; see: zero %s --help", cmd, strings.Join(args, " "), cmd))
		}
		return usageError(fmt.Sprintf("usage: zero %s %s; see: zero %s --help", cmd, strings.TrimSpace(spec.optionUsage()+" "+spec.names), cmd))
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
	for _, v := range s.values {
		out += "[" + v + " N] "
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
