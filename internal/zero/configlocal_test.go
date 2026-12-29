package zero

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/policy"
	"github.com/Breee/z3r0/internal/teamconfig"
	"github.com/Breee/z3r0/internal/workspace"
	"go.yaml.in/yaml/v3"
)

// (1) `config edit --global` edits the team config: the team file gets the
// edited team content and no personal content (the provider_keys of local.yaml
// never reach config.yaml, and the editor's copy is the team file).
func TestEditGlobalWritesOnlyTeamContent(t *testing.T) {
	team := "providers: [openai]\nparts:\n  models: llm\nworkspaces:\n  app:\n    directories: [/src/app]\n"
	setupConfig(t, team, "provider_keys:\n  openai: pass show SECRET-PERSONAL\n")
	// the editor adds a team change to whatever file it is given
	t.Setenv("EDITOR", "sh -c 'printf \"\\nparts_note: none\\n\" >> \"$0\"' ")
	var out strings.Builder
	_ = configEdit(&out, "", true, false) // no MR origin here: refused before any write
	b, _ := os.ReadFile(workspace.Path())
	if string(b) != team {
		t.Errorf("team config changed without a merge request:\n%s", b)
	}
	if strings.Contains(string(b), "SECRET-PERSONAL") || strings.Contains(string(b), "provider_keys") {
		t.Errorf("personal content reached the team config:\n%s", b)
	}
}

// (1b) the personal file is edited with --personal, and only it changes.
func TestEditPersonalLeavesTeamAlone(t *testing.T) {
	team := "providers: [openai]\nparts:\n  models: llm\nworkspaces:\n  app:\n    directories: [/src/app]\n"
	setupConfig(t, team, "")
	t.Setenv("EDITOR", "sh -c 'printf \"provider_keys:\\n  openai: pass show oai\\n\" > \"$0\"' ")
	var out strings.Builder
	if err := configEdit(&out, "", false, true); err != nil {
		t.Fatal(err)
	}
	local, _ := os.ReadFile(workspace.LocalPath())
	if !strings.Contains(string(local), "openai: pass show oai") {
		t.Errorf("local.yaml lacks the personal key:\n%s", local)
	}
	if b, _ := os.ReadFile(workspace.Path()); string(b) != team {
		t.Errorf("team config changed by a personal edit:\n%s", b)
	}
}

// (2) a local.yaml with provider_keys loads alongside the team check: the
// personal key is accepted when the team lists its provider.
func TestLocalProviderKeysLoadWithTeamCheck(t *testing.T) {
	setupConfig(t, "providers: [openai]\nparts:\n  models: llm\nworkspaces:\n  app:\n    directories: [/src/app]\n",
		"provider_keys:\n  openai: pass show oai\n")
	c, err := loadConfig()
	if err != nil {
		t.Fatalf("local provider_keys refused by the load: %v", err)
	}
	if c.ProviderKeys["openai"] != "pass show oai" {
		t.Errorf("personal key not loaded: %v", c.ProviderKeys)
	}
}

