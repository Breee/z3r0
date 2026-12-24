package zero

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/forge/gitlab"
	"github.com/Breee/z3r0/internal/gate"
)

// MROpts are the flags of zero mr.
type MROpts struct {
	Title, Source, Target string
}

// MR opens a merge request on the workspace's project with a short-lived token
// that holds only create_merge_request. The agent never receives that token;
// it is revoked when the request is done (#189). The workspace must grant
// gitlab.mr.create.
func (s *Sandbox) MR(out io.Writer, o MROpts) error {
	if !slices.Contains(s.Caps, core.CapMRCreate) {
		return fmt.Errorf("workspace %s does not grant %s: add it to its policy first", s.Name, core.CapMRCreate)
	}
	if o.Source == "" || o.Target == "" || strings.TrimSpace(o.Title) == "" {
		return fmt.Errorf("zero mr needs --title, --source and --target")
	}
	f, paths := s.forge(), s.forgePaths()
	if f == nil || len(paths) == 0 {
		return fmt.Errorf("workspace %s has no GitLab project to open a merge request on", s.Name)
	}
	if len(paths) > 1 {
		return fmt.Errorf("workspace %s has %d projects: zero mr needs one; use a workspace with one repository", s.Name, len(paths))
	}
	name, err := s.beginMint()
	if err != nil {
		return err
	}
	// the forge.minting marker stays until the token is revoked: a crash in
	// between is cleaned up by revokeUnrecorded
	tok, id, err := f.Mint(name, paths, gitlab.CreateMRPermissions)
	if err != nil {
		os.Remove(s.path("forge.minting"))
		return fmt.Errorf("%s: %w", f.Name(), err)
	}
	defer func() {
		f.Revoke(id, name)
		os.Remove(s.path("forge.minting"))
	}()
	title := gate.MRTitle(o.Title, slices.Contains(s.Caps, core.CapCIRun))
	web, err := gitlab.CreateMR("https://"+f.Host()+"/api/v4", tok, paths[0], o.Source, o.Target, title)
	if err != nil {
		return err
	}
	fmt.Fprintln(out, web)
	return nil
}
