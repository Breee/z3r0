package zero

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/Breee/z3r0/internal/policy"
	"go.yaml.in/yaml/v3"
)

// A widened policy needs the user's yes (ADR 0096). The server never prompts:
// the operation stops in state needs_confirmation with the lines that widen,
// and the client answers through the operation. The yes is bound to the exact
// policy shown and the policy it widens from, by their hashes, and is used
// once. The bound decision lives in the server's memory with the operation.

// needsConfirm is the stop of an operation that waits for the user's answer.
type needsConfirm struct {
	Widens    []string // the lines the user is asked about
	ShownHash string   // sha256 of the policy the user is shown
	FromHash  string   // sha256 of the approved policy it widens from
}

func (e *needsConfirm) Error() string {
	return "policy widens: " + strings.Join(e.Widens, ", ") + "; confirm to continue"
}

// decision is the user's yes for one operation, bound to what was shown.
type decision struct {
	ShownHash string
	FromHash  string
}

// policyHash is the sha256 of a policy in its canonical YAML.
func policyHash(p *policy.Policy) string {
	b, _ := yaml.Marshal(p)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// approvePolicy compares p with the policy last approved for this sandbox
// (state policy.approved; none yet = the default). A wider policy stops with
// needsConfirm unless the operation carries a decision for exactly this policy
// and base. Narrowing needs nothing.
func (s *Sandbox) approvePolicy(p *policy.Policy) (policyChange, error) {
	old := &policy.Policy{Capabilities: policy.DefaultCaps}
	if b, err := os.ReadFile(s.path("policy.approved")); err == nil {
		if old, err = policy.Parse(b); err != nil {
			return policyChange{}, fmt.Errorf("policy.approved: %w", err)
		}
	}
	w := policy.Widened(old, p)
	if len(w) > 0 && !s.Approve {
		shown, from := policyHash(p), policyHash(old)
		d := s.decision
		if d == nil {
			return policyChange{}, &needsConfirm{Widens: w, ShownHash: shown, FromHash: from}
		}
		if d.ShownHash != shown || d.FromHash != from {
			return policyChange{}, &needsConfirm{Widens: w, ShownHash: shown, FromHash: from}
		}
	}
	ch := policyChange{}
	for _, l := range w {
		if h, ok := strings.CutPrefix(l, "network "); ok {
			ch.newHosts = append(ch.newHosts, h)
		}
	}
	a, b := slices.Sorted(slices.Values(old.Capabilities)), slices.Sorted(slices.Values(p.Capabilities))
	ch.caps = !slices.Equal(a, b)
	for _, h := range old.Network.Allow {
		if !slices.Contains(p.Network.Allow, h) {
			ch.goneHosts = true
		}
	}
	return ch, nil
}
