package zero

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/agent/copilot"
	"github.com/Breee/z3r0/internal/core"
)

// copilotRT records the egress rules cleared and the credentials unbound; the
// errors are what the runtime answers for them.
type copilotRT struct {
	core.Runtime
	cleared   []string
	unbound   []string
	ruleErr   error
	unbindErr error
	// bound is what the runtime says about the host Copilot token; boundErr
	// is the failure of that question.
	bound    bool
	boundErr error
}

func (f *copilotRT) CredentialBound(string) (bool, error) { return f.bound, f.boundErr }

func (f *copilotRT) SetRule(_, rule string, spec map[string]any) error {
	if spec == nil {
		f.cleared = append(f.cleared, rule)
	}
	return f.ruleErr
}
func (f *copilotRT) DetachCredential(string, string) {}
func (f *copilotRT) Exists(string) bool              { return false }
func (f *copilotRT) UnbindCredential(id string) error {
	f.unbound = append(f.unbound, id)
	return f.unbindErr
}

// copilotSandbox is a sandbox with the given model settings, its state dir,
// and the markers a `zero copilot` run and an earlier up leave behind.
func copilotSandbox(t *testing.T, f *copilotRT, litellm string, models bool, markers ...string) *Sandbox {
	t.Helper()
	isolateHome(t)
	s := &Sandbox{Name: "zero-a", Workspace: "a", State: t.TempDir(), LiteLLM: litellm, runtime: f}
	if models {
		s.Models = []string{"gpt-test"}
	}
	for _, m := range markers {
		if err := os.WriteFile(filepath.Join(s.State, m), []byte("1"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

// Finding 3 (#552): a sandbox that moves to the model proxy loses the
// copilot-cli egress rule that `zero copilot` added.
func TestProxyRevokesCopilotCLIRule(t *testing.T) {
	f := &copilotRT{}
	s := copilotSandbox(t, f, "https://llm.example.com", true, "copilot-cli.rule")
	if err := s.syncCopilot(); err != nil {
		t.Fatal(err)
	}
	if len(f.cleared) != 1 || f.cleared[0] != copilot.Rule {
		t.Errorf("cleared rules %v, want [%s]", f.cleared, copilot.Rule)
	}
	if core.FileExists(s.path("copilot-cli.rule")) {
		t.Error("copilot-cli.rule marker kept after its rule was cleared")
	}
}

// Finding 3 (#552), the fail-closed side: when the rule cannot be cleared the
// marker stays (the next up tries again) and the error names the command.
func TestProxyKeepsRuleMarkerWhenRevokeFails(t *testing.T) {
	f := &copilotRT{ruleErr: errors.New("policy set failed")}
	s := copilotSandbox(t, f, "https://llm.example.com", true, "copilot-cli.rule")
	err := s.syncCopilot()
	if err == nil || !strings.Contains(err.Error(), "zero up") {
		t.Fatalf("want an error naming zero up, got %v", err)
	}
	if !core.FileExists(s.path("copilot-cli.rule")) {
		t.Error("copilot-cli.rule marker removed although the rule is still open")
	}
}

// Finding 4 (#552): a host Copilot token bound before litellm was set is
// unbound at the next up, not kept until zero rm.
func TestLiteLLMUnbindsHostCopilotToken(t *testing.T) {
	f := &copilotRT{bound: true}
	s := copilotSandbox(t, f, "https://llm.example.com", false, "copilot", "copilot-cli.rule")
	if err := s.syncCopilot(); err != nil {
		t.Fatal(err)
	}
	if len(f.unbound) != 1 || f.unbound[0] != s.copilotProvider() {
		t.Errorf("unbound %v, want [%s]", f.unbound, s.copilotProvider())
	}
	if core.FileExists(s.path("copilot")) {
		t.Error("copilot marker kept after the token was unbound")
	}
	if len(f.cleared) != 1 || f.cleared[0] != copilot.Rule {
		t.Errorf("cleared rules %v, want [%s]", f.cleared, copilot.Rule)
	}
}

// Finding 4 (#552), fail closed: a token that cannot be unbound is an error
// that names the command, and its marker stays so the next up retries.
func TestLiteLLMFailsClosedWhenUnbindFails(t *testing.T) {
	f := &copilotRT{bound: true, unbindErr: errors.New("provider delete failed")}
	s := copilotSandbox(t, f, "https://llm.example.com", false, "copilot")
	err := s.syncCopilot()
	if err == nil || !strings.Contains(err.Error(), "zero rm") {
		t.Fatalf("want an error naming zero rm, got %v", err)
	}
	if !core.FileExists(s.path("copilot")) {
		t.Error("copilot marker removed although the token is still bound")
	}
}

// Direct Copilot without litellm keeps its token and its rule (owner decision).
func TestDirectCopilotKeepsTokenAndRule(t *testing.T) {
	f := &copilotRT{}
	s := copilotSandbox(t, f, "", false, "copilot", "copilot-cli.rule")
	if err := s.syncCopilot(); err != nil {
		t.Fatal(err)
	}
	if len(f.cleared) != 0 || len(f.unbound) != 0 {
		t.Errorf("direct Copilot changed: cleared %v, unbound %v", f.cleared, f.unbound)
	}
	if !core.FileExists(s.path("copilot")) || !core.FileExists(s.path("copilot-cli.rule")) {
		t.Error("direct Copilot markers removed")
	}
}

// A lost marker must not leave the copilot-cli rule open under litellm: the
// rule is cleared whether or not its marker survived.
func TestProxyClearsRuleWithoutMarker(t *testing.T) {
	f := &copilotRT{}
	s := copilotSandbox(t, f, "https://llm.example.com", true)
	if err := s.syncCopilot(); err != nil {
		t.Fatal(err)
	}
	if len(f.cleared) != 1 || f.cleared[0] != copilot.Rule {
		t.Errorf("cleared rules %v, want [%s]", f.cleared, copilot.Rule)
	}
}

// zero rm asks the runtime to drop the host token even when the copilot marker
// is gone, and a failure then does not block the removal.
func TestRmUnbindsCopilotWithoutMarker(t *testing.T) {
	f := &copilotRT{bound: true, unbindErr: errors.New("provider not found")}
	s := copilotSandbox(t, f, "https://llm.example.com", true)
	if err := s.Rm(io.Discard, true); err == nil || !strings.Contains(err.Error(), "provider not found") {
		t.Fatalf("rm must return the unbind failure of a bound token without a marker, got %v", err)
	} else if !strings.Contains(err.Error(), "check: zero doctor") {
		t.Errorf("rm failure does not name the fix: %v", err)
	}
	if len(f.unbound) != 1 || f.unbound[0] != s.copilotProvider() {
		t.Errorf("unbound %v, want [%s]", f.unbound, s.copilotProvider())
	}
}

// Item 1 (#552): a lost copilot marker must not leave the host token bound
// while up succeeds. The runtime is asked, the marker is not trusted.
func TestLiteLLMUnbindsBoundTokenWithoutMarker(t *testing.T) {
	f := &copilotRT{bound: true}
	s := copilotSandbox(t, f, "https://llm.example.com", false)
	if err := s.syncCopilot(); err != nil {
		t.Fatal(err)
	}
	if len(f.unbound) != 1 || f.unbound[0] != s.copilotProvider() {
		t.Errorf("unbound %v, want [%s]: a bound token without its marker must be unbound", f.unbound, s.copilotProvider())
	}
}

// Item 1 (#552): an absent binding is not unbound, and up succeeds.
func TestLiteLLMAbsentTokenNeedsNoUnbind(t *testing.T) {
	f := &copilotRT{}
	s := copilotSandbox(t, f, "https://llm.example.com", false, "copilot")
	if err := s.syncCopilot(); err != nil {
		t.Fatal(err)
	}
	if len(f.unbound) != 0 {
		t.Errorf("unbound %v, want none for an absent token", f.unbound)
	}
}

// Item 1 (#552), fail closed: when openshell cannot say whether the token is
// bound, up fails and names the command; it does not read that as absent.
func TestLiteLLMFailsClosedWhenBindingUnknown(t *testing.T) {
	f := &copilotRT{boundErr: errors.New("gateway unreachable")}
	s := copilotSandbox(t, f, "https://llm.example.com", false)
	err := s.syncCopilot()
	if err == nil || !strings.Contains(err.Error(), "zero doctor") {
		t.Fatalf("want an error naming zero doctor, got %v", err)
	}
	if len(f.unbound) != 0 {
		t.Errorf("unbound %v on an unknown state", f.unbound)
	}
}

// Item 1 (#552): rm stops when openshell cannot say whether the token is bound.
func TestRmFailsClosedWhenBindingUnknown(t *testing.T) {
	f := &copilotRT{boundErr: errors.New("gateway unreachable")}
	s := copilotSandbox(t, f, "https://llm.example.com", true)
	if err := s.Rm(io.Discard, true); err == nil || !strings.Contains(err.Error(), "gateway unreachable") {
		t.Fatalf("rm must return the query failure, got %v", err)
	}
}
