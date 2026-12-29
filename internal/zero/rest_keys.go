package zero

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Breee/z3r0/internal/core"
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

// checkDirectories refuses a team-sourced directory that is a secret directory
// or a system path, or that is outside the team repo's own tree. A directory
// is read into the sandbox; the team config must not name one the user did not
// intend. The secret directory names are the input folder rules (ADR 0039).
func checkDirectories(dirs []string, _ string) error {
	for _, d := range dirs {
		real, err := core.RealPath(d)
		if err != nil {
			return fmt.Errorf("directory %s: %w", d, err)
		}
		for _, part := range strings.Split(filepath.ToSlash(real), "/") {
			if matchAny(secretDirs, strings.ToLower(part), "") {
				return fmt.Errorf("directory %s is a secret location (%s); a directory the sandbox reads must not be one", d, part)
			}
		}
		if real == "/" || strings.HasPrefix(real, "/etc") || strings.HasPrefix(real, "/var") || strings.HasPrefix(real, "/usr") {
			return fmt.Errorf("directory %s is a system path; name a project directory", d)
		}
	}
	return nil
}
