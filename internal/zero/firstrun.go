package zero

import (
	"strings"

	"github.com/Breee/z3r0/internal/ops"
	"github.com/Breee/z3r0/internal/policy"
)

// firstRunAsk is the first run of a workspace whose policy block is empty
// (ADR 0058, ADR 0096). The server never prompts: the policy the client sent
// (or the default proposal) is shown, and the operation stops until the user
// answers. A yes writes exactly that policy; no writes nothing and the run
// stops. Approve (--approve) answers yes without the question, as the CLI
// asked for it.
func (s *Sandbox) firstRunAsk(sent *PolicyOf, ask func(string, []string) bool) error {
	needed, found, names := policy.FirstRunPlan(s.repos(), s.workspacePolicy())
	if !needed {
		return nil
	}
	var shown *policy.Policy
	if sent != nil {
		// the server writes only what it offered (#473): unknown permissions
		// and hosts outside the package sources are refused before anything
		// is shown or written
		if err := policy.CheckSentFirstRun(sent.Capabilities, sent.Allow); err != nil {
			return err
		}
		shown = &policy.Policy{Capabilities: append([]string(nil), sent.Capabilities...)}
		shown.Network.Allow = append([]string(nil), sent.Allow...)
	} else {
		shown = policy.FirstRunPolicy(found, names, policy.DefaultCaps)
	}
	if err := policy.CheckChosenCaps(shown.Capabilities); err != nil {
		return err
	}
	if s.Approve {
		return s.writeFirstRun(shown)
	}
	lines := strings.Split(strings.TrimRight(string(policy.Render(shown)), "\n"), "\n")
	if !ask(ops.FirstRun, lines) {
		return errNotConfirmed
	}
	return s.writeFirstRun(shown)
}

// writeFirstRun saves the approved policy and makes this run use it.
func (s *Sandbox) writeFirstRun(p *policy.Policy) error {
	if err := policy.WriteFirstRun(s.Workspace, p); err != nil {
		return err
	}
	// The first-run yes is the approval of this policy: recording it here keeps
	// the next question's baseline equal to what the user answered (no double
	// question, ADR 0096).
	if err := s.saveApproved(p); err != nil {
		return err
	}
	s.Caps = append([]string(nil), p.Capabilities...)
	s.Allow = append([]string(nil), p.Network.Allow...)
	return nil
}
