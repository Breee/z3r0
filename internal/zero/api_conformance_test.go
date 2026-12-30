package zero

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
)

// Conformance of the client API (#498). The live handler answers each
// documented operation; the answer must use a status the document declares
// for that operation, an error must carry a code from the document's list and
// a message, and a success body must carry the required fields of the schema
// the document names. The suite must reach every operation and every declared
// response: a gap in the suite fails the test. The real handler is the only
// implementation: a second HTTP server would have no consumer.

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
	origin                       string // a browser Origin to send (the 403 scenario), or ""
}

// checkAnswer asserts one live answer against the spec and records the
// operation and status it reached in covered (key: see coverKey).
func checkAnswer(t *testing.T, s confSpec, c confCheck, w *httptest.ResponseRecorder, covered map[string]bool) {
	t.Helper()
	op, ok := s.Paths[c.tmpl][strings.ToLower(c.method)]
	if !ok {
		t.Fatalf("%s %s is not in the spec", c.method, c.tmpl)
	}
	covered[coverKey(c.method, c.tmpl, w.Code)] = true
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

// coverKey names one declared response: method (lower case), path template, status.
func coverKey(method, tmpl string, code int) string {
	return fmt.Sprintf("%s %s %d", strings.ToLower(method), tmpl, code)
}

// uncovered lists the declared responses no check reached, sorted.
func uncovered(s confSpec, covered map[string]bool) []string {
	var gaps []string
	for tmpl, methods := range s.Paths {
		for method, op := range methods {
			for code := range op.Responses {
				n, _ := strconv.Atoi(code)
				if k := coverKey(method, tmpl, n); !covered[k] {
					gaps = append(gaps, k)
				}
			}
		}
	}
	slices.Sort(gaps)
	return gaps
}

// fakeSandboxCLI puts stub openshell and ssh on PATH: the sandbox of the
// workspace exists and answers, so the reads that need a live sandbox (logs,
// status) take their success paths. The sandbox work itself stays faked
// (startFirstRunServer).
func fakeSandboxCLI(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	stub := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	stub("openshell", `echo "Phase: Ready"`)
	stub("ssh", `printf 'opencode started\nlisten on 41000\n'`)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// waitOp polls an operation until it leaves the states in busy, and returns it.
func waitOp(t *testing.T, id string, busy ...string) Operation {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		var op Operation
		w := call(t, "GET", "/v1/operations/"+id, nil, nil)
		if err := json.Unmarshal(w.Body.Bytes(), &op); err != nil {
			t.Fatalf("operation %s: %s", id, w.Body.String())
		}
		if !slices.Contains(busy, op.State) {
			return op
		}
		if time.Now().After(deadline) {
			t.Fatalf("operation %s still %s", id, op.State)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestConformanceClientAPI runs each documented operation's scenarios against
// the live handler, and fails if a declared response is not reached.
func TestConformanceClientAPI(t *testing.T) {
	s := readConfSpec(t)
	name, _ := startFirstRunServer(t)
	fakeSandboxCLI(t)
	id := idOf(name)
	const gone = "z-000000000000"
	covered := map[string]bool{}
	ask := func(c confCheck) *httptest.ResponseRecorder {
		t.Helper()
		var r io.Reader
		if c.body != "" {
			r = strings.NewReader(c.body)
		}
		var hdr map[string]string
		if c.origin != "" {
			hdr = map[string]string{"Origin": c.origin}
		}
		w := call(t, c.method, c.concrete, r, hdr)
		checkAnswer(t, s, c, w, covered)
		return w
	}
	ws := "/v1/workspaces/" + id

	// reads; each GET also gets a browser Origin, which the router refuses with 403
	ask(confCheck{"GET", "/v1/health", "/v1/health", "", 200, "Health", ""})
	ask(confCheck{"GET", "/v1/health", "/v1/health", "", 403, "", "http://x.example"})
	ask(confCheck{"GET", "/v1/workspaces", "/v1/workspaces", "", 200, "WorkspaceList", ""})
	ask(confCheck{"GET", "/v1/workspaces", "/v1/workspaces", "", 403, "", "http://x.example"})
	ask(confCheck{"GET", "/v1/overview", "/v1/overview", "", 200, "Overview", ""})
	ask(confCheck{"GET", "/v1/overview", "/v1/overview", "", 403, "", "http://x.example"})
	ask(confCheck{"GET", "/v1/workspaces/{id}", ws, "", 200, "Workspace", ""})
	ask(confCheck{"GET", "/v1/workspaces/{id}", "/v1/workspaces/" + gone, "", 404, "", ""})
	ask(confCheck{"GET", "/v1/workspaces/{id}/logs", ws + "/logs", "", 200, "LogPage", ""})
	ask(confCheck{"GET", "/v1/workspaces/{id}/logs", "/v1/workspaces/" + gone + "/logs", "", 404, "", ""})
	ask(confCheck{"GET", "/v1/workspaces/{id}/status", ws + "/status", "", 200, "Status", ""})
	ask(confCheck{"GET", "/v1/workspaces/{id}/status", "/v1/workspaces/" + gone + "/status", "", 404, "", ""})
	ask(confCheck{"GET", "/v1/workspaces/{id}/details", ws + "/details", "", 200, "Details", ""})
	ask(confCheck{"GET", "/v1/workspaces/{id}/details", "/v1/workspaces/" + gone + "/details", "", 404, "", ""})
	ask(confCheck{"GET", "/v1/workspaces/{id}/first-run", ws + "/first-run", "", 200, "FirstRun", ""})
	ask(confCheck{"GET", "/v1/workspaces/{id}/first-run", "/v1/workspaces/" + gone + "/first-run", "", 404, "", ""})
	ask(confCheck{"POST", "/v1/workspaces/{id}/first-run/preview", ws + "/first-run/preview", `{"presets":["Go modules"],"capabilities":["git.read"]}`, 200, "FirstPreview", ""})
	ask(confCheck{"POST", "/v1/workspaces/{id}/first-run/preview", ws + "/first-run/preview", `{"presets":[],"capabilities":["root.everything"]}`, 400, "", ""})
	ask(confCheck{"POST", "/v1/workspaces/{id}/first-run/preview", "/v1/workspaces/" + gone + "/first-run/preview", `{"presets":[],"capabilities":[]}`, 404, "", ""})
	ask(confCheck{"GET", "/v1/workspaces/{id}/activity", ws + "/activity", "", 200, "LogPage", ""})
	ask(confCheck{"GET", "/v1/workspaces/{id}/activity", "/v1/workspaces/" + gone + "/activity", "", 404, "", ""})
	ask(confCheck{"GET", "/v1/operations/{id}", "/v1/operations/" + gone, "", 404, "", ""})

	// up: 400 on a bad body, 404 on an unknown ID, 202 with an Operation that
	// finishes and reads back as 200
	ask(confCheck{"POST", "/v1/workspaces/{id}/up", ws + "/up", `{"bogus":1}`, 400, "", ""})
	ask(confCheck{"POST", "/v1/workspaces/{id}/up", "/v1/workspaces/" + gone + "/up", `{}`, 404, "", ""})
	// approve: the first run is answered by the request, so the operation
	// does not wait for a question (the workspace lock would hold the next steps)
	w := ask(confCheck{"POST", "/v1/workspaces/{id}/up", ws + "/up", `{"approve":true}`, 202, "Operation", ""})
	var op Operation
	if err := json.Unmarshal(w.Body.Bytes(), &op); err != nil || op.ID == "" {
		t.Fatalf("up: no operation id: %s", w.Body.String())
	}
	waitOp(t, op.ID, "running")
	ask(confCheck{"GET", "/v1/operations/{id}", "/v1/operations/" + op.ID, "", 200, "Operation", ""})

	// rename: 400 on a bad body, 404 on an unknown ID, 409 on a name the
	// workspace cannot take, 200 with the renamed workspace
	ask(confCheck{"POST", "/v1/workspaces/{id}/rename", ws + "/rename", `{"bogus":1}`, 400, "", ""})
	ask(confCheck{"POST", "/v1/workspaces/{id}/rename", "/v1/workspaces/" + gone + "/rename", `{"name":"x"}`, 404, "", ""})
	ask(confCheck{"POST", "/v1/workspaces/{id}/rename", ws + "/rename", `{"name":"-bad"}`, 409, "", ""})
	ask(confCheck{"POST", "/v1/workspaces/{id}/rename", ws + "/rename", `{"name":"renamed"}`, 200, "Workspace", ""})

	// down: 404 on an unknown ID, 202 with an Operation
	ask(confCheck{"POST", "/v1/workspaces/{id}/down", "/v1/workspaces/" + gone + "/down", "", 404, "", ""})
	w = ask(confCheck{"POST", "/v1/workspaces/{id}/down", ws + "/down", "", 202, "Operation", ""})
	if err := json.Unmarshal(w.Body.Bytes(), &op); err != nil || op.ID == "" {
		t.Fatalf("down: no operation id: %s", w.Body.String())
	}
	waitOp(t, op.ID, "running")

	// rm: stops in needs_confirmation; a no answer ends it, and a second
	// answer to the same stop is 409
	ask(confCheck{"POST", "/v1/workspaces/{id}/rm", "/v1/workspaces/" + gone + "/rm", "", 404, "", ""})
	w = ask(confCheck{"POST", "/v1/workspaces/{id}/rm", ws + "/rm", "", 202, "Operation", ""})
	if err := json.Unmarshal(w.Body.Bytes(), &op); err != nil || op.ID == "" {
		t.Fatalf("rm: no operation id: %s", w.Body.String())
	}
	if got := waitOp(t, op.ID, "running"); got.State != "needs_confirmation" {
		t.Fatalf("rm: state %s, want needs_confirmation", got.State)
	}
	ask(confCheck{"POST", "/v1/operations/{id}/confirm", "/v1/operations/" + gone + "/confirm", `{"answer":"no"}`, 404, "", ""})
	ask(confCheck{"POST", "/v1/operations/{id}/confirm", "/v1/operations/" + gone + "/confirm", `{"answer":"maybe"}`, 400, "", ""})
	ask(confCheck{"POST", "/v1/operations/{id}/confirm", "/v1/operations/" + op.ID + "/confirm", `{"answer":"no"}`, 202, "Operation", ""})
	ask(confCheck{"POST", "/v1/operations/{id}/confirm", "/v1/operations/" + op.ID + "/confirm", `{"answer":"no"}`, 409, "", ""})
	waitOp(t, op.ID, "running", "needs_confirmation")

	// every declared response of every operation must be reached
	if gaps := uncovered(s, covered); len(gaps) > 0 {
		t.Errorf("the spec declares responses this suite does not reach:\n  %s", strings.Join(gaps, "\n  "))
	}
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
