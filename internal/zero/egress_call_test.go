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
// no-op. Finding 2 (#537): the rule the call site sets must name the endpoint.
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

var errNoRotate = errorString("no rotate")

type errorString string

func (e errorString) Error() string { return string(e) }

// The call site of the egress rule (bindModelKey) uses the endpoint's host and
// port. A revert to the bundled port makes this test fail.
func TestBindModelKeyEgressFollowsTheEndpoint(t *testing.T) {
	isolateHome(t)
	// The identity marker is off: the rule path (not the grant) is the one
	// that names the endpoint.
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
	for _, want := range []string{"llm.example.com", "8443"} {
		if !strings.Contains(b, want) {
			t.Errorf("rule lacks %q: %s", want, b)
		}
	}
	if strings.Contains(b, "18096") || strings.Contains(b, "host.openshell.internal") {
		t.Errorf("rule pins the bundled proxy: %s", b)
	}
}

func (f *fakeBindRT) AttachCredential(string, string) error { return nil }
func (f *fakeBindRT) UnbindCredential(string)               {}
func (f *fakeBindRT) CredentialReady(string, string) error  { return nil }
func (f *fakeBindRT) BindGrant(string, string) error        { return nil }