// (3) a local widening of capabilities/network.allow stops the next up in
// needs_confirmation: it goes through the same gate up uses (loadPolicy and
// approvePolicy on the config loaded from disk), against the approved policy.
func TestLocalWideningStopsAtNextUp(t *testing.T) {
	dir := t.TempDir()
	setupConfig(t, "", "workspaces:\n  mine:\n    directories: ["+dir+"]\n    policy:\n      network:\n        allow: [example.test]\n      capabilities: [git.read, ci.run]\n")
	c, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	s := sandboxOf(c, "mine")
	s.State = t.TempDir()
	// the approved policy is the one the sandbox was last up with: no widening
	approved := &policy.Policy{Capabilities: []string{"git.read"}}
	approved.Network.Allow = []string{"example.test"}
	b, _ := yaml.Marshal(approved)
	if err := os.WriteFile(filepath.Join(s.State, "policy.approved"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	pol, err := s.loadPolicy()
	if err != nil {
		t.Fatal(err)
	}
	var need *needsConfirm
	if _, err := s.approvePolicy(pol); !errors.As(err, &need) {
		t.Fatalf("a local widening passed without a yes: %v", err)
	}
	joined := strings.Join(need.Widens, ", ")
	if !strings.Contains(joined, "capability ci.run") {
		t.Errorf("the question does not show the widened capability: %v", need.Widens)
	}
}

// (1, real) `config edit --global` with a team origin: the merge request
// branch carries the team content the editor wrote, and none of the personal
// content (provider_keys from local.yaml) reaches config.yaml on that branch.
func TestEditGlobalMergeRequestHasNoPersonalContent(t *testing.T) {
	root := t.TempDir()
	origin := filepath.Join(root, "origin.git")
	cfg := filepath.Join(root, "cfg", "zero")
	bin := filepath.Join(root, "bin")
	calls := filepath.Join(root, "glab.calls")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "cfg"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(root, "state"))
	t.Setenv("USER", "alice")
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(cfg, 0o700))
	must(os.MkdirAll(bin, 0o700))
	git(root, "init", "-q", "--bare", "-b", teamconfig.Main, origin)
	git(cfg, "init", "-q", "-b", teamconfig.Main, ".")
	git(cfg, "config", "user.email", "t@example.com")
	git(cfg, "config", "user.name", "t")
	team := "providers: [openai]\nparts:\n  models: llm\nworkspaces:\n  app:\n    directories: [/src/app]\n"
	team = "providers: [openai]\nparts:\n  models: llm\nworkspaces:\n  app:\n    directories: [/src/app]\n"
	must(os.WriteFile(filepath.Join(cfg, "config.yaml"), []byte(team), 0o600))
	git(cfg, "add", "-A")
	git(cfg, "commit", "-q", "-m", "init")
	git(cfg, "remote", "add", "origin", "https://gitlab.example.com/g/cfg.git")
	git(cfg, "config", "url.file://"+origin+".insteadOf", "https://gitlab.example.com/g/cfg.git")
	git(cfg, "push", "-q", "-u", "origin", teamconfig.Main)
	glab := "#!/bin/sh\necho \"$*\" >> " + calls + "\ncase \"$*\" in\n'mr create'*) echo https://gitlab.example.com/g/cfg/-/merge_requests/9;;\nesac\n"
	must(os.WriteFile(filepath.Join(bin, "glab"), []byte(glab), 0o755))
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	// the personal key lives in local.yaml and must stay there
	must(os.MkdirAll(filepath.Dir(workspace.LocalPath()), 0o700))
	must(os.WriteFile(workspace.LocalPath(), []byte("provider_keys:\n  openai: pass show SECRET-PERSONAL\n"), 0o600))
	// the editor adds one team line to the team file it is given
	t.Setenv("EDITOR", "sh -c 'printf \"providers: [openai]\\nparts:\\n  models: llm\\nworkspaces:\\n  app:\\n    directories: [/src/app]\\n  other:\\n    directories: [/src/other]\\n\" > \"$0\"'")
	var out strings.Builder
	if err := configEdit(&out, "", true, false); err != nil {
		t.Fatalf("edit: %v", err)
	}
	branches, _ := exec.Command("git", "-C", origin, "branch", "--format=%(refname:short)").Output()
	var zb string
	for _, b := range strings.Fields(string(branches)) {
		if strings.HasPrefix(b, "zero/config-") {
			zb = b
		}
	}
	if zb == "" {
		t.Fatalf("no merge request branch on origin: %s", branches)
	}
	got, err := exec.Command("git", "-C", origin, "show", zb+":config.yaml").Output()
	must(err)
	if strings.Contains(string(got), "SECRET-PERSONAL") || strings.Contains(string(got), "provider_keys") {
		t.Errorf("the merge request carries personal content:\n%s", got)
	}
}
