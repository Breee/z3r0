package zero

import "testing"

// ADR 0105: the sandbox's model rule names the endpoint's host and port, the
// one zero was given; a bare host or a non-URL is refused rather than falling
// back to a default.
func TestEndpointHostPort(t *testing.T) {
	cases := []struct {
		in   string
		host string
		port int
		ok   bool
	}{
		{"https://llm.example.com", "llm.example.com", 443, true},
		{"https://llm.example.com:8443/", "llm.example.com", 8443, true},
		{"https://llm.example.com/v1", "llm.example.com", 443, true},
		{"llm.example.com", "", 0, false},
		{"", "", 0, false},
	}
	for _, c := range cases {
		s := &Sandbox{LiteLLM: c.in}
		h, p, err := s.endpointHostPort()
		if (err == nil) != c.ok || h != c.host || (c.ok && p != c.port) {
			t.Errorf("%q: got %s %d %v, want %s %d ok=%v", c.in, h, p, err, c.host, c.port, c.ok)
		}
	}
}
