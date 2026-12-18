package zero

import (
	"fmt"
	"os"

	"github.com/Breee/z3r0/internal/core"
)

// Switch remembers the workspace for the current directory. The no-name form
// asks the same question as a command that finds several workspaces there.
func Switch(in, out *os.File, args []string) error {
	if len(args) > 1 {
		return fmt.Errorf("usage: zero switch [NAME]")
	}
	c, err := loadConfig()
	if err != nil {
		return err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	if p, err := core.RealPath(cwd); err == nil {
		cwd = p
	}
	dir := gitTop()
	if dir == "" {
		dir = cwd
	}
	if len(c.At(dir)) == 0 {
		return fmt.Errorf("this directory is in no workspace; use zero -c NAME …")
	}
	name := ""
	if len(args) == 1 {
		name = args[0]
	} else {
		if !core.IsTerminal(in) || !core.IsTerminal(out) {
			return fmt.Errorf("zero switch without a name needs a terminal (zero switch NAME; zero ls lists them)")
		}
		if name, err = chooseWorkspace(c, dir); err != nil {
			return err
		}
	}
	if name, err = rememberChoice(c, dir, name); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "workspace: %s (switch)\n", name)
	return nil
}
