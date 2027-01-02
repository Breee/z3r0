package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/Breee/z3r0/internal/completion"
	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/install"
	"github.com/Breee/z3r0/internal/uninstall"
	"github.com/Breee/z3r0/internal/workspace"
	"github.com/Breee/z3r0/internal/zero"
)

// workspaceName is -w: the workspace the command acts on; it never asks.
var workspaceName string

// newRoot is the whole command line: Cobra parses, shows help and completes;
// every command runs through execute.
func newRoot() *cobra.Command {
	workspaceName = ""
	root := &cobra.Command{
		Use:               "zero",
		Version:           zero.Version(),
		SilenceUsage:      true,
		SilenceErrors:     true,
		CompletionOptions: cobra.CompletionOptions{DisableDefaultCmd: true},
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) > 0 {
				return usageError(fmt.Sprintf("zero: unknown command %q; try: zero help", args[0]))
			}
			return nil
		},
		RunE: func(*cobra.Command, []string) error {
			usage(os.Stderr)
			return usageError("")
		},
		PersistentPreRunE: func(c *cobra.Command, _ []string) error {
			if f := c.Root().PersistentFlags().Lookup("workspace"); f.Changed && (workspaceName == "" || strings.HasPrefix(workspaceName, "-")) {
				return usageError(fmt.Sprintf("zero: -w needs a workspace name, got %q", workspaceName))
			}
			if p := c.Parent(); p != nil && p.Name() == "workspace" && c.Root().PersistentFlags().Changed("workspace") {
				return usageError(fmt.Sprintf("%s: the workspace is named, not -w; use: %s", c.CommandPath(), strings.TrimSpace(c.CommandPath()+" "+strings.TrimPrefix(c.Use, c.Name()))))
			}
			return nil
		},
	}
	root.PersistentFlags().StringVarP(&workspaceName, "workspace", "w", "", "workspace to act on; without it zero asks or says which")
	root.RegisterFlagCompletionFunc("workspace", workspaceNames)
	root.SetVersionTemplate("zero {{.Version}}\n")
	def := root.HelpFunc()
	root.SetHelpFunc(func(c *cobra.Command, a []string) {
		if c == root {
			usage(os.Stdout)
			return
		}
		def(c, a)
	})
	root.SetFlagErrorFunc(func(c *cobra.Command, err error) error {
		return usageError(fmt.Sprintf("%s: %v; see: %s --help", c.CommandPath(), err, c.CommandPath()))
	})

	root.AddCommand(
		withRuntime(&cobra.Command{
			Use: "up", Short: "start or continue the sandbox", Args: cobra.NoArgs,
			RunE: func(c *cobra.Command, a []string) error {
				if v, _ := c.Flags().GetInt("max-input"); c.Flags().Changed("max-input") && v <= 0 {
					return usageError("zero up: --max-input needs a number above 0")
				}
				return execute("up", given(c, a...))
			},
		}, func(c *cobra.Command) {
			c.Flags().Bool("approve", false, "accept wider rules without asking")
			c.Flags().Int("max-input", 0, "size limit for input directories, MiB")
		}),
		withRuntime(&cobra.Command{
			Use: "opencode", Short: "up, then the opencode agent here (--web: in the browser)", Args: cobra.NoArgs,
			RunE: func(c *cobra.Command, a []string) error {
				if t, _ := c.Flags().GetBool("tui"); t {
					if w, _ := c.Flags().GetBool("web"); w {
						return usageError("zero opencode: --tui or --web, not both")
					}
				}
				return execute("opencode", given(c, a...))
			},
		}, func(c *cobra.Command) {
			c.Flags().Bool("tui", false, "the terminal interface (default)")
			c.Flags().Bool("web", false, "open the agent in the browser")
		}),
		withRuntime(&cobra.Command{
			Use: "vscode", Short: "up, then VS Code on the sandbox", Args: cobra.NoArgs,
			RunE: func(c *cobra.Command, a []string) error { return execute("vscode", given(c, a...)) },
		}),
		rawCommand("copilot", "[ARGS...]", "up, then the Copilot CLI in the sandbox; ARGS go to it", cobra.ArbitraryArgs),
		rawCommand("claude", "[ARGS...]", "up, then Claude Code in the sandbox; ARGS go to it", cobra.ArbitraryArgs),
		rawCommand("run", "PROMPT", "up, then one prompt to the agent", func(_ *cobra.Command, a []string) error {
			if len(a) == 0 {
				return usageError("zero run: needs a prompt")
			}
			return nil
		}),
		withFlags(&cobra.Command{Use: "logs", Short: "agent log of the sandbox", Args: cobra.NoArgs,
			RunE: func(c *cobra.Command, a []string) error { return execute("logs", given(c, a...)) }},
			func(c *cobra.Command) { c.Flags().BoolP("follow", "f", false, "keep printing new lines") }),
		&cobra.Command{Use: "down", Short: "stop the sandbox and revoke its access; files stay; zero up continues", Args: cobra.NoArgs,
			RunE: func(c *cobra.Command, a []string) error { return execute("down", given(c, a...)) }},
		withFlags(&cobra.Command{Use: "rm", Short: "delete the sandbox, after listing work not pushed",
			Args: func(_ *cobra.Command, a []string) error {
				if len(a) > 0 {
					return usageError(fmt.Sprintf("zero rm takes no name; the workspace is chosen with -w (ADR 0083); use: zero -w %s rm", a[0]))
				}
				return nil
			},
			RunE: func(c *cobra.Command, a []string) error { return execute("rm", given(c, a...)) }},
			func(c *cobra.Command) { c.Flags().BoolP("y", "y", false, "do not ask") }),
		withFlags(&cobra.Command{Use: "ps", Short: "all workspaces with status, access and rules; leftovers", Args: cobra.NoArgs,
			RunE: func(c *cobra.Command, a []string) error { return executeOutput(c, "ps", a) }},
			outputFlag),
		workspaceCommand(),
		configCommand(),
		withFlags(&cobra.Command{Use: "install", Short: "set up this computer (sudo)", Args: cobra.NoArgs,
			RunE: func(c *cobra.Command, a []string) error { return execute("install", given(c, a...)) }},
			func(c *cobra.Command) {
				runtimeFlags(c)
				c.Flags().Bool("vm", false, "also set up the MicroVM sandbox service (needs KVM)")
				c.Flags().Bool("plain", false, "no screen, plain text")
				c.Flags().String("user", "", "name of the service user")
				c.Flags().Bool("identity", false, "switch the identity part on")
				c.Flags().Bool("no-identity", false, "switch the identity part off")
			}),
		withFlags(&cobra.Command{Use: "uninstall", Short: "remove what install set up (sudo); --purge also your workspaces and data", Args: cobra.NoArgs,
			RunE: func(c *cobra.Command, a []string) error { return execute("uninstall", given(c, a...)) }},
			func(c *cobra.Command) {
				c.Flags().Bool("purge", false, "also delete your workspaces, sandboxes, team config and state")
			}),
		withFlags(&cobra.Command{Use: "tutorial", Short: "short guided start (also offered at the first zero)", Args: cobra.NoArgs,
			RunE: func(c *cobra.Command, a []string) error { return execute("tutorial", given(c, a...)) }},
			func(c *cobra.Command) {
				c.Flags().Bool("offer", false, "ask first whether to start it")
				c.Flags().Bool("plain", false, "as plain text")
			}),
		authCommand(),
		skillsCommand(),
		&cobra.Command{Use: "doctor", Short: "check the setup and, inside a repository, its GitLab project settings", Args: cobra.NoArgs,
			RunE: func(c *cobra.Command, a []string) error { return execute("doctor", given(c, a...)) }},
		&cobra.Command{Use: "version", Short: "version of this build", Args: cobra.NoArgs,
			RunE: func(c *cobra.Command, a []string) error { return execute("version", given(c, a...)) }},
		&cobra.Command{Use: "completion bash|zsh|fish", Short: "shell completion script for bash, zsh or fish: source <(zero completion bash)", Args: cobra.ExactArgs(1),
			ValidArgs: []string{"bash", "zsh", "fish"}, DisableFlagParsing: false,
			RunE: func(c *cobra.Command, a []string) error {
				switch a[0] {
				case "bash":
					return root.GenBashCompletionV2(os.Stdout, true)
				case "zsh":
					return root.GenZshCompletion(os.Stdout)
				case "fish":
					return root.GenFishCompletion(os.Stdout, true)
				}
				return usageError("usage: zero completion bash|zsh|fish")
			}},
	)
	wrapArgs(root)
	return root
}

