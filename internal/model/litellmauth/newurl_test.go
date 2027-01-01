package litellmauth

import "testing"

// The login and key paths refuse the same URLs as config set and use:
// userinfo and query are not an endpoint.
func TestNewRefusesUserinfoAndQuery(t *testing.T) {
	for _, bad := range []string{`http://127.0.0.1\@evil`, "http://127.0.0.1@evil", "https://u:p@llm.example.com", "https://llm.example.com/?k=1", "http://10.0.0.5"} {
		if _, err := New(bad); err == nil {
			t.Errorf("New(%q) accepted", bad)
		}
	}
	if _, err := New("http://[::1]:4000"); err != nil {
		t.Errorf("loopback IPv6 refused: %v", err)
	}
}
