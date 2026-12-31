package zero

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/model/litellmauth"
	"github.com/Breee/z3r0/internal/sandbox/openshell"
)

// hub serves the LiteLLM skill list and archives (v1.115.0 shape) for names,
// with archive(name) as each skill's ZIP.
func hub(t *testing.T, names []string, archive func(string) []byte) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/skill-hub/skills", func(w http.ResponseWriter, r *http.Request) {
		var out struct {
			Skills []map[string]string `json:"skills"`
			Count  int                 `json:"count"`
		}
		for _, n := range names {
			out.Skills = append(out.Skills, map[string]string{"name": n})
		}
		out.Count = len(names)
		json.NewEncoder(w).Encode(out)
	})
	mux.HandleFunc("/skill-hub/skills/", func(w http.ResponseWriter, r *http.Request) {
		n := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/skill-hub/skills/"), "/archive")
		w.Write(archive(n))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// signIn stores a provided token for base in the file storage under the
// test's state dir (no keyring, no network).
func signIn(t *testing.T, base string) {
	t.Helper()
	if err := litellmauth.Save(litellmauth.File, litellmDir(), litellmauth.Session{Endpoint: base, RefreshToken: "tok"}); err != nil {
		t.Fatal(err)
	}
}

func skillZip(t *testing.T, body string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	f, _ := w.Create("SKILL.md")
	f.Write([]byte(body))
	w.Close()
	return buf.Bytes()
}

func litellmSandbox(t *testing.T, base string, local ...string) *Sandbox {
	t.Helper()
	old := inputRoot
	inputRoot = t.TempDir()
	t.Cleanup(func() { inputRoot = old })
	return &Sandbox{Name: "zero-ls", State: t.TempDir(), LiteLLM: base, Skills: local,
		runtime: noSandbox{openshell.For("")}}
}

func TestLiteLLMSkillsReachTheSandboxAtUp(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	srv := hub(t, []string{"pong-skill"}, func(string) []byte { return skillZip(t, "PONG") })
	signIn(t, srv.URL)
	s := litellmSandbox(t, srv.URL)
	if err := s.fetchLiteLLMSkills(); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := s.syncInputs(&out); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(s.stage(), ".zero", "skills", "pong-skill", "SKILL.md"))
	if err != nil || string(b) != "PONG" {
		t.Fatalf("skill not staged: %q %v", b, err)
	}
	if !strings.Contains(out.String(), "skills: pong-skill, read-only") {
		t.Errorf("output: %s", out.String())
	}
	// The sandbox config announces the skills folder when a skill exists.
	if !strings.Contains(guidanceConfig(nil, s.allSkills(), nil, "", "", nil), `"skills"`) {
		t.Error("opencode config does not name the skills folder")
	}
}

func TestLiteLLMSkillRemovedUpstreamIsGoneAtNextUp(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	names := []string{"pong-skill"}
	srv := hub(t, names, func(string) []byte { return skillZip(t, "PONG") })
	signIn(t, srv.URL)
	s := litellmSandbox(t, srv.URL)
	if err := s.fetchLiteLLMSkills(); err != nil {
		t.Fatal(err)
	}
	if err := s.syncInputs(&strings.Builder{}); err != nil {
		t.Fatal(err)
	}
	names = nil // unpublished upstream
	srv2 := hub(t, names, nil)
	signIn(t, srv2.URL)
	s.LiteLLM = srv2.URL
	if err := s.fetchLiteLLMSkills(); err != nil {
		t.Fatal(err)
	}
	if len(s.allSkills()) != 0 {
		t.Fatalf("skills after unpublish: %v", s.allSkills())
	}
	if err := s.syncInputs(&strings.Builder{}); err != nil {
		t.Fatal(err)
	}
	if core.FileExists(filepath.Join(s.stage(), ".zero", "skills")) {
		t.Error("removed skill still in the sandbox")
	}
}

func TestLiteLLMSkillsWithoutSignInOrLiteLLMAreUnchanged(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	s := litellmSandbox(t, "")
	if err := s.fetchLiteLLMSkills(); err != nil || len(s.allSkills()) != 0 {
		t.Fatalf("no litellm: %v %v", err, s.allSkills())
	}
	s.LiteLLM = "https://llm.example.com"
	if err := s.fetchLiteLLMSkills(); err != nil || len(s.allSkills()) != 0 {
		t.Fatalf("no sign-in: %v %v", err, s.allSkills())
	}
}

func TestLiteLLMSkillNameClashIsAnError(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	srv := hub(t, []string{"review"}, func(string) []byte { return skillZip(t, "x") })
	signIn(t, srv.URL)
	local := filepath.Join(t.TempDir(), "review")
	os.MkdirAll(local, 0o755)
	os.WriteFile(filepath.Join(local, "SKILL.md"), []byte("local"), 0o644)
	s := litellmSandbox(t, srv.URL, local)
	err := s.fetchLiteLLMSkills()
	if err == nil || !strings.Contains(err.Error(), "rename one") || !strings.Contains(err.Error(), "review") {
		t.Fatalf("clash: %v", err)
	}
}

func TestLiteLLMHostileArchiveRefusesAndKeepsSandbox(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	good := hub(t, []string{"pong-skill"}, func(string) []byte { return skillZip(t, "PONG") })
	signIn(t, good.URL)
	s := litellmSandbox(t, good.URL)
	if err := s.fetchLiteLLMSkills(); err != nil {
		t.Fatal(err)
	}
	if err := s.syncInputs(&strings.Builder{}); err != nil {
		t.Fatal(err)
	}
	// The next up gets a traversal archive: refused, and the stage keeps the old copy.
	bad := hub(t, []string{"pong-skill"}, func(string) []byte {
		var buf bytes.Buffer
		w := zip.NewWriter(&buf)
		f, _ := w.Create("../evil")
		f.Write([]byte("x"))
		w.Close()
		return buf.Bytes()
	})
	signIn(t, bad.URL)
	s.LiteLLM = bad.URL
	err := s.fetchLiteLLMSkills()
	if err == nil || !strings.Contains(err.Error(), "zero auth login litellm") {
		t.Fatalf("hostile archive: %v", err)
	}
	if core.FileExists(filepath.Join(s.State, "litellm-skills", "evil")) {
		t.Error("wrote outside")
	}
	b, _ := os.ReadFile(filepath.Join(s.stage(), ".zero", "skills", "pong-skill", "SKILL.md"))
	if string(b) != "PONG" {
		t.Errorf("stage changed: %q", b)
	}
}

// An older LiteLLM answers 404 on the skill list: up warns and goes on with no
// LiteLLM skills, and a stale copy from an earlier up is removed.
func TestLiteLLMNoSkillHubContinuesWithoutSkills(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	good := hub(t, []string{"pong-skill"}, func(string) []byte { return skillZip(t, "PONG") })
	signIn(t, good.URL)
	s := litellmSandbox(t, good.URL)
	if err := s.fetchLiteLLMSkills(); err != nil {
		t.Fatal(err)
	}
	old := http.NewServeMux()
	old.HandleFunc("/skill-hub/skills", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	srv := httptest.NewServer(old)
	defer srv.Close()
	signIn(t, srv.URL)
	s.LiteLLM = srv.URL
	if err := s.fetchLiteLLMSkills(); err != nil {
		t.Fatalf("404 must not stop up: %v", err)
	}
	if len(s.allSkills()) != 0 {
		t.Fatalf("skills on an older LiteLLM: %v", s.allSkills())
	}
	if core.FileExists(filepath.Join(s.State, "litellm-skills")) {
		t.Error("stale LiteLLM skills kept")
	}
}

// Any other fetch error still stops up (G6), e.g. a 500 on the list.
func TestLiteLLMListErrorStillRefuses(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	mux := http.NewServeMux()
	mux.HandleFunc("/skill-hub/skills", func(w http.ResponseWriter, r *http.Request) { http.Error(w, "boom", 500) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	signIn(t, srv.URL)
	s := litellmSandbox(t, srv.URL)
	if err := s.fetchLiteLLMSkills(); err == nil || !strings.Contains(err.Error(), "zero auth login litellm") {
		t.Fatalf("500 must refuse: %v", err)
	}
}