// wrapArgs makes every wrong argument count a usage error with the same hint
// as a wrong option: exit 2, nothing runs.
func wrapArgs(c *cobra.Command) {
	if check := c.Args; check != nil {
		c.Args = func(cmd *cobra.Command, a []string) error {
			if p := cmd.Parent(); p != nil && p.Name() == "workspace" && cmd.Root().PersistentFlags().Changed("workspace") {
				return usageError(fmt.Sprintf("%s: the workspace is named, not -w; use: %s", cmd.CommandPath(), strings.Join(strings.Fields(cmd.CommandPath()+" "+strings.TrimPrefix(cmd.Use, cmd.Name())), " ")))
			}
			err := check(cmd, a)
			var u usageError
			if err == nil || errors.As(err, &u) {
				return err
			}
			return usageError(fmt.Sprintf("%s: %v; see: %s --help", cmd.CommandPath(), err, cmd.CommandPath()))
		}
	}
	for _, s := range c.Commands() {
		wrapArgs(s)
	}
}

// rawCommand is a command whose arguments belong to the tool it starts, so
// flags are not parsed here; --help as the first argument still shows zero's help.
func rawCommand(name, names, short string, args cobra.PositionalArgs) *cobra.Command {
	return &cobra.Command{
		Use: name + " " + names, Short: short, Args: args,
		DisableFlagParsing: true,
		RunE: func(c *cobra.Command, a []string) error {
			if len(a) > 0 && (a[0] == "-h" || a[0] == "--help") {
				return c.Help()
			}
			return execute(name, a)
		},
	}
}

