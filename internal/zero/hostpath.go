package zero

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Breee/z3r0/internal/core"
)

// checkGuidancePaths refuses a team-sourced instruction or skill that the
// sandbox must not get: a secret-named file (the patterns of input folders,
// ADR 0039), or a path whose real location (after symlinks) is outside the
// workspace's own directory. The team config names host paths; a name alone
// must not copy a key or a file the user never pointed at.
func checkGuidancePaths(paths []string, roots []string) error {
	for _, p := range paths {
		q := p
		if strings.HasPrefix(q, "~/") {
			q = filepath.Join(os.Getenv("HOME"), q[2:])
		}
		real, err := core.RealPath(q)
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		if base := strings.ToLower(filepath.Base(real)); matchAny(secretFiles, base, "") {
			return fmt.Errorf("%s: a secret-named file is not copied into the sandbox; name a file that is not a key or a credential", p)
		}
		if len(roots) > 0 && !insideAny(real, roots) {
			return fmt.Errorf("%s: resolves outside the workspace directories; a symlink or path that leaves them is refused", p)
		}
	}
	return nil
}

// insideAny reports whether real is one of the roots or below one.
func insideAny(real string, roots []string) bool {
	for _, r := range roots {
		rr, err := core.RealPath(r)
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(rr, real)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return true
		}
	}
	return false
}
