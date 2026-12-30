package zero

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// Conformance of the client API (#498). The live handler answers each
// documented operation; the answer must use a status the document declares
// for that operation, an error must carry a code from the document's list and
// a message, and a success body must carry the required fields of the schema
// the document names. The real handler is the only implementation: a second
// HTTP server would have no consumer.

type confSpec struct {
	Paths map[string]map[string]struct {
		Responses map[string]struct{} `yaml:"responses"`
	} `yaml:"paths"`
	Components struct {
		Schemas map[string]struct {
			Required   []string `yaml:"required"`
			Properties map[string]struct {
				Enum []string `yaml:"enum"`
			} `yaml:"properties"`
		} `yaml:"schemas"`
	} `yaml:"components"`
}

func readConfSpec(t *testing.T) confSpec {
	t.Helper()
	b, err := os.ReadFile("../../docs/api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var s confSpec
	if err := yaml.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

// confCheck is one documented operation (path template and method) and the
// request the test sends to it.
type confCheck struct {
	method, tmpl, concrete, body string
	status                       int
	schema                       string // success schema to check, or ""
}

// checkAnswer asserts one live answer against the spec.
func checkAnswer(t *testing.T, s confSpec, c confCheck, w *httptest.ResponseRecorder) {
	t.Helper()
	op, ok := s.Paths[c.tmpl][strings.ToLower(c.method)]
	if !ok {
		t.Fatalf("%s %s is not in the spec", c.method, c.tmpl)
	}
	if _, ok := op.Responses[strconv.Itoa(w.Code)]; !ok {
		t.Errorf("%s %s answered %d, which the spec does not declare: %s", c.method, c.concrete, w.Code, w.Body.String())
	}
	if w.Code != c.status {
		t.Errorf("%s %s: got %d, want %d: %s", c.method, c.concrete, w.Code, c.status, w.Body.String())
	}
	if w.Code >= 400 {
		var e Error
		if err := json.Unmarshal(w.Body.Bytes(), &e); err != nil {
			t.Errorf("%s %s: error answer is not JSON: %s", c.method, c.concrete, w.Body.String())
			return
		}
		if !slices.Contains(s.Components.Schemas["Error"].Properties["code"].Enum, e.Code) {
			t.Errorf("%s %s: error code %q is not in the spec's list", c.method, c.concrete, e.Code)
		}
		if e.Message == "" {
			t.Errorf("%s %s: error has no message", c.method, c.concrete)
		}
		return
	}
	if c.schema == "" {
		return
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &fields); err != nil {
		t.Fatalf("%s %s: answer is not an object: %s", c.method, c.concrete, w.Body.String())
	}
	for _, f := range s.Components.Schemas[c.schema].Required {
		if _, ok := fields[f]; !ok {
			t.Errorf("%s %s: answer lacks %s.%s", c.method, c.concrete, c.schema, f)
		}
	}
}

// TestConformanceClientAPI runs each documented operation's scenarios against
// the live handler.
func TestConformanceClientAPI(t *testing.T) {
	s := readConfSpec(t)
	name, _ := startFirstRunServer(t)
	id := idOf(name)
	const gone = "z-000000000000"

	checks := []confCheck{
		{"GET", "/v1/health", "/v1/health", "", 200, "Health"},
		{"GET", "/v1/workspaces", "/v1/workspaces", "", 200, "WorkspaceList"},
		{"GET", "/v1/overview", "/v1/overview", "", 200, "Overview"},
		{"GET", "/v1/workspaces/{id}", "/v1/workspaces/" + id, "", 200, "Workspace"},
		{"GET", "/v1/workspaces/{id}", "/v1/workspaces/" + gone, "", 404, ""},
		{"POST", "/v1/workspaces/{id}/rename", "/v1/workspaces/" + id + "/rename", `{"bogus":1}`, 400, ""},
		{"POST", "/v1/workspaces/{id}/rename", "/v1/workspaces/" + gone + "/rename", `{"name":"x"}`, 404, ""},
		{"POST", "/v1/workspaces/{id}/up", "/v1/workspaces/" + id + "/up", `{"bogus":1}`, 400, ""},
		{"POST", "/v1/workspaces/{id}/up", "/v1/workspaces/" + gone + "/up", `{}`, 404, ""},
		{"GET", "/v1/workspaces/{id}/logs", "/v1/workspaces/" + gone + "/logs", "", 404, ""},
		{"GET", "/v1/workspaces/{id}/status", "/v1/workspaces/" + gone + "/status", "", 404, ""},
		{"GET", "/v1/operations/{id}", "/v1/operations/" + gone, "", 404, ""},
		{"POST", "/v1/operations/{id}/confirm", "/v1/operations/" + gone + "/confirm", `{"answer":"no"}`, 404, ""},
		{"POST", "/v1/operations/{id}/confirm", "/v1/operations/" + gone + "/confirm", `{"answer":"maybe"}`, 400, ""},
	}
	for _, c := range checks {
		var r io.Reader
		if c.body != "" {
			r = strings.NewReader(c.body)
		}
		checkAnswer(t, s, c, call(t, c.method, c.concrete, r, nil))
	}

	// up starts: 202 with an Operation, which then reads back as 200 with the
	// Operation's required fields.
	w := call(t, "POST", "/v1/workspaces/"+id+"/up", strings.NewReader(`{}`), nil)
	checkAnswer(t, s, confCheck{"POST", "/v1/workspaces/{id}/up", "/v1/workspaces/" + id + "/up", `{}`, 202, "Operation"}, w)
	var op Operation
	if err := json.Unmarshal(w.Body.Bytes(), &op); err != nil || op.ID == "" {
		t.Fatalf("up: no operation id: %s", w.Body.String())
	}
	w = call(t, "GET", "/v1/operations/"+op.ID, nil, nil)
	checkAnswer(t, s, confCheck{"GET", "/v1/operations/{id}", "/v1/operations/" + op.ID, "", 200, "Operation"}, w)
}

// TestConformanceRouterAnswers: the answers no operation declares carry their
// documented codes: 403 for a browser Origin, 405 for a wrong method.
func TestConformanceRouterAnswers(t *testing.T) {
	isolateHome(t)
	w := call(t, "GET", "/v1/health", nil, map[string]string{"Origin": "http://x.example"})
	if w.Code != http.StatusForbidden || errOf(t, w).Code != codeBrowser {
		t.Fatalf("Origin: %d %s", w.Code, w.Body.String())
	}
	w = call(t, "DELETE", "/v1/health", nil, nil)
	if w.Code != http.StatusMethodNotAllowed || errOf(t, w).Code != codeMethod {
		t.Fatalf("method: %d %s", w.Code, w.Body.String())
	}
}