func workspaceCommand() *cobra.Command {
	c := &cobra.Command{
		Use: "workspace", Short: "workspaces and their directories: ls, create, inspect, add, drop, rename, rm",
		Args: func(_ *cobra.Command, a []string) error {
			if len(a) > 0 {
				return usageError(fmt.Sprintf("zero workspace: unknown subcommand %q; see: zero workspace --help", a[0]))
			}
			return nil
		},
		RunE: func(c *cobra.Command, a []string) error { return c.Help() },
	}
	c.AddCommand(
		withFlags(&cobra.Command{Use: "ls", Short: "all workspaces and their directories; -o json|yaml for scripts", Args: cobra.NoArgs,
			RunE: func(c *cobra.Command, a []string) error { return executeOutput(c, "workspace", []string{"ls"}) }},
			outputFlag),
		workspaceSub("create", "create NAME [PATH...]", "new workspace NAME with the directories PATH (default: here)", cobra.MinimumNArgs(1), nil),
		withFlags(&cobra.Command{Use: "inspect NAME", Short: "one workspace: sandbox, access, rules and port forward; -o json|yaml for scripts", Args: cobra.ExactArgs(1),
			ValidArgsFunction: firstWorkspaceName,
			RunE: func(c *cobra.Command, a []string) error {
				return executeOutput(c, "workspace", []string{"inspect", a[0]})
			}},
			outputFlag),
		workspaceSub("add", "add NAME [PATH...]", "add directories to the workspace NAME (default: here)", cobra.MinimumNArgs(1), firstWorkspaceName),
		workspaceSub("drop", "drop NAME [PATH...]", "take directories out of the workspace NAME (default: here)", cobra.MinimumNArgs(1), firstWorkspaceName),
		workspaceSub("rename", "rename OLD NEW", "rename the workspace OLD to NEW; its sandbox and access stay", cobra.ExactArgs(2), firstWorkspaceName),
		withFlags(workspaceSub("rm", "rm NAME", "delete the workspace NAME and its sandbox", cobra.ExactArgs(1), firstWorkspaceName),
			func(c *cobra.Command) { c.Flags().BoolP("y", "y", false, "do not ask") }),
	)
	return c
}

func configCommand() *cobra.Command {
	verbs := []struct{ use, short, args string }{
		{"list", "every key and its value; -o json|yaml for scripts", ""},
		{"get", "one key's value", "KEY"},
		{"set", "set a key to VALUE...; a single value takes one", "KEY VALUE..."},
		{"unset", "remove a key", "KEY"},
		{"add", "add VALUE... to a list key", "KEY VALUE..."},
		{"remove", "take VALUE... out of a list key", "KEY VALUE..."},
		{"edit", "open the config file in $EDITOR", ""},
		{"check", "load the whole config as zero up does; exit 1 with the reason when it does not", ""},
	}
	c := &cobra.Command{
		Use: "config", Short: "the config keys of a workspace or --global; a change opens a merge request for the team config",
		Long: "Keys: capabilities, network.allow, tools, instructions, skills (lists); model, sandbox_backend, image (values) of a workspace; providers, provider_keys.<provider>, litellm with --global. A team change opens a merge request (ADR 0089) and is not live until it is merged; a machine-local workspace is changed at once.",
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, a []string) error { return c.Help() },
	}
	for _, v := range verbs {
		verb := v.use
		sub := &cobra.Command{
			Use: verb + " " + v.args, Short: v.short,
			Args: cobra.ArbitraryArgs,
			RunE: func(c *cobra.Command, a []string) error {
				global, _ := c.Flags().GetBool("global")
				personal, _ := c.Flags().GetBool("personal")
				ws := workspaceName
				if !global && !personal && ws == "" && verb != "check" {
					write := verb == "set" || verb == "unset" || verb == "add" || verb == "remove" || verb == "edit"
					name, err := zero.ConfigWorkspace(write)
					if err != nil {
						return err
					}
					ws = name
				}
				return zero.ConfigCommand(os.Stdout, ws, global, personal, verb, configArgs(c, a))
			},
		}
		sub.Flags().Bool("global", false, "the global config: providers, provider_keys.<name>, litellm")
		sub.Flags().Bool("personal", false, "edit only: open your own file (local.yaml) instead of the workspace")
		if verb == "list" {
			outputFlag(sub)
		}
		c.AddCommand(sub)
	}
	return c
}

