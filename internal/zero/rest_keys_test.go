package zero

import (
	"errors"
	"testing"

	"github.com/Breee/z3r0/internal/core"
)

// A provider the team config adds sends the user's provider key to that
// provider's host: it is a question, like an endpoint (ADR 0096).
func TestNewProviderIsAQuestion(t *testing.T) {
	isolateHome(t)
	err := askProviders([]string{"openai"}, nil)
	if !errors.As(err, new(*needsConfirm)) {
		t.Fatalf("a new provider passed without a question: %v", err)
	}
}

// A sandbox_backend change is a question: it changes the isolation the sandbox
// runs in. Narrowing is not asked.
func TestSandboxBackendChangeIsAQuestion(t *testing.T) {
	isolateHome(t)
	err := askBackend("openshell", "")
	if !errors.As(err, new(*needsConfirm)) {
		t.Fatalf("a backend change passed without a question: %v", err)
	}
	_ = core.Runtimes
}

// A new directory the team config adds is copied or cloned into the sandbox:
// it must be inside the team repo's own scope, not a host path it names.
func TestDirectoryOutsideScopeRefused(t *testing.T) {
	isolateHome(t)
	if err := checkDirectories([]string{"/etc"}, t.TempDir()); err == nil {
		t.Fatal("a directory outside the workspace scope was accepted")
	}
}

// The providers and the backend are part of the approved policy, so the one
// gate (approvePolicy) asks about them: a new provider after an approval is a
// question, and a backend change is one too.
func TestProvidersAndBackendAreInTheApprovedPolicy(t *testing.T) {
	isolateHome(t)
	s := &Sandbox{Name: "z-aaaaaaaaaaaa", State: t.TempDir()}
	base := testPolicy()
	base.SandboxBackend = "openshell"
	if err := s.saveApproved(base); err != nil {
		t.Fatal(err)
	}
	prov := testPolicy()
	prov.SandboxBackend = "openshell"
	prov.Providers = []string{"openai"}
	if _, err := s.approvePolicy(prov); !errors.As(err, new(*needsConfirm)) {
		t.Fatalf("a new provider passed without a question: %v", err)
	}
	back := testPolicy()
	back.SandboxBackend = "podman"
	if _, err := s.approvePolicy(back); !errors.As(err, new(*needsConfirm)) {
		t.Fatalf("a backend change passed without a question: %v", err)
	}
}
