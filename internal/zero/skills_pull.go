package zero

import (
	"context"
	"fmt"
	"io"
	"path/filepath"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/guidance/litellmskills"
	"github.com/Breee/z3r0/internal/model/litellmauth"
)

// SkillsDir is where the LiteLLM skills are pulled to, on the host (ADR 0105).
// A workspace names a folder in it under skills: (read-only in the sandbox).
func SkillsDir() string { return filepath.Join(core.StateRoot(), "skills", "litellm") }

// PullLiteLLMSkills downloads the skills the LiteLLM sign-in may see into
// SkillsDir and prints the folders. The sign-in is the one zero auth login
// litellm stored for endpoint (the same lookup as auth status and logout). No
// key is used: llm_api keys are refused by the skill hub (403).
func PullLiteLLMSkills(out io.Writer, l LiteLLMLogin) error {
	c, err := l.client()
	if err != nil {
		return err
	}
	if err := l.Status(); err != nil {
		return fmt.Errorf("zero skills pull litellm: %w", err)
	}
	r := &litellmauth.Refresher{C: c, Storage: l.storage(), Dir: litellmDir()}
	dir := SkillsDir()
	names, err := litellmskills.Pull(context.Background(), r, dir)
	if err != nil {
		return fmt.Errorf("zero skills pull litellm: %w", err)
	}
	if len(names) == 0 {
		fmt.Fprintf(out, "no skills for your sign-in at %s\n", c.Base)
		return nil
	}
	for _, n := range names {
		fmt.Fprintf(out, "skill %s: %s\n", n, filepath.Join(dir, n))
	}
	fmt.Fprintf(out, "%d skills in %s; name the folders under skills: in a workspace\n", len(names), dir)
	return nil
}