// configArgs is the argument list a config verb reads: -o goes with list.
func configArgs(c *cobra.Command, a []string) []string {
	if o, _ := c.Flags().GetString("output"); o != "" {
		return append(a, "-o", o)
	}
	return a
}

// workspaceSub is one verb of `zero workspace`: it runs in workspace with the name as its first argument.
func workspaceSub(name, use, short string, args cobra.PositionalArgs, complete func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective)) *cobra.Command {
	return &cobra.Command{
		Use: use, Short: short, Args: args, ValidArgsFunction: complete,
		RunE: func(c *cobra.Command, a []string) error {
			return execute("workspace", append([]string{name, a[0]}, given(c, a[1:]...)...))
		},
	}
}

func firstWorkspaceName(c *cobra.Command, a []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(a) > 0 {
		return nil, cobra.ShellCompDirectiveDefault
	}
	return workspaceNames(c, a, toComplete)
}

// outputFlag is -o: the list or the inspect answer as json or yaml.
func outputFlag(c *cobra.Command) {
	c.Flags().StringP("output", "o", "", "print as json or yaml instead of the table")
	c.RegisterFlagCompletionFunc("output", func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
		return []string{"json", "yaml"}, cobra.ShellCompDirectiveNoFileComp
	})
}

// executeOutput runs a command that takes -o: the value is checked here, then
// the command runs with its arguments (-o among them).
func executeOutput(c *cobra.Command, name string, a []string) error {
	if o, _ := c.Flags().GetString("output"); o != "" && o != "json" && o != "yaml" {
		return usageError(fmt.Sprintf("%s: -o takes json or yaml, got %q", c.CommandPath(), o))
	}
	// the verb first: a workspace verb is read from args[0]
	return execute(name, append(a[:len(a):len(a)], given(c)...))
}

func withRuntime(c *cobra.Command, more ...func(*cobra.Command)) *cobra.Command {
	return withFlags(c, append(more, runtimeFlags, backendFlagOf)...)
}

func withFlags(c *cobra.Command, set ...func(*cobra.Command)) *cobra.Command {
	for _, f := range set {
		f(c)
	}
	return c
}

// runtimeFlags adds the container tool flags (--podman, --docker-rootless, --docker).
func runtimeFlags(c *cobra.Command) {
	for _, rt := range core.Runtimes {
		if rt != "vm" {
			c.Flags().Bool(rt, false, "container tool of a new sandbox")
		}
	}
}

// backendFlagOf adds --sandbox-backend: the backend of a new workspace's sandbox.
func backendFlagOf(c *cobra.Command) {
	c.Flags().String("sandbox-backend", "", "sandbox backend of a new workspace: podman, docker-rootless, docker or vm")
}

// given is the command line as the old parser saw it: the flags that were set
// and the positional arguments, in one list.
func given(c *cobra.Command, pos ...string) []string {
	var out []string
	c.Flags().Visit(func(f *pflag.Flag) {
		if f.Name == "workspace" {
			return
		}
		dash := "--"
		if len(f.Name) == 1 {
			dash = "-"
		}
		out = append(out, dash+f.Name)
		if f.Value.Type() != "bool" {
			out = append(out, f.Value.String())
		}
	})
	return append(out, pos...)
}

// execute runs one command: it takes the runtime flag out and runs it.
func execute(name string, args []string) error {
	var wantRuntime string
	// The raw verbs (run, copilot, claude) take their args unparsed, so -w
	// before the prompt or the tool's args is read here (issue #543 item 5).
	if slices.Contains(rawVerbs, name) {
		if w, rest, ok := workspaceFlag(name, args); ok {
			workspaceName, args = w, rest
		}
	}
	if slices.Contains(createCommands, name) {
		if err := checkRuntimeFlags(name, args); err != nil {
			return err
		}
		wantRuntime, args = runtimeFlag(name, args)
		if name == "up" && wantRuntime == "" && os.Getenv("Z3R0_DRIVER") == "vm" {
			wantRuntime = "vm"
		}
	}
	return dispatch(name, args, wantRuntime)
}

