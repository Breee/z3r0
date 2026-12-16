// zero: an OpenShell sandbox per workspace with opencode inside; the terminal
// UI runs in the sandbox over ssh, the web UI through a local forward.
package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"

	"github.com/Breee/z3r0/internal/install"
	"github.com/Breee/z3r0/internal/sandbox/openshell"
	"github.com/Breee/z3r0/internal/setup"
	"github.com/Breee/z3r0/internal/zero"
)

const usageText = `zero: one coding agent per workspace, in a locked sandbox; it pushes only to its own branch.
First: sudo zero install, then zero up; this text: zero help.

Usage: zero [-c WORKSPACE] COMMAND [OPTIONS]      options of one command: zero COMMAND --help
       zero                                  the workspace screen

Work in the workspace
  up          start or continue the sandbox
  opencode    up, then the agent here; --web in the browser
  web         same as opencode --web
  vscode      up, then VS Code on the sandbox
  copilot     up, then the Copilot CLI in the sandbox; arguments go to it
  claude      up, then Claude Code in the sandbox; arguments go to it
  run PROMPT  up, then one prompt
  status      sandbox, access, rules and port forward
  logs        agent log of the sandbox; -f follows it
  stop        end the port forward; the sandbox keeps running
  down        stop the sandbox and revoke its access; files stay
  rm          delete the sandbox, after listing work not pushed

Workspaces
  ls          all workspaces with status, access and rules; leftovers
  ui          web page: workspaces, what each agent may reach, decisions
  switch      make a workspace the current one: switch NAME, or pick from the list
  ctx         workspaces and their directories: list, use, new, add, remove, rename, rm

This machine
  install     set up this computer (sudo)
  doctor      check the setup and, inside a repository, its GitLab project settings
  tutorial    short guided start (also offered at the first zero)
  completion  bash completion: source <(zero completion bash)
  version     version of this build
  help        this text; help COMMAND: one command

Examples
  cd ~/repos/app && zero opencode
  zero -c app status

Workspace: -c, else ZERO_CONTEXT, else the current directory's, else the current one.
Exit codes: 0 done, 1 failed, 2 wrong command or option (nothing ran).
`

const bashCompletion = `_zero() {
  local cur=${COMP_WORDS[COMP_CWORD]}
  case ${COMP_WORDS[COMP_CWORD-1]} in
    switch|use|-c|--context)
      COMPREPLY=($(compgen -W "$(zero ctx 2>/dev/null | cut -c3- | cut -d' ' -f1)" -- "$cur")) ;;
    up|opencode|vscode|copilot|claude)
      COMPREPLY=($(compgen -W "--podman --docker-rootless --docker --vm --approve --max-input --tui --web" -- "$cur")) ;;
    ctx)
      COMPREPLY=($(compgen -W "list use new add remove rename rm" -- "$cur")) ;;
    install)
      COMPREPLY=($(compgen -W "--podman --docker-rootless --docker --plain --user --identity --no-identity" -- "$cur")) ;;
    tutorial)
      COMPREPLY=($(compgen -W "--offer --plain" -- "$cur")) ;;
    zero)
      COMPREPLY=($(compgen -W "up opencode vscode copilot claude web run status stop logs down rm ls ui switch ctx install doctor tutorial version completion" -- "$cur")) ;;
  esac
}
complete -F _zero zero
`

// usage prints the help, coloured on a terminal.
func usage(out *os.File) {
	t := usageText
	if zero.Fancy(out) {
		t = zero.StyleHelp(t)
	}
	fmt.Fprint(out, t)
}

func main() {
	openshell.Bin = setup.CLI()
	if len(os.Args) < 2 && zero.Interactive() {
		refuseRootScreen()
		exe, err := os.Executable()
		if err == nil {
			args, argsErr := screenArgs(exe, zero.TutorialOfferable(), zero.Tutorial, zero.Home)
			if argsErr == nil && args == nil {
				return
			}
			if argsErr == nil {
				os.Args = append(os.Args[:1], args...)
			}
			err = argsErr
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "zero:", err)
			os.Exit(1)
		}
	}
	runZero(os.Args[1:])
}

// screenArgs is what the terminal screens hand over: nil to leave without a
// command. The tutorial is offered first; its answer is kept when it has one.
func screenArgs(exe string, offerable bool, offer func(bool) ([]string, error), home func(string) ([]string, error)) ([]string, error) {
	var args []string
	var err error
	if offerable {
		args, err = offer(true)
	}
	if err == nil && args == nil {
		args, err = home(exe)
	}
	return args, err
}

