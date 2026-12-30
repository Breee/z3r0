package doctor

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// AardvarkFix is the one step that puts aardvark-dns beside netavark (the
// sha256 is checked against the release's sha256sum file; uniget has no
// aardvark-dns package yet, see #225).
const AardvarkFix = "install aardvark-dns 2.1.0 (matching netavark): see the install guide, step \"aardvark-dns\"; then: podman info"

// AardvarkProblem says why rootless podman's DNS helper is missing, or "".
// dirs are podman's helper_binaries_dir entries, in order. netavark is found
// first (it names the version that must match); aardvark-dns must sit in the
// same directories podman searches, and it must run.
func AardvarkProblem(dirs []string, run func(path string) (string, error)) string {
	nv := find(dirs, "netavark")
	if nv == "" {
		return "netavark not found in podman's helper_binaries_dir " + strings.Join(dirs, ", ") + "; fix: sudo uniget install podman netavark, then " + AardvarkFix
	}
	av := find(dirs, "aardvark-dns")
	if av == "" {
		return "aardvark-dns not found in podman's helper_binaries_dir " + strings.Join(dirs, ", ") + "; podman cannot resolve sandbox names without it. fix: " + AardvarkFix
	}
	out, err := run(av)
	if err != nil {
		return fmt.Sprintf("aardvark-dns at %s does not run (%v); fix: %s", av, err, AardvarkFix)
	}
	if strings.TrimSpace(out) == "" {
		return "aardvark-dns at " + av + " printed no version; fix: " + AardvarkFix
	}
	return ""
}

func find(dirs []string, name string) string {
	for _, d := range dirs {
		p := filepath.Join(d, name)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
			return p
		}
	}
	return ""
}