func workspaceNames(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	c, err := workspace.Load()
	if err != nil {
		return nil, cobra.ShellCompDirectiveError | cobra.ShellCompDirectiveNoFileComp
	}
	names := make([]string, 0, len(c.Workspaces))
	for n := range c.Workspaces {
		names = append(names, n)
	}
	slices.Sort(names)
	return names, cobra.ShellCompDirectiveNoFileComp
}

// runZero runs one command line; the tutorial may hand over its own.
func runZero(in []string) {
	root := newRoot()
	root.SetArgs(in)
	if err := root.Execute(); err != nil {
		exitErr(err)
	}
}

// exitErr ends zero with the code of the error: 2 for a wrong command line
// (nothing ran), the code of an interactive child, else 1.
func exitErr(err error) {
	var u usageError
	if errors.As(err, &u) {
		if u != "" {
			fmt.Fprintln(os.Stderr, err)
		}
		os.Exit(2)
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		os.Exit(ee.ExitCode())
	}
	var q zero.QuietExit
	if errors.As(err, &q) {
		os.Exit(q.Code)
	}
	fatal(err)
}

// dispatch runs one command with its arguments, runtime flag already taken out.
func dispatch(cmd string, args []string, wantRuntime string) error {
	switch cmd {
	case "version":
		fmt.Println("zero", zero.Version())
		return nil
	case "tutorial":
		if slices.Contains(args, "--plain") || !zero.Interactive() {
			zero.TutorialPlain(os.Stdout)
			return nil
		}
		refuseRootScreen()
		handover, err := zero.Tutorial(slices.Contains(args, "--offer"))
		if err != nil || handover == nil {
			return err
		}
		runZero(handover)
		return nil
	case "install":
		if err := install.Install(installRuntimes(args), installUser(args), installIdentity(args), slices.Contains(args, "--plain")); err != nil {
			return err
		}
		// the completion scripts go with the install, as root (ADR 0097)
		return completion.Install(newRoot(), os.Stdout)
	case "uninstall":
		if err := uninstall.Run(os.Stdout, os.Stdin, slices.Contains(args, "--purge")); err != nil {
			return err
		}
		return completion.Remove(os.Stdout, os.Geteuid() == 0)
	case "doctor":
		return zero.Doctor(os.Stdout)
	case "ps":
		return zero.PsOut(os.Stdout, outputOf(args))
	case "workspace":
		return workspaceDispatch(args)
	}

	if slices.Contains(apiCommands, cmd) {
		return apiDispatch(cmd, args, wantRuntime)
	}
	// the agent commands bring the sandbox up through the API first: the same
	// up and question loop as zero up (ADR 0096, Z-INV-1/2), then they attach
	if slices.Contains(agentCommands, cmd) {
		if err := apiUpFirst(args, wantRuntime); err != nil {
			return err
		}
	}

	create := slices.Contains(createCommands, cmd)
	if cmd == "opencode" && !slices.Contains(args, "--web") {
		if err := zero.NeedTerminal(); err != nil {
			return err
		}
	}
	if cmd == "copilot" {
		if err := zero.CopilotNeedsTerminal(args); err != nil {
			return err
		}
	}
	if cmd == "claude" {
		if err := zero.ClaudeNeedsTerminal(args); err != nil {
			return err
		}
	}
	if cmd == "logs" {
		return readDispatch(cmd, args)
	}
	z, err := zero.Open(workspaceName, create)
	if err != nil {
		return err
	}
	z.WantRuntime = wantRuntime

	switch cmd {
	case "up":
		z.Approve = slices.Contains(args, "--approve")
		if i := slices.Index(args, "--max-input"); i >= 0 {
			mib, _ := strconv.Atoi(args[i+1])
			z.MaxInput = int64(mib) << 20
		}
		if _, err = z.Up(os.Stdout); err == nil {
			fmt.Println("next: zero opencode")
		}
	case "opencode":
		if slices.Contains(args, "--web") {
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
	case "down":
		err = z.Pause(os.Stdout)
	case "rm":
		if err = z.Rm(os.Stdout, slices.Contains(args, "-y")); err == nil {
			ws := z.Workspace
			fmt.Printf("workspace %s is kept; to delete it: zero workspace rm %s\n", ws, ws)
		}
	}
	return err
}

// rawVerbs take their arguments unparsed: a -w before their first word is
// the root's flag, not theirs.
var rawVerbs = []string{"run", "copilot", "claude"}

// workspaceFlag takes -w NAME, -w=NAME, --workspace NAME or --workspace=NAME
// out of args when it comes before the first word that is not a flag (for
// run, that is the prompt). It reports the name and the args without it.
func workspaceFlag(cmd string, args []string) (string, []string, bool) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-w" || a == "--workspace":
			if i+1 < len(args) {
				return args[i+1], slices.Delete(slices.Clone(args), i, i+2), true
			}
			return "", args, true
		case strings.HasPrefix(a, "-w="):
			return strings.TrimPrefix(a, "-w="), slices.Delete(slices.Clone(args), i, i+1), true
		case strings.HasPrefix(a, "--workspace="):
			return strings.TrimPrefix(a, "--workspace="), slices.Delete(slices.Clone(args), i, i+1), true
		case cmd == "run" && !strings.HasPrefix(a, "-"):
			// the prompt starts here: a -w after it is prompt text
			return "", args, false
		}
	}
	return "", args, false
}

