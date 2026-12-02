package litellm

import (
	"net/http"
	"net/http/httptest"
	"strings"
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

func TestEndpointConfigAndCompose(t *testing.T) {
	e := core.Endpoint{Name: "mine", BaseURL: "https://llm.example.org"}
	cfg := Config([]string{"github_copilot"}, nil, EndpointModels{Endpoint: e, IDs: []string{"a", "b"}})
	for _, w := range []string{`model_name: "mine/a"`, `model: "litellm_proxy/b"`, `api_base: "https://llm.example.org"`, "api_key: os.environ/ZERO_ENDPOINT_MINE_KEY"} {
		if !strings.Contains(cfg, w) {
			t.Errorf("config lacks %s:\n%s", w, cfg)
		}
	}
	if strings.Contains(cfg, "mine/*") {
		t.Error("wildcard entry for an endpoint")
	}
	c := string(ComposeFor([]core.Endpoint{e}))
	if !strings.Contains(c, "ZERO_ENDPOINT_MINE_KEY: ${ZERO_KEY_MINE-}") {
		t.Errorf("compose lacks the endpoint key:\n%s", c)
	}
	if string(ComposeFor(nil)) != string(ComposeYAML) {
		t.Error("compose without endpoints changed")
	}
}

func TestFetchIDs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.Header.Get("Authorization") != "Bearer sk-up" {
			http.Error(w, `{"error":"no sk-up"}`, 401)
			return
		}
		w.Write([]byte(`{"data":[{"id":"z"},{"id":"a"},{"id":"bad id"},{"id":"a"}]}`))
	}))
	defer srv.Close()
	e := core.Endpoint{Name: "mine", BaseURL: srv.URL + "/"}
	ids, err := fetchIDs(e, "sk-up")
	if err != nil || strings.Join(ids, ",") != "a,z" {
		t.Fatalf("ids %v, err %v", ids, err)
	}
	_, err = fetchIDs(e, "sk-wrong")
	if err == nil || strings.Contains(err.Error(), "sk-wrong") || strings.Contains(err.Error(), "no sk-up") {
		t.Fatalf("wrong key: %v", err)
	}
	if _, err := EndpointIDs(e, "sk-up"); err == nil {
		t.Fatal("loopback http endpoint accepted")
	}
}