// runZero is one command; the tutorial may hand over its own arguments.
func runZero(in []string) {
	if len(in) == 0 {
		usage(os.Stderr)
		os.Exit(2)
	}
	ctx, rest, err := contextFlag(in)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if len(rest) == 0 {
		usage(os.Stderr)
		os.Exit(2)
	}
	cmd, args := rest[0], rest[1:]
	switch cmd {
	case "-h", "--help":
		cmd = "help"
	case "--version":
		cmd = "version"
	case "attach": // name before #148
		cmd = "opencode"
	case "code":
		cmd = "vscode"
	case "pause": // name before #242
		cmd = "down"
	}
	if _, ok := argSpecs[cmd]; !ok {
		fmt.Fprintf(os.Stderr, "zero: unknown command %q; try: zero help\n\n", cmd)
		usage(os.Stderr)
		os.Exit(2)
	}
	if h := helpWanted(cmd, args); h != "" {
		fmt.Print(commandHelp(h))
		return
	}
	if cmd == "help" && len(args) > 0 {
		c := strings.Join(args, " ")
		if _, ok := argSpecs[c]; !ok {
			fmt.Fprintf(os.Stderr, "zero help: unknown command %q; try: zero help\n", c)
			os.Exit(2)
		}
		fmt.Print(commandHelp(c))
		return
	}
	if err := checkArgs(cmd, args); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	create := slices.Contains(createCommands, cmd)
	var wantRuntime string
	if create {
		wantRuntime, args = runtimeFlag(cmd, args)
	}
	switch cmd {
	case "help":
		usage(os.Stdout)
		return
	case "version":
		fmt.Println("zero", zero.Version())
		return
	case "tutorial":
		if slices.Contains(args, "--plain") || !zero.Interactive() {
			zero.TutorialPlain(os.Stdout)
			return
		}
		refuseRootScreen()
		offer := slices.Contains(args, "--offer")
		handover, err := zero.Tutorial(offer)
		if err != nil {
			fatal(err)
		}
		if handover == nil {
			return
		}
		runZero(handover)
		return
	case "install":
		if err := install.Install(installRuntimes(args), installUser(args), installIdentity(args), slices.Contains(args, "--plain")); err != nil {
			fatal(err)
		}
		return
	case "doctor":
		if err := zero.Doctor(os.Stdout); err != nil {
			fatal(err)
		}
		return
	case "ui":
		if err := zero.UI(os.Stdout); err != nil {
			fatal(err)
		}
		return
	case "ls":
		if err := zero.Ls(os.Stdout); err != nil {
			fatal(err)
		}
		return
	case "switch":
		if err := zero.Switch(os.Stdin, os.Stdout, args); err != nil {
			fatal(err)
		}
		return
	case "completion":
		if args[0] != "bash" {
			fmt.Fprintln(os.Stderr, "usage: zero completion bash")
			os.Exit(2)
		}
		fmt.Print(bashCompletion)
		return
	case "ctx":
		if err := zero.Ctx(os.Stdout, ctx, args); err != nil {
			fatal(err)
		}
		return
	}

	if cmd == "opencode" && !slices.Contains(args, "--web") {
		if err := zero.NeedTerminal(); err != nil {
			fatal(err)
		}
	}
	if cmd == "copilot" {
		if err := zero.CopilotNeedsTerminal(args); err != nil {
			fatal(err)
		}
	}
	if cmd == "claude" {
		if err := zero.ClaudeNeedsTerminal(args); err != nil {
			fatal(err)
		}
	}
	z, err := zero.Open(ctx, create)
	if err != nil {
		fatal(err)
	}
	z.WantRuntime = wantRuntime

	switch cmd {
	case "up":
		z.Approve = slices.Contains(args, "--approve")
		if i := slices.Index(args, "--max-input"); i >= 0 {
			mib, _ := strconv.Atoi(args[i+1])
			z.MaxInput = int64(mib) << 20
		}
		if slices.Contains(args, "--vm") || os.Getenv("Z3R0_DRIVER") == "vm" {
			if err = z.UseVM(); err != nil {
				break
			}
		}
		if _, err = z.Up(os.Stdout); err == nil {
			fmt.Println("next: zero opencode")
		}
	case "opencode":
		web := slices.Contains(args, "--web")
		if web {
			err = z.Web(os.Stdout)
		} else {
			err = z.Attach(os.Stdout)
		}
	case "copilot":
		err = z.Copilot(os.Stdout, args)
	case "claude":
		err = z.Claude(os.Stdout, args)
	case "run":
		err = z.Run(os.Stdout, args)
	case "vscode":
		err = z.Code(os.Stdout)
	case "web":
		err = z.Web(os.Stdout)
	case "status":
		err = z.Status(os.Stdout)
	case "stop":
		err = z.Stop(os.Stdout)
	case "logs":
		err = z.Logs(os.Stdout, len(args) > 0)
	case "down":
		err = z.Pause(os.Stdout)
	case "rm":
		if err = z.Rm(os.Stdout, slices.Contains(args, "-y")); err == nil {
			ws := z.Workspace
			fmt.Printf("workspace %s is kept; to delete it: zero ctx rm %s\n", ws, ws)
		}
	}
	if err != nil {
		// Propagate the exit code of interactive children (attach/run/code).
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			os.Exit(ee.ExitCode())
		}
		fatal(err)
	}
}

// contextFlag takes -c/--context NAME out of the arguments. Arguments after
// `run` belong to the prompt and stay untouched.
func contextFlag(in []string) (ctx string, rest []string, err error) {
	named := func(v string) error {
		if v == "" || strings.HasPrefix(v, "-") {
			return usageError(fmt.Sprintf("zero: -c needs a workspace name, got %q", v))
		}
		ctx = v
		return nil
	}
	for i := 0; i < len(in); i++ {
		a := in[i]
		switch {
		case len(rest) > 0 && (rest[0] == "run" || rest[0] == "copilot" || rest[0] == "claude"):
			rest = append(rest, a)
		case a == "-c" || a == "--context":
			i++
			if i == len(in) {
				return "", nil, usageError("zero: -c needs a workspace name")
			}
			if err := named(in[i]); err != nil {
				return "", nil, err
			}
		case strings.HasPrefix(a, "--context="):
			if err := named(strings.TrimPrefix(a, "--context=")); err != nil {
				return "", nil, err
			}
		default:
			rest = append(rest, a)
		}
	}
	return ctx, rest, nil
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "zero:", err)
	os.Exit(1)
}

// rootScreenError is printed when a screen is started as administrator.
const rootScreenError = "zero: this screen does not run as administrator; run it as yourself, without sudo"

// screenAsRoot is the pure decision behind the root refusal (ADR 0065).
func screenAsRoot(euid int) bool { return euid == 0 }

func refuseRootScreen() {
	if screenAsRoot(os.Geteuid()) {
		fmt.Fprintln(os.Stderr, rootScreenError)
		os.Exit(1)
	}
}