// apiCommands run through zero-cp's socket: the CLI asks, the API answers.
var apiCommands = []string{"up", "down", "rm"}

// agentCommands need the sandbox up before they run their tool. They make it
// up through the API, never in process: a first run and a widened policy are
// asked the same way as zero up (default No).
var agentCommands = []string{"opencode", "web", "vscode", "copilot", "claude", "run"}

// apiUpFirst is up through the API for an agent command. The flags of up
// (--approve, --max-input) are the agent command's own; the workspace is the one
// the command acts on (-w, or the one here).
func apiUpFirst(args []string, runtime string) error {
	return apiDispatch("up", args, runtime)
}

// apiDispatch is the CLI side of an operation (ADR 0096). The API never asks:
// a question of the operation (first run, widened policy) is asked here, and
// without a terminal it is No unless --approve was given.
func apiDispatch(cmd string, args []string, runtime string) error {
	name, err := zero.ResolveWorkspace(workspaceName, cmd == "up")
	if err != nil {
		return err
	}
	var body any
	if cmd == "up" {
		// the team config is pulled before the sandbox is brought up (ADR 0089, point 6)
		if err := zero.SyncTeamConfig(os.Stderr); err != nil {
			return err
		}
		req, err := upRequest(args, runtime)
		if err != nil {
			return err
		}
		// the image is made here, as this user: the server cannot sudo to the
		// gateway user (zero-cp runs with NoNewPrivileges)
		// An unapproved image is not made here: the server asks first, and the
		// image is made after the yes (ADR 0096).
		if req.ImageRef, err = zero.PrepareImage(name); err != nil {
			if !zero.IsQuestion(err) {
				return err
			}
			req.ImageRef = ""
		}
		body = req
	}
	// the question of the operation is asked here, once: -y answers rm yes (as
	// --approve answers up), and without a terminal the answer is No
	ask := func(op zero.Operation) bool {
		if op.Result != nil && op.Result.Kind == "rm" {
			return answerRm(os.Stdin, os.Stderr, op, slices.Contains(args, "-y"))
		}
		return askQuestion(os.Stdin, os.Stderr, op, slices.Contains(args, "--approve"))
	}
	out, err := zero.Action(cmd, name, body, ask, func(line string) { fmt.Fprintln(os.Stderr, line) })
	if err != nil {
		return err
	}
	switch cmd {
	case "up":
		fmt.Println("next: zero " + upNext(name))
	case "rm":
		fmt.Printf("workspace %s is kept; to delete it: zero workspace rm %s\n", name, name)
	}
	if out != "" && cmd != "up" {
		fmt.Println(out)
	}
	return nil
}

// upNext is the hint after up. It names the workspace when the command was
// given -w or the directory is not the workspace's own (item 9): then the
// bare "zero opencode" would pick another workspace or none.
func upNext(name string) string {
	if workspaceName != "" || !zero.InWorkspaceDir(name) {
		return "opencode -w " + name
	}
	return "opencode"
}

// upRequest reads the up flags: --approve and --max-input MiB; runtime is the
// backend flag, already taken out of args (execute).
func upRequest(args []string, runtime string) (zero.UpRequest, error) {
	req := zero.UpRequest{Runtime: runtime, Approve: slices.Contains(args, "--approve")}
	if i := slices.Index(args, "--max-input"); i >= 0 {
		if i+1 >= len(args) {
			return req, usageError("zero up: --max-input needs MiB")
		}
		mib, err := strconv.Atoi(args[i+1])
		if err != nil || mib < 0 {
			return req, usageError("zero up: --max-input needs a number of MiB, got " + args[i+1])
		}
		req.MaxInputMiB = int64(mib)
	}
	return req, nil
}

