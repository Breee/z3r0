package zero

import (
	"fmt"
	"slices"
	"strings"
)

// The team-sourced keys that the policy did not gate before: a new provider
// sends its key to that provider's host, a backend change changes isolation,
// and a directory is read from the host. Each is a question (default No) or a
// refusal, before it takes effect (ADR 0096).

// askProviders asks when the team config adds a provider the user has not
// approved. A provider's key goes to its own host, so a new one is a question.
func askProviders(providers, approved []string) error {
	var widens []string
	for _, p := range providers {
		if !slices.Contains(approved, p) {
			widens = append(widens, "provider "+p)
		}
	}
	if len(widens) == 0 {
		return nil
	}
	return &needsConfirm{Widens: widens, ShownHash: policyHashString(strings.Join(providers, ",")), FromHash: policyHashString(strings.Join(approved, ","))}
}

// askBackend asks when the sandbox backend changes. An empty backend is the
// default. Narrowing to the same backend is no change.
func askBackend(backend, approved string) error {
	if backend == approved {
		return nil
	}
	return &needsConfirm{Widens: []string{fmt.Sprintf("sandbox_backend %s -> %s", dev(approved), dev(backend))}, ShownHash: policyHashString(backend), FromHash: policyHashString(approved)}
}
