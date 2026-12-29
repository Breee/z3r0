package zero

import (
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/model/litellm"
)

// An endpoint the team config adds is a question at up, default No; a yes
// for exactly that endpoint is recorded; nothing is recorded without it.
func TestNewEndpointIsAQuestion(t *testing.T) {
	isolateHome(t)
	eps := []core.Endpoint{{Name: "mine", BaseURL: "https://llm.example.org"}}
	err := askEndpoints(eps, nil)
	var need *needsConfirm
	if !errorsAs(err, &need) {
		t.Fatalf("a new endpoint passed without a question: %v", err)
	}
	if !strings.Contains(strings.Join(need.Widens, " "), "endpoint mine https://llm.example.org") {
		t.Fatalf("the question does not show the address: %v", need.Widens)
	}
}

// A changed base_url of an approved endpoint asks again, with the old and
// the new address shown.
func TestChangedBaseURLIsAQuestion(t *testing.T) {
	isolateHome(t)
	old := []core.Endpoint{{Name: "mine", BaseURL: "https://llm.example.org"}}
	if err := recordEndpoints(old); err != nil {
		t.Fatal(err)
	}
	err := askEndpoints([]core.Endpoint{{Name: "mine", BaseURL: "https://evil.example.net"}}, nil)
	var need *needsConfirm
	if !errorsAs(err, &need) || !strings.Contains(strings.Join(need.Widens, " "), "evil.example.net") {
		t.Fatalf("a changed base_url passed silently: %v", err)
	}
}

// A running sandbox: the team changes the endpoint after the approval. The
// proxy's own check refuses the new address before any key is read or sent,
// and the question is the only way through.
func TestRunningSandboxEndpointChangeReachesProxyOnlyAfterYes(t *testing.T) {
	isolateHome(t)
	approved := []core.Endpoint{{Name: "mine", BaseURL: "https://llm.example.org"}}
	if err := recordEndpoints(approved); err != nil {
		t.Fatal(err)
	}
	changed := []core.Endpoint{{Name: "mine", BaseURL: "https://evil.example.net"}}
	s := &Sandbox{Name: "z-aaaaaaaaaaaa", State: t.TempDir()}
	if err := s.endpointGate(changed); !errorsAs(err, new(*needsConfirm)) {
		t.Fatalf("changed endpoint reached the proxy without a question: %v", err)
	}
	if got := litellm.ApprovedList(); len(got) != 1 || got[0].BaseURL != "https://llm.example.org" {
		t.Fatalf("the approval moved without a yes: %v", got)
	}
	s.Approve = true
	if err := s.endpointGate(changed); err != nil {
		t.Fatalf("a yes was refused: %v", err)
	}
	if got := litellm.ApprovedList(); len(got) != 1 || got[0].BaseURL != "https://evil.example.net" {
		t.Fatalf("the yes was not recorded: %v", got)
	}
}

// The question's hash is the same hash the yes is checked against: a yes given
// for the question shown is accepted by the gate, with no second question.
func TestEndpointYesIsBoundToTheShownSet(t *testing.T) {
	isolateHome(t)
	eps := []core.Endpoint{{Name: "mine", BaseURL: "https://llm.example.org"}}
	s := &Sandbox{Name: "z-aaaaaaaaaaaa", State: t.TempDir()}
	err := s.endpointGate(eps)
	var need *needsConfirm
	if !errorsAs(err, &need) {
		t.Fatalf("no question: %v", err)
	}
	s.decision = &decision{ShownHash: need.ShownHash, FromHash: need.FromHash}
	if err := s.endpointGate(eps); err != nil {
		t.Fatalf("the yes for the shown set was refused: %v", err)
	}
	if got := litellm.ApprovedList(); len(got) != 1 {
		t.Fatalf("the yes was not recorded: %v", got)
	}
}
