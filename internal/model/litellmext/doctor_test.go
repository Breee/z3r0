package litellmext

import (
	"errors"
	"net/http"
	"testing"
)

// Doctor sends nothing to an unapproved endpoint (finding 4). The check reads
// only the local sign-in: with no sign-in it reports, and it makes no request.
func TestDoctorCheckMakesNoRequest(t *testing.T) {
	hit := 0
	old := http.DefaultTransport
	http.DefaultTransport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		hit++
		return nil, errors.New("request made")
	})
	defer func() { http.DefaultTransport = old }()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	p := Proxy{Endpoint: "https://llm.example.org", Dir: t.TempDir()}
	for _, k := range p.Check() {
		if k.Problem == "" {
			t.Errorf("no sign-in reported as ok: %+v", k)
		}
	}
	if hit != 0 {
		t.Fatalf("doctor sent %d request(s) to an unsigned endpoint", hit)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
