package litellm

import (
	"testing"

	"github.com/Breee/z3r0/internal/core"
)

func TestEndpointProblem(t *testing.T) {
	for _, c := range []struct {
		e  core.Endpoint
		ok bool
	}{
		{core.Endpoint{Name: "mine", BaseURL: "https://llm.example.org"}, true},
		{core.Endpoint{Name: "mine", BaseURL: "https://llm.example.org:8443/litellm"}, true},
		{core.Endpoint{Name: "mine", BaseURL: "http://192.168.1.5:4000"}, false},
		{core.Endpoint{Name: "mine", BaseURL: "http://192.168.1.5:4000", AllowHTTP: true}, true},
		{core.Endpoint{Name: "mine", BaseURL: "https://127.0.0.1:4000"}, false},
		{core.Endpoint{Name: "mine", BaseURL: "http://localhost:4000", AllowHTTP: true}, false},
		{core.Endpoint{Name: "mine", BaseURL: "https://u:p@llm.example.org"}, false},
		{core.Endpoint{Name: "mine", BaseURL: "ftp://llm.example.org"}, false},
		{core.Endpoint{Name: "openai", BaseURL: "https://llm.example.org"}, false},
		{core.Endpoint{Name: "My-LLM", BaseURL: "https://llm.example.org"}, false},
	} {
		if got := c.e.Problem() == ""; got != c.ok {
			t.Errorf("%+v: ok=%v, want %v (%s)", c.e, got, c.ok, c.e.Problem())
		}
	}
}
