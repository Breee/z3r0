package litellm

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/Breee/z3r0/internal/core"
)

// The endpoints the user approved are kept per machine, next to the proxy's
// state. The team config names endpoints, but naming one grants nothing: the
// key goes to base_url only after the user's yes (ADR 0096).

// approvalDir is zero's state directory for the endpoint approvals (ADR 0072).
func approvalDir() string { return filepath.Join(core.StateRoot(), "litellm") }

func approvalFile() string { return filepath.Join(approvalDir(), "endpoints.approved") }

// SaveEndpointApproval records the endpoints the user has approved.
func SaveEndpointApproval(eps []core.Endpoint) error {
	if err := os.MkdirAll(approvalDir(), 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(eps)
	if err != nil {
		return err
	}
	tmp := approvalFile() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, approvalFile())
}

// loadEndpointApproval reads the approved endpoints; none approved yet is empty.
func loadEndpointApproval() ([]core.Endpoint, error) {
	b, err := os.ReadFile(approvalFile())
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var eps []core.Endpoint
	if err := json.Unmarshal(b, &eps); err != nil {
		return nil, err
	}
	return eps, nil
}

// checkEndpointApproval refuses any team endpoint the user has not approved.
func checkEndpointApproval(eps []core.Endpoint) error {
	approved, err := loadEndpointApproval()
	if err != nil {
		return err
	}
	_, err = ApprovedEndpoints(eps, approved)
	return err
}

// ApprovedList is the approved endpoints, or none when the file cannot be read
// (the proxy's own check then refuses every endpoint).
func ApprovedList() []core.Endpoint {
	eps, _ := loadEndpointApproval()
	return eps
}
