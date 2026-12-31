// zero: an OpenShell sandbox per workspace with opencode inside; the terminal
// UI runs in the sandbox over ssh, the web UI through a local forward.
package main

import (
	"fmt"
	"os"

	"github.com/Breee/z3r0/internal/sandbox/openshell"
	"github.com/Breee/z3r0/internal/setup"
	"github.com/Breee/z3r0/internal/zero"
)

const usageText = `zero: one coding agent per workspace, in a locked sandbox; it pushes only to its own branch.
First: sudo zero install, then zero up; this text: zero help.

Usage: zero [-w NAME] COMMAND [OPTIONS]      options of one command: zero COMMAND --help
       zero                                  the workspace screen

Work in the workspace
  up          start or continue the sandbox
  opencode    up, then the agent here; --web opens it in the browser
  vscode      up, then VS Code on the sandbox
  copilot     up, then the Copilot CLI in the sandbox; arguments go to it
  claude      up, then Claude Code in the sandbox; arguments go to it
  run PROMPT  up, then one prompt
  logs        agent log of the sandbox; -f follows it
  down        stop the sandbox and revoke its access; files stay
  rm          delete the sandbox, after listing work not pushed

Workspaces
  ps          all workspaces with status, access and rules; leftovers; -o json|yaml
  workspace   ls, create, inspect, add, drop, rename, rm: the workspace is named NAME
  config      list, get, set, unset, add, remove, edit, check: the keys of a workspace or --global

This machine
  install     set up this computer (sudo)
  uninstall   remove what install set up (sudo)
  auth        sign in to GitLab: login, status, logout (-o json|yaml for status)
  doctor      check the setup and, inside a repository, its GitLab project settings
  tutorial    short guided start (also offered at the first zero)
  completion  shell completion: zero completion bash|zsh|fish
  version     version of this build
  help        this text; help COMMAND: one command

Examples
  cd ~/repos/app && zero opencode
  zero workspace inspect app
  zero -w app rm

Workspace: -w NAME. Without it, a directory in workspaces asks; outside them zero says to use -w NAME (zero workspace ls lists them).
Exit codes: 0 done, 1 failed, 2 wrong command or option (nothing ran).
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
