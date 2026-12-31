package zero

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/model/litellm"
)

// fakeBindRT records the egress rule and the credential bind; the rest is a
// no-op.
type fakeBindRT struct {
	core.Runtime
	rule map[string]any
	set  bool
}

func (f *fakeBindRT) SetRule(name, rule string, spec map[string]any) error {
	if rule == litellm.Rule && spec != nil {
		f.rule, f.set = spec, true
	}
	return nil
}
func (f *fakeBindRT) DetachCredential(string, string)                     {}
func (f *fakeBindRT) ImportCredentialType(core.CredentialType) error      { return nil }
func (f *fakeBindRT) BindCredential(string, string, string, string) error { return nil }
func (f *fakeBindRT) RotateCredential(string, string, string) error       { return errNoRotate }
func (f *fakeBindRT) AttachCredential(string, string) error               { return nil }
func (f *fakeBindRT) UnbindCredential(string) error                       { return nil }
func (f *fakeBindRT) CredentialBound(string) (bool, error)                { return false, nil }
func (f *fakeBindRT) CredentialReady(string, string) error                { return nil }
func (f *fakeBindRT) BindGrant(string, string) error                      { return nil }

var errNoRotate = errorString("no rotate")

type errorString string

func (e errorString) Error() string { return string(e) }

// The sandbox's model rule names the host relay on its own port (ADR 0105) and
// never the external endpoint, even when the endpoint is configured. A change
// that points the rule at the endpoint fails here.
func TestBindModelKeyRuleNamesOnlyTheHostRelay(t *testing.T) {
	isolateHome(t)
	old := identityMarker
	identityMarker = filepath.Join(t.TempDir(), "off")
	defer func() { identityMarker = old }()
	f := &fakeBindRT{}
	s := &Sandbox{Name: "zero-a", Workspace: "a", State: t.TempDir(), LiteLLM: "https://llm.example.com:8443", runtime: f}
	if err := s.bindModelKey("sk-test"); err != nil {
		t.Fatal(err)
	}
	if !f.set {
		t.Fatal("no model rule was set")
	}
	b := fmt.Sprint(f.rule)
	if !strings.Contains(b, fmt.Sprint(llmPort)) {
		t.Errorf("rule does not name the model relay port %d: %s", llmPort, b)
	}
	for _, banned := range []string{"llm.example.com", "8443", "18096"} {
		if strings.Contains(b, banned) {
			t.Errorf("rule names %q, the endpoint or the bundled proxy: %s", banned, b)
		}
	}
}
