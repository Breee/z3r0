package zero

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/core"
)

// #422: with the identity part off, a fetch through the gate is refused and
// the sandbox is told the fix (not only what the gate serves).
func TestGateFetchWithIdentityOffNamesFix(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	dir := filepath.Join(core.StateRoot(), "zero-team")
	os.MkdirAll(dir, 0o700)
	key := strings.Repeat("cd", 16)
	for k, v := range map[string]string{"gate.key": key, "forge": "gitlab", "forge.path": "g/api\n"} {
		os.WriteFile(filepath.Join(dir, k), []byte(v), 0o600)
	}
	for _, path := range []string{"/g/api.git/info/refs?service=git-upload-pack", "/g/api.git/git-upload-pack"} {
		method := http.MethodGet
		if strings.Contains(path, "git-upload-pack") && !strings.Contains(path, "?") {
			method = http.MethodPost
		}
		w := httptest.NewRecorder()
		gateHandler(w, httptest.NewRequest(method, "/s/"+key+path, nil))
		if w.Code != http.StatusForbidden {
			t.Fatalf("%s: status %d, want 403", path, w.Code)
		}
		body := w.Body.String()
		if !strings.Contains(body, "identity part, which is off") || !strings.Contains(body, "sudo zero install --identity") {
			t.Errorf("%s: message does not name the fix: %q", path, body)
		}
	}
}
