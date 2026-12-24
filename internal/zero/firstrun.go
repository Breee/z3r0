package zero

import (
	"errors"
	"fmt"
	"os"
	"slices"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/policy"

	"charm.land/huh/v2"
)

// firstRun guides a new workspace whose directories have no policy file:
// hosts, permissions, then the file. It asks only at a terminal; the answer
// yes approves the workspace policy shown, and nothing beyond it (ADR 0058).
func (s *Sandbox) firstRun() error {
	if s.Approve || !core.IsTerminal(os.Stdin) || !core.IsTerminal(os.Stderr) {
		return nil
	}
	needed, found, names := policy.FirstRunPlan(s.repos(), s.workspacePolicy())
	if !needed {
		return nil
	}
	chosen := slices.Clone(names)
	caps := slices.Clone(policy.DefaultCaps)
	// The height is set by hand: without it huh hides options (caveat C63).
	var groups []*huh.Group
	if len(names) > 0 {
		var opts []huh.Option[string]
		for _, p := range policy.Presets {
			if slices.Contains(names, p.Name) {
				opts = append(opts, huh.NewOption(policy.PresetLabel(p), p.Name).Selected(true))
			}
		}
		groups = append(groups, huh.NewGroup(huh.NewMultiSelect[string]().
			Title(policy.HostsTitle).Description(policy.HostsText).
			Options(opts...).Height(2*len(opts)+5).Value(&chosen)))
	}
	var opts []huh.Option[string]
	for _, c := range policy.DefaultCaps {
		opts = append(opts, huh.NewOption(policy.CapLabel(c), c).Selected(true))
	}
	for _, c := range policy.OptionalCaps {
		opts = append(opts, huh.NewOption(policy.CapLabel(c), c))
	}
	groups = append(groups, huh.NewGroup(huh.NewMultiSelect[string]().
		Title(policy.CapsTitle).Description(policy.CapsText).
		Options(opts...).Height(2*len(opts)+4).Value(&caps).Validate(policy.CheckChosenCaps)))
	fmt.Fprintf(os.Stderr, "first run: zero asks what the agent may read and do in workspace %s (the answers are saved in its policy: block in the workspace config)\n", s.Workspace)
	if err := huh.NewForm(groups...).WithOutput(os.Stderr).Run(); err != nil {
		return firstRunEnd(err)
	}
	shown := policy.FirstRunPolicy(found, chosen, caps)
	fmt.Fprintf(os.Stderr, "\nworkspace %s, policy:\n%s", s.Workspace, policy.Render(shown))
	ok := true
	if err := huh.NewForm(huh.NewGroup(huh.NewConfirm().
		Title("Write and use these rules?").
		Description("Enter: yes. No: nothing is written; zero uses the safe default: read, commit and push only to its own branch.").
		Value(&ok))).WithOutput(os.Stderr).Run(); err != nil {
		return firstRunEnd(err)
	}
	if !ok {
		return nil
	}
	if err := policy.WriteFirstRun(s.Workspace, shown); err != nil {
		return err
	}
	s.shown = shown
	return nil
}

// firstRunEnd: leaving the questions (esc, ctrl+c) stops the command.
func firstRunEnd(err error) error {
	if errors.Is(err, huh.ErrUserAborted) {
		return errors.New("stopped; nothing written")
	}
	return err
}