// askQuestion asks the user the question of an operation and returns the
// answer: a first run shows the policy, a widened stop the lines that widen.
// Only y or yes is a yes. --approve answers yes to both; without a terminal
// the answer is No.
func askQuestion(in *os.File, out io.Writer, op zero.Operation, approve bool) bool {
	return answerQuestion(core.IsTerminal(in), in, out, op, approve)
}

// answerRm asks the rm question: the unpushed work, then y or n. -y answers
// yes; without a terminal the answer is No.
func answerRm(in *os.File, out io.Writer, op zero.Operation, yes bool) bool {
	return answerRmIn(core.IsTerminal(in), in, out, op, yes)
}

// answerRmIn is answerRm with the terminal given.
func answerRmIn(tty bool, in io.Reader, out io.Writer, op zero.Operation, yes bool) bool {
	if op.Result == nil {
		return false
	}
	if yes {
		return true
	}
	if !tty {
		return false
	}
	for _, l := range op.Result.Lines {
		fmt.Fprintln(out, l)
	}
	fmt.Fprint(out, "remove the sandbox? [y/N] ")
	ans, _ := bufio.NewReader(in).ReadString('\n')
	t := strings.ToLower(strings.TrimSpace(ans))
	return t == "y" || t == "yes"
}

// questionKind names the question for the no-terminal message.
func questionKind(op zero.Operation) string {
	if op.Result.Kind == "first_run" {
		return "the first run's policy"
	}
	return "the policy widening"
}

// answerQuestion is askQuestion with the terminal given: tty says whether the
// answer can be read from in at all.
func answerQuestion(tty bool, in io.Reader, out io.Writer, op zero.Operation, approve bool) bool {
	if op.Result == nil {
		return false
	}
	switch {
	case approve:
		return true
	case !tty:
		// No terminal: the answer is No (the default), and the way to say yes is named.
		fmt.Fprintf(out, "%s needs an answer and this run has no terminal; to accept, run again with --approve\n", questionKind(op))
		return false
	}
	if op.Result.Kind == "first_run" {
		fmt.Fprintln(out, "first run: zero proposes this policy for the workspace:")
	} else {
		fmt.Fprintln(out, "policy widens:")
	}
	for _, l := range op.Result.Lines {
		fmt.Fprintln(out, "  "+l)
	}
	fmt.Fprint(out, "approve? [y/N] ")
	ans, _ := bufio.NewReader(in).ReadString('\n')
	t := strings.ToLower(strings.TrimSpace(ans))
	return t == "y" || t == "yes"
}

// readDispatch is logs: it reads through zero-cp and needs only the workspace
// name (-w, or the one here), not a sandbox opened in this process.
func readDispatch(cmd string, args []string) error {
	name := workspaceName
	if name == "" {
		return errors.New("name the workspace: zero -w NAME " + cmd)
	}
	return zero.Logs(os.Stdout, name, slices.Contains(args, "-f"))
}

// workspaceDispatch is `zero workspace SUB ...`: the workspace is the verb's first argument,
// and the -o flag is taken out of the arguments the verb reads.
func workspaceDispatch(args []string) error {
	if len(args) == 0 {
		return usageError("zero workspace: name a verb: ls, create, inspect, add, drop, rename, rm; see: zero workspace --help")
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "ls":
		return zero.WorkspaceList(os.Stdout, outputOf(rest))
	case "inspect":
		return zero.InspectOut(os.Stdout, rest[0], outputOf(rest[1:]))
	}
	return zero.Workspace(os.Stdout, args)
}

// outputOf is the value of -o or --output in args ("" when not given); the
// flag is validated before the command runs.
func outputOf(args []string) string {
	for i, a := range args {
		if a == "--output" && i+1 < len(args) {
			return args[i+1]
		}
		if v, ok := strings.CutPrefix(a, "--output="); ok {
			return v
		}
	}
	return ""
}

