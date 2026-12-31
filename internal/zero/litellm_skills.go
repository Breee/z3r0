package zero

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/Breee/z3r0/internal/guidance/litellmskills"
	"github.com/Breee/z3r0/internal/model/litellmauth"
)

// fetchLiteLLMSkills downloads the skills the workspace's LiteLLM sign-in may
// see into the sandbox's own state folder, at every up (ADR 0105). All granted
// skills are used: there is no config. A workspace without litellm or without a
// sign-in gets none and is otherwise unchanged. Any error refuses the up: the
// download replaces the old copy only when every skill passed the checks, and
// nothing is copied into the sandbox before this returns.
func (s *Sandbox) fetchLiteLLMSkills() error {
	s.litellmSkills = nil
	if s.LiteLLM == "" || s.State == "" {
		return nil
	}
	l := LiteLLMLogin{Endpoint: s.LiteLLM}
	if l.Status() != nil {
		return nil // no sign-in for this endpoint: no LiteLLM skills
	}
	c, err := l.client()
	if err != nil {
		return err
	}
	r := &litellmauth.Refresher{C: c, Storage: l.storage(), Dir: litellmDir()}
	dir := s.path(litellmSkillsDir)
	names, err := litellmskills.Pull(context.Background(), r, dir)
	if errors.Is(err, litellmskills.ErrNoSkillHub) {
		// Skills are extra, not required: an older LiteLLM has none. Stale
		// copies go, so nothing from an earlier up stays in the sandbox.
		fmt.Fprintf(os.Stderr, "warning: %s; zero up continues without LiteLLM skills (upgrade LiteLLM to get them)\n", err)
		return os.RemoveAll(dir)
	}
	if err != nil {
		return fmt.Errorf("LiteLLM skills of %s were not fetched, so the sandbox is unchanged: %w; fix: sign in again (zero auth login litellm --endpoint %s), or ask the admin to check the skill", c.Base, err, c.Base)
	}
	local := map[string]string{}
	for _, p := range s.Skills {
		local[filepath.Base(p)] = p
	}
	for _, n := range names {
		if p, ok := local[n]; ok {
			return fmt.Errorf("skill %q is both a LiteLLM skill and a local skills: entry (%s); rename one: remove %s from skills: in the workspace, or ask the admin to rename the LiteLLM skill", n, p, p)
		}
		s.litellmSkills = append(s.litellmSkills, filepath.Join(dir, n))
	}
	return nil
}

// litellmSkillsDir is the folder under the sandbox's state dir that holds the
// fetched LiteLLM skills.
const litellmSkillsDir = "litellm-skills"

// allSkills are the skill folders copied into the sandbox: the workspace's
// local skills and the skills fetched from LiteLLM at this up.
func (s *Sandbox) allSkills() []string {
	return append(slices.Clone(s.Skills), s.litellmSkills...)
}
