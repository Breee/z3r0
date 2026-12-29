package zero

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/model/litellm"
)

// askEndpoints stops the operation with a question when the team config names
// an endpoint the user has not approved, or changed its base_url. The yes is
// bound to the endpoint set shown (like the policy gate, ADR 0096). Nothing is
// recorded here: recordEndpoints does that after the yes.
func askEndpoints(eps []core.Endpoint, approved []core.Endpoint) error {
	_, err := litellm.ApprovedEndpoints(eps, approved)
	if err == nil {
		return nil
	}
	var widens []string
	for _, e := range eps {
		if !containsEndpoint(approved, e) {
			widens = append(widens, fmt.Sprintf("endpoint %s %s", e.Name, e.BaseURL))
		}
	}
	return &needsConfirm{Widens: widens, ShownHash: endpointsHash(eps), FromHash: endpointsHash(approved)}
}

func containsEndpoint(list []core.Endpoint, e core.Endpoint) bool {
	for _, a := range list {
		if a == e {
			return true
		}
	}
	return false
}

// endpointsHash is the identity of an endpoint set for a decision.
func endpointsHash(eps []core.Endpoint) string {
	var b strings.Builder
	for _, e := range eps {
		fmt.Fprintf(&b, "%s %s %v\n", e.Name, e.BaseURL, e.AllowHTTP)
	}
	return policyHashString(b.String())
}

// recordEndpoints writes the approved endpoints after the user's yes.
func recordEndpoints(eps []core.Endpoint) error {
	return litellm.SaveEndpointApproval(eps)
}

// policyHashString is the sha256 of s in hex.
func policyHashString(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// endpointGate asks about the team's unapproved endpoints. A matching yes
// (this operation's decision, or --approve) records them; a no stops.
func (s *Sandbox) endpointGate(eps []core.Endpoint) error {
	approved := litellm.ApprovedList()
	err := askEndpoints(eps, approved)
	if err == nil {
		return nil
	}
	var need *needsConfirm
	if !errors.As(err, &need) {
		return err
	}
	shown := endpointsHash(eps)
	if s.Approve || (s.decision != nil && s.decision.ShownHash == shown) {
		return recordEndpoints(eps)
	}
	return need
}

// IsQuestion reports whether err is a question the user must answer (a
// widening, a new image or an unapproved endpoint), not a failure.
func IsQuestion(err error) bool {
	var need *needsConfirm
	return errors.As(err, &need)
}

// needsLines, needsHash and needsFrom read a question's fields for the caller.
func needsLines(err error) []string {
	var need *needsConfirm
	if errors.As(err, &need) {
		return need.Widens
	}
	return nil
}

func needsHash(err error) string {
	var need *needsConfirm
	if errors.As(err, &need) {
		return need.ShownHash
	}
	return ""
}

func needsFrom(err error) string {
	var need *needsConfirm
	if errors.As(err, &need) {
		return need.FromHash
	}
	return ""
}
