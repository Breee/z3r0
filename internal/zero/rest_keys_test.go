package zero

import (
	"errors"
	"testing"
)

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
