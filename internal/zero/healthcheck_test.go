package zero

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeHealth serves /v1/health with the given build on the API socket.
func fakeHealth(t *testing.T, zeroVersion string) {
	t.Helper()
	isolateHome(t)
	sock, err := SocketPath()
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/health", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(Health{APIVersion: APIVersion, ZeroVersion: zeroVersion})
	})
	mux.HandleFunc("/v1/workspaces", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"items": []WorkspaceInfo{}})
	})
	serveUnix(t, sock, mux)
}

// Every read and write refuses a zero-cp of another build, before the request.
func TestReadRefusesOtherBuild(t *testing.T) {
	fakeHealth(t, "0ldbuild")
	_, err := apiDo("GET", "/v1/workspaces", nil, &struct{}{})
	if err == nil || !strings.Contains(err.Error(), `zero-cp runs build "0ldbuild"`) || !strings.Contains(err.Error(), "sudo zero install") {
		t.Fatalf("a read was not refused with the build and the command: %v", err)
	}
}

// A matching build reads normally.
func TestReadAcceptsMatchingBuild(t *testing.T) {
	fakeHealth(t, Version())
	var l struct{ Items []WorkspaceInfo }
	if _, err := apiDo("GET", "/v1/workspaces", nil, &l); err != nil {
		t.Fatalf("a matching zero-cp was refused: %v", err)
	}
}

// doctor reports the mismatch as a failing line with the fix; it does not refuse.
func TestDoctorReportsOtherBuild(t *testing.T) {
	fakeHealth(t, "0ldbuild")
	p := zeroCPBuildProblem()
	if !strings.Contains(p, `zero-cp runs build "0ldbuild"`) || !strings.Contains(p, "sudo zero install") {
		t.Fatalf("doctor's build line lacks the build or the fix: %q", p)
	}
}

// doctor's build line passes for this build.
func TestDoctorAcceptsMatchingBuild(t *testing.T) {
	fakeHealth(t, Version())
	if p := zeroCPBuildProblem(); p != "" {
		t.Fatalf("a matching build is a problem: %q", p)
	}
}

// Another API version is refused, with the same command.
func TestCheckHealthRefusesOtherAPI(t *testing.T) {
	err := checkHealth(Health{APIVersion: "0", ZeroVersion: Version()})
	if err == nil || !strings.Contains(err.Error(), "speaks API") || !strings.Contains(err.Error(), "sudo zero install") {
		t.Fatalf("want an API refusal with the command, got %v", err)
	}
}

// serveUnix serves mux on the unix socket sock until the test ends.
func serveUnix(t *testing.T, sock string, mux *http.ServeMux) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(sock), 0o700); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
}
