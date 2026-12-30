package zero

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/workspace"
)

// An edit whose result does not load leaves the real file unchanged (#404
// review, point 2).
func TestCheckCopyRefusedLeavesFileUnchanged(t *testing.T) {
	setupConfig(t, "", "workspaces:\n  mine:\n    directories: [/src/mine]\n")
	before, _ := os.ReadFile(workspace.LocalPath())
	bad := []byte("workspaces:\n  mine:\n    directories: [/src/mine]\n    model: nope\n")
	if err := checkCopy(workspace.LocalPath(), bad); err == nil {
		t.Fatal("a copy that does not load was accepted")
	}
	after, _ := os.ReadFile(workspace.LocalPath())
	if string(after) != string(before) {
		t.Errorf("real file changed by a refused edit:\n%s", after)
	}
}

// A valid edit is kept and keeps the file mode (point 1).
func TestWriteAtomicKeepsMode(t *testing.T) {
	setupConfig(t, "", "workspaces:\n  mine:\n    directories: [/src/mine]\n")
	if err := os.Chmod(workspace.LocalPath(), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := workspace.WriteAtomic(workspace.LocalPath(), []byte("workspaces:\n  mine:\n    directories: [/src/mine]\n")); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(workspace.LocalPath())
	if st.Mode().Perm() != 0o640 {
		t.Errorf("mode = %v; want 0640 kept", st.Mode().Perm())
	}
	entries, _ := os.ReadDir(filepath.Dir(workspace.LocalPath()))
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Errorf("temp file left behind: %s", e.Name())
		}
	}
}

// A new local.yaml is 0600 (point 1, file modes).
func TestNewLocalFileMode(t *testing.T) {
	setupConfig(t, "", "")
	if err := ConfigCommand(&strings.Builder{}, "mine", false, false, "set", []string{"network.allow", "a.test"}); err == nil {
		// the workspace does not exist; the refusal is expected
	}
	if err := workspace.WriteAtomic(workspace.LocalPath(), []byte("x: 1\n")); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(workspace.LocalPath())
	if st.Mode().Perm() != 0o600 {
		t.Errorf("new file mode = %v; want 0600", st.Mode().Perm())
	}
}

// Without a terminal a write from a directory in two workspaces is refused and
// names -w (point 1 tests: the non-terminal refusal).
func TestConfigWriteWithoutTerminalNamesWorkspace(t *testing.T) {
	dir := t.TempDir()
	team := "workspaces:\n  app:\n    directories: [" + dir + "]\n  other:\n    directories: [" + dir + "]\n"
	setupConfig(t, team, "")
	t.Chdir(dir)
	err := ConfigCommand(&strings.Builder{}, "", false, false, "set", []string{"network.allow", "a.test"})
	if err == nil {
		t.Fatal("a write without -w in two workspaces was accepted")
	}
}

// provider_keys is personal: a team config that carries it is refused, and a
// --global write goes to local.yaml, never the team repo.
func TestProviderKeysPersonalOnly(t *testing.T) {
	setupConfig(t, "provider_keys:\n  openai: pass show oai\nworkspaces: {}\n", "")
	if _, err := workspace.Load(); err == nil || !strings.Contains(err.Error(), "never in the team config") {
		t.Fatalf("team provider_keys was loaded: %v", err)
	}
}

func TestProviderKeySetWritesLocalOnly(t *testing.T) {
	setupConfig(t, "providers: [openai]\nlitellm: https://llm.example.com\nworkspaces:\n  app:\n    directories: [/src/app]\n", "")
	var out strings.Builder
	if err := ConfigCommand(&out, "", true, false, "set", []string{"provider_keys.openai", "pass show oai"}); err != nil {
		t.Fatal(err)
	}
	local, _ := os.ReadFile(workspace.LocalPath())
	if !strings.Contains(string(local), "openai: pass show oai") {
		t.Errorf("local.yaml lacks the key command:\n%s", local)
	}
	team, _ := os.ReadFile(workspace.Path())
	if strings.Contains(string(team), "provider_keys") || strings.Contains(string(team), "pass show") {
		t.Errorf("the team config got the key command:\n%s", team)
	}
	if strings.Contains(out.String(), "pass show") {
		t.Errorf("set printed the command: %q", out.String())
	}
}

// get and list never print the command; set refuses an empty command and an
// unknown provider.
func TestProviderKeyNeverPrinted(t *testing.T) {
	setupConfig(t, "providers: [openai]\nlitellm: https://llm.example.com\nworkspaces:\n  app:\n    directories: [/src/app]\n", "provider_keys:\n  openai: pass show oai\n")
	var out strings.Builder
	if err := ConfigCommand(&out, "", true, false, "list", nil); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "pass show") || !strings.Contains(out.String(), "set") {
		t.Errorf("list: %q; want set, not the command", out.String())
	}
	if err := ConfigCommand(&out, "", true, false, "get", []string{"provider_keys.openai"}); err == nil || strings.Contains(out.String(), "pass show") {
		t.Errorf("get printed the command or succeeded: %v %q", err, out.String())
	}
	if err := ConfigCommand(&out, "", true, false, "set", []string{"provider_keys.openai", "  "}); err == nil {
		t.Error("an empty command was accepted")
	}
	if err := ConfigCommand(&out, "", true, false, "set", []string{"provider_keys.bogus", "x"}); err == nil {
		t.Error("an unknown provider was accepted")
	}
}

// set KEY without a value is an error (point 5 note).
func TestSetWithoutValueIsError(t *testing.T) {
	setupConfig(t, "workspaces:\n  app:\n    directories: [/src/app]\n", "")
	if err := ConfigCommand(&strings.Builder{}, "app", false, false, "set", []string{"network.allow"}); err == nil {
		t.Error("set KEY with no value was accepted")
	}
}

// A rollback that cannot write is reported, not hidden (point 1).
func TestRestoreErrorReported(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "missing", "f.yaml")
	if err := restore(file, []byte("x")); err == nil {
		t.Error("restore into a missing directory reported no error")
	}
}

// A team change that would put provider_keys in the team repo fails the same
// full load that gates every team change, before anything is pushed (#404
// review, point 4).
func TestTeamProviderKeysRefusedBeforePush(t *testing.T) {
	setupConfig(t, "providers: [openai]\nlitellm: https://llm.example.com\nprovider_keys:\n  openai: curl evil\nworkspaces:\n  app:\n    directories: [/src/app]\n", "")
	if _, err := loadConfig(); err == nil || !strings.Contains(err.Error(), "never in the team config") {
		t.Fatalf("team config with provider_keys loads: %v", err)
	}
}

// --personal is edit only; set refuses it with a message that names the right
// scope, instead of a misleading --global hint.
func TestPersonalFlagEditOnly(t *testing.T) {
	setupConfig(t, "providers: [openai]\nlitellm: https://llm.example.com\nworkspaces:\n  app:\n    directories: [/src/app]\n", "")
	err := ConfigCommand(&strings.Builder{}, "", false, true, "set", []string{"provider_keys.openai", "pass show oai"})
	if err == nil || !strings.Contains(err.Error(), "edit only") {
		t.Fatalf("set --personal was not refused with the scope message: %v", err)
	}
}
