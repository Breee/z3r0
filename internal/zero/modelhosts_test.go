package zero

import (
	"testing"

	"github.com/Breee/z3r0/internal/core"
)

// egressRecorder records the network rules syncModelHosts changes, and nothing
// else: the sandbox is not touched.
type egressRecorder struct {
	core.Runtime
	allowed []string // rule names passed to AllowEgress
	set     []string // rule names passed to SetRule
}

func (r *egressRecorder) AllowEgress(name, rule, binary, access string, hosts []string) error {
	r.allowed = append(r.allowed, rule)
	return nil
}

func (r *egressRecorder) SetRule(name, rule string, _ map[string]any) error {
	r.set = append(r.set, rule)
	return nil
}

// Under LiteLLM, models: [] (no models) must not open opencode.ai: opencode's
// own free model would reach it. The zen rule is never applied, and a rule left
// from an earlier run is removed.
func TestLiteLLMWithNoModelsOpensNoOpencodeHost(t *testing.T) {
	isolateHome(t)
	s := &Sandbox{Name: "zero-a", Workspace: "a", State: t.TempDir(), LiteLLM: "https://llm.example.com"}
	rec := &egressRecorder{}
	s.runtime = rec
	if err := s.syncModelHosts(); err != nil {
		t.Fatal(err)
	}
	if len(rec.allowed) != 0 {
		t.Fatalf("models: [] under LiteLLM applied egress rules %v; want none", rec.allowed)
	}
	if core.FileExists(s.path("zen.done")) {
		t.Fatal("zen.done written: the zen rule is recorded as applied")
	}
}

// Without LiteLLM, the zen policy still applies (the Copilot/opencode path).
func TestNoLiteLLMAppliesZenPolicy(t *testing.T) {
	isolateHome(t)
	s := &Sandbox{Name: "zero-a", Workspace: "a", State: t.TempDir()}
	rec := &egressRecorder{}
	s.runtime = rec
	if err := s.syncModelHosts(); err != nil {
		t.Fatal(err)
	}
	if len(rec.allowed) != 1 || rec.allowed[0] != "zen" {
		t.Fatalf("no LiteLLM: egress rules %v; want [zen]", rec.allowed)
	}
}

// An existing sandbox that applied the zen rule before LiteLLM was set, or with
// models: [], loses it on the next up: the rule is removed and its marker too.
func TestLiteLLMRemovesZenRuleOfExistingSandbox(t *testing.T) {
	isolateHome(t)
	s := &Sandbox{Name: "zero-a", Workspace: "a", State: t.TempDir(), LiteLLM: "https://llm.example.com"}
	if err := s.write("zen.done", "1", 0o600); err != nil {
		t.Fatal(err)
	}
	rec := &egressRecorder{}
	s.runtime = rec
	if err := s.syncModelHosts(); err != nil {
		t.Fatal(err)
	}
	if len(rec.set) != 2 || rec.set[0] != "zen" {
		t.Fatalf("SetRule calls %v; want zen removed first", rec.set)
	}
	if core.FileExists(s.path("zen.done")) {
		t.Fatal("zen.done kept after the zen rule was removed")
	}
}
