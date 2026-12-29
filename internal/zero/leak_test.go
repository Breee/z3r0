package zero

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAPIAnswersHaveNoSecret: the API answers and error messages never carry a
// secret that sits in a workspace's state directory (gate key, forge secret,
// model key). The values are planted, then every route is asked and the
// answers are searched for them. Clean strips control bytes only; this test is
// what keeps secrets out of the answers.
func TestAPIAnswersHaveNoSecret(t *testing.T) {
	isolateHome(t)
	secrets := []string{"GATEKEY-7f3a9c2e1b", "FORGESECRET-5d8e", "MODELKEY-0a6b4c"}
	state := filepath.Join(os.Getenv("XDG_STATE_HOME"), "zero", "z-aaaaaaaaaaaa")
	os.MkdirAll(state, 0o700)
	os.WriteFile(filepath.Join(state, "gate.key"), []byte(secrets[0]), 0o600)
	os.WriteFile(filepath.Join(state, "forge.secret"), []byte(secrets[1]), 0o600)
	os.WriteFile(filepath.Join(state, "models.key"), []byte(secrets[2]), 0o600)

	paths := []struct{ method, path, body string }{
		{"GET", "/v1/health", ""},
		{"GET", "/v1/workspaces", ""},
		{"GET", "/v1/workspaces/z-aaaaaaaaaaaa", ""},
		{"GET", "/v1/workspaces/z-aaaaaaaaaaaa/logs", ""},
		{"GET", "/v1/workspaces/z-000000000000", ""},
		{"POST", "/v1/workspaces/z-aaaaaaaaaaaa/up", ""},
		{"GET", "/v1/operations/op-none", ""},
		{"POST", "/v1/operations/op-none/confirm", `{"answer":"no"}`},
	}
	for _, p := range paths {
		var body *strings.Reader
		if p.body != "" {
			body = strings.NewReader(p.body)
		} else {
			body = strings.NewReader("")
		}
		w := call(t, p.method, p.path, body, nil)
		for _, s := range secrets {
			if strings.Contains(w.Body.String(), s) {
				t.Fatalf("%s %s (%d) carries a secret: %s", p.method, p.path, w.Code, w.Body.String())
			}
		}
	}
}

// TestAPIAnswersHaveNoControlBytes: an answer and its error messages carry no
// control byte, even when the request path has one.
func TestAPIAnswersHaveNoControlBytes(t *testing.T) {
	isolateHome(t)
	w := call(t, "GET", "/v1/workspaces/%1B%5D0;evil%07", nil, nil)
	if strings.ContainsAny(w.Body.String(), "\x1b\x07") {
		t.Fatalf("control bytes in the answer: %q", w.Body.String())
	}
}
