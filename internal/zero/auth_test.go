package zero

import (
	"bytes"
	"strings"
	"testing"
)

// -o json for scripts: the status is the struct the gitlab layer returns.
func TestAuthStatusJSONIsAStruct(t *testing.T) {
	var out bytes.Buffer
	// no glab on the test host: the status is "not signed in" with a reason
	if err := Auth(&out, "status", "gitlab.example.test", "json"); err == nil {
		t.Fatal("not signed in must exit 1")
	}
	s := out.String()
	for _, want := range []string{`"host": "gitlab.example.test"`, `"signed_in": false`} {
		if !strings.Contains(s, want) {
			t.Errorf("json lacks %s:\n%s", want, s)
		}
	}
}

// a host that starts with - would be read as a glab option: refused.
func TestAuthRefusesOptionLikeHost(t *testing.T) {
	var out bytes.Buffer
	if err := Auth(&out, "status", "--evil", ""); err == nil {
		t.Error("an option-like host was accepted")
	}
}

func TestAuthUnknownVerb(t *testing.T) {
	var out bytes.Buffer
	if err := Auth(&out, "switch", "", ""); err == nil {
		t.Error("unknown verb accepted")
	}
}
