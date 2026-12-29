package zero

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/Breee/z3r0/internal/policy"
	"go.yaml.in/yaml/v3"
)

// An approval record (ADR 0096) is the server's way to ask for a decision it
// cannot take itself. The server never prompts: it issues a record and
// refuses; the client asks the user and sends the record back. A record is
// bound to one sandbox and to the exact policy shown, is single use and
// expires. No answer is No.

const approvalLife = 5 * time.Minute

// Approval is what the server returns and what the client sends back.
type Approval struct {
	ID        string    `json:"id"`
	Sandbox   string    `json:"sandbox"`
	ShownHash string    `json:"shownHash"` // sha256 of the policy the user saw
	FromHash  string    `json:"fromHash"`  // sha256 of the approved policy it widens from
	Nonce     string    `json:"nonce"`
	Expires   time.Time `json:"expires"`
	Widens    []string  `json:"widens"` // the lines the user is asked about
}

// policyHash is the sha256 of a policy in its canonical YAML.
func policyHash(p *policy.Policy) string {
	b, _ := yaml.Marshal(p)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// issueApproval records a pending decision for this sandbox and returns it.
func (s *Sandbox) issueApproval(shown, from *policy.Policy, widens []string) (*Approval, error) {
	nonce := make([]byte, 16)
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	a := &Approval{
		Sandbox:   s.Name,
		ShownHash: policyHash(shown),
		FromHash:  policyHash(from),
		Nonce:     hex.EncodeToString(nonce),
		Expires:   time.Now().Add(approvalLife),
		Widens:    widens,
	}
	a.ID = a.Nonce[:12]
	b, err := json.Marshal(a)
	if err != nil {
		return nil, err
	}
	if err := s.ensureState(); err != nil {
		return nil, err
	}
	if err := s.write("approval."+a.ID, string(b), 0o600); err != nil {
		return nil, err
	}
	return a, nil
}

// useApproval checks a record sent back by the client and consumes it. It
// fails closed: unknown, expired, for another sandbox, or for a policy that is
// not the one shown, the record is refused and not used again.
func (s *Sandbox) useApproval(id string, shown, from *policy.Policy) error {
	if id == "" || strings.ContainsAny(id, "/\x00.") {
		return errors.New("approval: no valid approval id")
	}
	path := s.path("approval." + id)
	b, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("approval %s: unknown or already used; ask again: zero -w %s up", id, s.Workspace)
	}
	// single use: the file goes before any check can succeed
	if err := os.Remove(path); err != nil {
		return err
	}
	var a Approval
	if err := json.Unmarshal(b, &a); err != nil {
		return fmt.Errorf("approval %s: unreadable; ask again", id)
	}
	switch {
	case time.Now().After(a.Expires):
		return fmt.Errorf("approval %s: expired; ask again: zero -w %s up", id, s.Workspace)
	case a.Sandbox != s.Name:
		return fmt.Errorf("approval %s: made for another sandbox", id)
	case a.ShownHash != policyHash(shown):
		return fmt.Errorf("approval %s: the policy changed since it was shown; ask again", id)
	case a.FromHash != policyHash(from):
		return fmt.Errorf("approval %s: the approved policy changed since it was shown; ask again", id)
	}
	return nil
}

// NeedsApproval is the refusal of a widened policy without an approval: the
// record to show the user and to send back with the approval id.
type NeedsApproval struct{ Approval *Approval }

func (e *NeedsApproval) Error() string {
	return fmt.Sprintf("policy widens: %s; approve it and send approval %s", strings.Join(e.Approval.Widens, ", "), e.Approval.ID)
}
