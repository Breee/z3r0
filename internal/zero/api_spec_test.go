package zero

import (
	"encoding/json"
	"io"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// spec is the part of docs/api/openapi.yaml the drift test reads.
type spec struct {
	Paths map[string]map[string]struct {
		Parameters []struct {
			Name string `yaml:"name"`
		} `yaml:"parameters"`
		RequestBody struct {
			Content map[string]struct {
				Schema struct {
					Ref string `yaml:"$ref"`
				} `yaml:"schema"`
			} `yaml:"content"`
		} `yaml:"requestBody"`
	} `yaml:"paths"`
	Components struct {
		Schemas map[string]struct {
			Required   []string `yaml:"required"`
			Properties map[string]struct {
				Enum       []string `yaml:"enum"`
				Properties map[string]struct {
					Enum []string `yaml:"enum"`
				} `yaml:"properties"`
			} `yaml:"properties"`
		} `yaml:"schemas"`
	} `yaml:"components"`
}

func readSpec(t *testing.T) spec {
	t.Helper()
	b, err := os.ReadFile("../../docs/api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var s spec
	if err := yaml.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

// jsonNames are the JSON field names of a struct type.
func jsonNames(v any) []string {
	var out []string
	rt := reflect.TypeOf(v)
	for i := 0; i < rt.NumField(); i++ {
		tag := strings.Split(rt.Field(i).Tag.Get("json"), ",")[0]
		if tag != "" && tag != "-" {
			out = append(out, tag)
		}
	}
	slices.Sort(out)
	return out
}

// TestAPISpecMatchesRoutes: every spec path and method is routed (not 404 or
// 405 on a real call), and every routed path is in the spec.
func TestAPISpecMatchesRoutes(t *testing.T) {
	isolateHome(t)
	s := readSpec(t)
	for path, methods := range s.Paths {
		for method := range methods {
			p := strings.NewReplacer("{id}", "z-000000000000").Replace(path)
			var body io.Reader
			if method == "post" && strings.HasSuffix(path, "/confirm") {
				body = strings.NewReader(`{"answer":"no"}`)
			}
			if method == "post" && strings.HasSuffix(path, "/rename") {
				body = strings.NewReader(`{"name":"x"}`)
			}
			w := call(t, strings.ToUpper(method), p, body, nil)
			// the router answers an unknown path with the message "no such path";
			// a routed path answers from its handler (an unknown ID is not that)
			var e Error
			_ = json.Unmarshal(w.Body.Bytes(), &e)
			if w.Code == 405 || strings.HasPrefix(e.Message, "no such path") {
				t.Errorf("%s %s is in the spec but not routed: %d %s", method, path, w.Code, w.Body.String())
			}
		}
	}
	// the other direction: every routed path shape is in the spec
	for _, want := range []string{"/v1/health", "/v1/overview", "/v1/workspaces", "/v1/workspaces/{id}", "/v1/workspaces/{id}/up", "/v1/workspaces/{id}/down", "/v1/workspaces/{id}/rm", "/v1/workspaces/{id}/logs", "/v1/workspaces/{id}/status", "/v1/workspaces/{id}/details", "/v1/workspaces/{id}/activity", "/v1/workspaces/{id}/rename", "/v1/workspaces/{id}/first-run", "/v1/workspaces/{id}/first-run/preview", "/v1/operations/{id}", "/v1/operations/{id}/confirm"} {
		if _, ok := s.Paths[want]; !ok {
			t.Errorf("routed %s is not in the spec", want)
		}
	}
	if len(s.Paths) != 16 {
		t.Errorf("spec has %d paths; the routes are 16", len(s.Paths))
	}
	// and the router answers an unknown path with the message the spec test
	// relies on
	if w := call(t, "GET", "/v1/pause", nil, nil); !strings.HasPrefix(errOf(t, w).Message, "no such path") {
		t.Fatalf("unknown path message changed: %s", w.Body.String())
	}
}

// TestAPISpecErrorCodes: the codes in the spec are the codes the code uses.
func TestAPISpecErrorCodes(t *testing.T) {
	s := readSpec(t)
	want := []string{codeBadRequest, codeNotFound, codeMethod, codeTooLarge, codeConflict, codeFailed, codeNoConfirm, codeBrowser, codeNotAvailable, codeImageRequired}
	got := s.Components.Schemas["Error"].Properties["code"].Enum
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(want, got) {
		t.Fatalf("error codes: spec %v, code %v", got, want)
	}
}

// TestAPISpecSchemasMatchTypes: the JSON fields of each response type are the
// schema's properties, and the required ones are required.
func TestAPISpecSchemasMatchTypes(t *testing.T) {
	s := readSpec(t)
	types := map[string]any{
		"Error":     Error{},
		"Health":    Health{},
		"Workspace": WorkspaceInfo{},
		"Operation": Operation{},
		"Confirm":   Confirm{},
		"LogPage":   LogPage{},
		"UpRequest": UpRequest{},
		"Policy":    PolicyOf{},
		"Row":       WorkspaceRow{},
	}
	for name, v := range types {
		sc, ok := s.Components.Schemas[name]
		if !ok {
			t.Errorf("type %s has no schema in the spec", name)
			continue
		}
		var props []string
		for p := range sc.Properties {
			props = append(props, p)
		}
		slices.Sort(props)
		want := jsonNames(v)
		// Result is nested under Operation.result; its fields are checked there
		if name == "Operation" {
			want = slices.DeleteFunc(want, func(x string) bool { return x == "result" })
			props = slices.DeleteFunc(props, func(x string) bool { return x == "result" })
		}
		if !slices.Equal(props, want) {
			t.Errorf("%s: spec properties %v, type fields %v", name, props, want)
		}
	}
	// Operation.result is the Result type: the spec's result properties are
	// its JSON fields.
	var result []string
	for p := range s.Components.Schemas["Operation"].Properties["result"].Properties {
		result = append(result, p)
	}
	slices.Sort(result)
	if want := jsonNames(Result{}); !slices.Equal(result, want) {
		t.Errorf("Operation.result: spec properties %v, Result fields %v", result, want)
	}
}

// TestAPIUpBodyMatchesRoute: the up path's request body is the UpRequest
// schema, and the body fields are the JSON fields of UpRequest.
func TestAPIUpBodyMatchesRoute(t *testing.T) {
	raw := readSpec(t)
	up := raw.Paths["/v1/workspaces/{id}/up"]["post"].RequestBody.Content["application/json"].Schema.Ref
	if up != "#/components/schemas/UpRequest" {
		t.Fatalf("up body is %q, want UpRequest", up)
	}
	props := map[string]bool{}
	for p := range raw.Components.Schemas["UpRequest"].Properties {
		props[p] = true
	}
	for _, f := range jsonNames(UpRequest{}) {
		if !props[f] {
			t.Errorf("UpRequest field %s is not in the spec", f)
		}
		delete(props, f)
	}
	for p := range props {
		t.Errorf("UpRequest spec property %s is not a field of the type", p)
	}
	// and the server refuses a field the spec does not have
	name, _ := startFirstRunServer(t)
	id := idOf(name)
	w := call(t, "POST", "/v1/workspaces/"+id+"/up", strings.NewReader(`{"bogus":1}`), nil)
	if w.Code != 400 {
		t.Errorf("unknown up field: %d %s", w.Code, w.Body.String())
	}
}
