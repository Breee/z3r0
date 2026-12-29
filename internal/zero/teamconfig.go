package zero

import (
	"fmt"
	"io"

	"github.com/Breee/z3r0/internal/teamconfig"
)

// SyncTeamConfig pulls the team config before zero up (ADR 0089, point 6).
// A warning goes to out; a rebase in progress or a conflict is returned.
func SyncTeamConfig(out io.Writer) error {
	warn, err := teamconfig.Sync(teamconfig.Dir())
	if warn != "" {
		fmt.Fprintf(out, "zero: warning: %s\n", warn)
	}
	return err
}