// skillsCommand is zero skills: skill folders pulled to the host (ADR 0105).
//
//	zero skills pull litellm --endpoint URL [--insecure-storage]
func skillsCommand() *cobra.Command {
	skills := &cobra.Command{Use: "skills", Short: "pull skills from a LiteLLM Skills Hub to the host", Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			c.Help()
			return usageError("usage: zero skills pull litellm --endpoint URL")
		}}
	pull := &cobra.Command{Use: "pull litellm", Short: "download the skills your LiteLLM sign-in may see", Args: cobra.ExactArgs(1),
		ValidArgs: []string{"litellm"},
		RunE: func(c *cobra.Command, a []string) error {
			if a[0] != "litellm" {
				return usageError(fmt.Sprintf("zero skills pull: unknown %q; litellm is the skill hub zero pulls from", a[0]))
			}
			endpoint, _ := c.Flags().GetString("endpoint")
			insecure, _ := c.Flags().GetBool("insecure-storage")
			return zero.PullLiteLLMSkills(os.Stdout, zero.LiteLLMLogin{Endpoint: endpoint, Insecure: insecure})
		}}
	pull.Flags().String("endpoint", "", "LiteLLM endpoint, https://… (the one you signed in to)")
	pull.Flags().Bool("insecure-storage", false, "read the LiteLLM sign-in from the 0600 file, not the OS keyring")
	skills.AddCommand(pull)
	return skills
}

// authCommand is zero auth: the sign-in to a forge host (ADR 0097). The
// provider word is optional: gitlab is the only forge zero has.
func authCommand() *cobra.Command {
	auth := &cobra.Command{Use: "auth", Short: "sign in to a forge host: login, status, logout", Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			c.Help()
			return usageError("usage: zero auth login|status|logout [gitlab] [--hostname HOST]")
		}}
	auth.AddCommand(&cobra.Command{Use: "token", Short: "print a fresh GitLab MCP access token (for mcp_tokens)", Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			host, _ := c.Flags().GetString("hostname")
			return zero.GitLabMCPToken(os.Stdout, host)
		}})
	auth.Commands()[len(auth.Commands())-1].Flags().String("hostname", "", "GitLab host (default gitlab.com)")
	for _, verb := range []string{"login", "status", "logout"} {
		verb := verb
		sub := &cobra.Command{Use: verb + " [gitlab|litellm]", Short: authShort[verb], Args: cobra.MaximumNArgs(1),
			ValidArgs: []string{"gitlab", "litellm"},
			RunE: func(c *cobra.Command, a []string) error {
				if len(a) == 1 && a[0] == "litellm" {
					endpoint, _ := c.Flags().GetString("endpoint")
					insecure, _ := c.Flags().GetBool("insecure-storage")
					tokenFile, _ := c.Flags().GetString("token-file")
					if tokenFile != "" && verb != "login" {
						return usageError("--token-file is for zero auth login litellm only")
					}
					return zero.LoginVerb(os.Stdout, verb, zero.LiteLLMLogin{Endpoint: endpoint, Insecure: insecure, TokenFile: tokenFile}, c.Flags().Lookup("output").Value.String())
				}
				if len(a) == 1 && a[0] == "gitlab" {
					host, _ := c.Flags().GetString("hostname")
					format, _ := c.Flags().GetString("output")
					if format != "" && format != "json" && format != "yaml" {
						return usageError(fmt.Sprintf("zero auth %s: -o takes json or yaml, got %q", verb, format))
					}
					if format != "" && verb != "status" {
						return usageError("-o is for zero auth status only")
					}
					return zero.AuthGitLab(os.Stdout, verb, host, format)
				}
				if len(a) == 1 && a[0] != "gitlab" {
					return usageError(fmt.Sprintf("zero auth %s: unknown provider %q; gitlab and litellm are the forges and proxies zero signs in to", verb, a[0]))
				}
				host, _ := c.Flags().GetString("hostname")
				format, _ := c.Flags().GetString("output")
				if format != "" && format != "json" && format != "yaml" {
					return usageError(fmt.Sprintf("zero auth %s: -o takes json or yaml, got %q", verb, format))
				}
				if format != "" && verb != "status" {
					return usageError("-o is for zero auth status only")
				}
				return zero.Auth(os.Stdout, verb, host, format)
			}}
		sub.Flags().String("hostname", "", "GitLab host (default gitlab.com)")
		sub.Flags().String("endpoint", "", "LiteLLM endpoint, https://… (litellm only)")
		sub.Flags().Bool("insecure-storage", false, "keep the LiteLLM token in a 0600 file, not the OS keyring (litellm only)")
		sub.Flags().String("token-file", "", "read a LiteLLM token from this 0600 file you keep (litellm login only)")
		sub.Flags().StringP("output", "o", "", "status as json or yaml")
		sub.RegisterFlagCompletionFunc("output", func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
			return []string{"json", "yaml"}, cobra.ShellCompDirectiveNoFileComp
		})
		auth.AddCommand(sub)
	}
	return auth
}

var authShort = map[string]string{
	"login":  "sign in to GitLab (glab, token in the OS keyring) or LiteLLM (zero's PKCE, keyring)",
	"status": "signed in to GitLab? -o json|yaml for scripts",
	"logout": "remove the stored GitLab or LiteLLM sign-in",
}
