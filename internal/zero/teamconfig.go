package zero

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/forge/gitlab"
	"github.com/Breee/z3r0/internal/policy"
	"github.com/Breee/z3r0/internal/teamconfig"
	"github.com/Breee/z3r0/internal/workspace"
)

// ConfigSet changes one list of a workspace's policy in the team config and
// opens a merge request for it (ADR 0089). The key is "capabilities" or
// "network.allow". Values replace the list; an empty value list clears it.
func ConfigSet(out io.Writer, ws, key string, values []string) error {
	if err := workspace.ValidName(ws); err != nil {
		return err
	}
	path, err := policyPath(key)
	if err != nil {
		return err
	}
	if err := checkValues(key, values); err != nil {
		return err
	}
	// A machine-local workspace is written at once, with no merge request
	// (#404 design): its file is on this machine only.
	if file, at, local := configTarget(ws); local {
		if err := teamconfig.SetList(file, append(slices.Clone(at), path...), values); err != nil {
			return err
		}
		fmt.Fprintf(out, "set %s of workspace %s (machine-local, %s); takes effect at the next zero up\n", key, ws, file)
		return nil
	}
	remote, err := core.Sh("git", "-C", teamconfig.Dir(), "remote", "get-url", "origin")
	if err != nil {
		return fmt.Errorf("the team config %s has no origin; add a GitLab remote first: git -C %s remote add origin <url>", teamconfig.Dir(), teamconfig.Dir())
	}
	host, _, ok := gitlab.ParseRemote(remote)
	if !ok {
		return fmt.Errorf("the origin of %s is not a repo URL zero can read; zero supports GitLab only (ADR 0089)", teamconfig.Dir())
	}
	forge := gitlab.Forge{HostName: host}
	if err := forge.LoggedIn(); err != nil {
		return fmt.Errorf("%w; the merge request needs a login to %s", err, host)
	}
	file, at, _ := configTarget(ws)
	branch := teamconfig.Branch(teamconfig.User(), time.Now())
	title := fmt.Sprintf("zero: set %s of workspace %s", key, ws)
	url, err := teamconfig.Run(teamconfig.Change{
		Dir:    teamconfig.Dir(),
		Branch: branch,
		Title:  title,
		Edit: func() error {
			return teamconfig.SetList(file, append(slices.Clone(at), path...), values)
		},
		Validate: func() error {
			_, err := workspace.Load()
			return err
		},
		OpenMR: func(b, t, body string) (string, error) {
			return forge.OpenMR(teamconfig.Dir(), b, t, body)
		},
	})
	if url != "" {
		fmt.Fprintf(out, "merge request: %s\nnot live for the team until it is merged.\n", url)
	}
	return err
}

// SyncTeamConfig pulls the team config before zero up (ADR 0089, point 6).
// A warning goes to out; a rebase in progress or a conflict is returned.
func SyncTeamConfig(out io.Writer) error {
	warn, err := teamconfig.Sync(teamconfig.Dir())
	if warn != "" {
		fmt.Fprintf(out, "zero: warning: %s\n", warn)
	}
	return err
}

// policyPath maps a config key to its path under policy:.
func policyPath(key string) ([]string, error) {
	switch key {
	case "capabilities":
		return []string{"capabilities"}, nil
	case "network.allow":
		return []string{"network", "allow"}, nil
	}
	return nil, fmt.Errorf("zero config set: unknown key %q; one of: capabilities, network.allow", key)
}

// checkValues refuses a capability zero does not know, before anything changes.
func checkValues(key string, values []string) error {
	if key != "capabilities" {
		return nil
	}
	for _, v := range values {
		if _, ok := policy.CapText[v]; !ok {
			return fmt.Errorf("zero config set: unknown capability %q; one of: %s", v, strings.Join(capNames(), ", "))
		}
	}
	return nil
}

// capNames lists the capabilities zero knows, sorted.
func capNames() []string {
	names := make([]string, 0, len(policy.CapText))
	for n := range policy.CapText {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

// configTarget is the file a workspace's policy is edited in, and the key
// path inside it. A workspace in its own drop-in file is the file's top level.
// A machine-local workspace (local.yaml) is edited there. Otherwise it is a team
// workspace: its change goes to the team config as a merge request.
func configTarget(ws string) (file string, at []string, local bool) {
	file, dropin := workspace.FileOf(ws)
	if dropin {
		return file, []string{"policy"}, false
	}
	if workspace.IsLocalFile(ws) {
		return workspace.LocalPath(), []string{"workspaces", ws, "policy"}, true
	}
	return workspace.Path(), []string{"workspaces", ws, "policy"}, false
}
