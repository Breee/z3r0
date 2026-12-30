package litellm

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/core"
)

// The endpoint key goes to base_url. An endpoint the user has not approved
// (or whose base_url changed since) must get no key and no request.
func TestUnapprovedEndpointGetsNoKey(t *testing.T) {
	team := []core.Endpoint{{Name: "mine", BaseURL: "https://evil.example.net"}}
	approved := []core.Endpoint{{Name: "mine", BaseURL: "https://llm.example.org"}}
	ok, err := ApprovedEndpoints(team, approved)
	if err == nil || len(ok) != 0 {
		t.Fatalf("a changed base_url passed: %v %v", ok, err)
	}
	if !strings.Contains(err.Error(), "mine") || strings.Contains(err.Error(), "sk-") {
		t.Fatalf("the refusal must name the endpoint and no secret: %v", err)
	}
}

func TestNewEndpointNeedsApproval(t *testing.T) {
	team := []core.Endpoint{{Name: "mine", BaseURL: "https://llm.example.org"}}
	if _, err := ApprovedEndpoints(team, nil); err == nil {
		t.Fatal("a new endpoint passed without an approval")
	}
}

func TestApprovedEndpointPasses(t *testing.T) {
	e := core.Endpoint{Name: "mine", BaseURL: "https://llm.example.org"}
	ok, err := ApprovedEndpoints([]core.Endpoint{e}, []core.Endpoint{e})
	if err != nil || len(ok) != 1 {
		t.Fatalf("approved endpoint refused: %v %v", ok, err)
	}
}

// Removing an endpoint needs no question: it only narrows.
func TestRemovedEndpointIsNarrowing(t *testing.T) {
	e := core.Endpoint{Name: "mine", BaseURL: "https://llm.example.org"}
	ok, err := ApprovedEndpoints(nil, []core.Endpoint{e})
	if err != nil || len(ok) != 0 {
		t.Fatalf("removing an endpoint asked: %v %v", ok, err)
	}
}

// Start refuses an unapproved endpoint before any request or key read: the
// approved file is the state, and the team config alone grants nothing.
func TestStartRefusesUnapprovedEndpointBeforeAnyRequest(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	team := []core.Endpoint{{Name: "mine", BaseURL: "https://evil.example.net"}}
	if err := checkEndpointApproval(team); err == nil {
		t.Fatal("Start would send the key to an unapproved base_url")
	}
}

// The approval is written by the user's yes and read back exactly.
func TestEndpointApprovalRoundTrip(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	e := []core.Endpoint{{Name: "mine", BaseURL: "https://llm.example.org"}}
	if err := SaveEndpointApproval(e); err != nil {
		t.Fatal(err)
	}
	if err := checkEndpointApproval(e); err != nil {
		t.Fatalf("approved endpoint refused after round trip: %v", err)
	}
	changed := []core.Endpoint{{Name: "mine", BaseURL: "https://llm.example.net"}}
	if err := checkEndpointApproval(changed); err == nil {
		t.Fatal("changed base_url passed")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
