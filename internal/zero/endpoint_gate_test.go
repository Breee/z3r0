package zero

import (
	"errors"
	"net/http"
	"testing"

	"github.com/Breee/z3r0/internal/core"
)

// The sandbox path asks before any key leaves (finding 4 of #537): an
// unapproved endpoint is a question, and askEndpoints makes no request.
func TestUnapprovedEndpointIsAskedBeforeAnyRequest(t *testing.T) {
	isolateHome(t)
	hit := 0
	old := http.DefaultTransport
	http.DefaultTransport = endpointRT(func(*http.Request) (*http.Response, error) {
		hit++
		return nil, errors.New("request made")
	})
	defer func() { http.DefaultTransport = old }()
	eps := []core.Endpoint{{Name: "mine", BaseURL: "https://llm.example.org"}}
	if err := askEndpoints(eps, nil); err == nil {
		t.Fatal("an unapproved endpoint passed")
	}
	if hit != 0 {
		t.Fatalf("%d request(s) before the approval", hit)
	}
}

type endpointRT func(*http.Request) (*http.Response, error)

func (f endpointRT) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
