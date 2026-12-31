package litellmskills

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/model/litellmauth"
)

type ent struct {
	name string
	body string
	mode os.FileMode
	link string // symlink target when set
}

func mkzip(t *testing.T, ents ...ent) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, e := range ents {
		h := &zip.FileHeader{Name: e.name}
		if e.link != "" {
			h.SetMode(os.ModeSymlink | 0o777)
		} else if e.mode != 0 {
			h.SetMode(e.mode)
		}
		if strings.HasSuffix(e.name, "/") {
			h.SetMode(os.ModeDir | 0o755)
		}
		f, err := w.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if e.link != "" {
			f.Write([]byte(e.link))
		} else {
			f.Write([]byte(e.body))
		}
	}
	w.Close()
	return buf.Bytes()
}

func ok(body string) ent { return ent{name: "SKILL.md", body: body} }

func TestUnpackGood(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "s")
	z := mkzip(t, ok("hi"), ent{name: "refs/", mode: os.ModeDir | 0o755}, ent{name: "refs/a.md", body: "a", mode: 0o755})
	if err := Unpack(z, dest); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dest, "refs", "a.md"))
	if string(b) != "a" {
		t.Fatalf("content %q", b)
	}
	st, _ := os.Stat(filepath.Join(dest, "refs", "a.md"))
	if st.Mode().Perm()&0o111 != 0 {
		t.Fatalf("execute bit from archive: %v", st.Mode())
	}
}

func TestUnpackRefuses(t *testing.T) {
	big := strings.Repeat("x", MaxFile+1)
	cases := map[string][]byte{
		"traversal":     mkzip(t, ok("x"), ent{name: "../evil", body: "x"}),
		"nested dotdot": mkzip(t, ok("x"), ent{name: "a/../../evil", body: "x"}),
		"absolute":      mkzip(t, ok("x"), ent{name: "/etc/passwd", body: "x"}),
		"backslash":     mkzip(t, ok("x"), ent{name: `a\..\evil`, body: "x"}),
		"drive":         mkzip(t, ok("x"), ent{name: "C:evil", body: "x"}),
		"symlink":       mkzip(t, ok("x"), ent{name: "link", link: "/etc/passwd"}),
		"symlink in":    mkzip(t, ok("x"), ent{name: "d", link: "."}),
		"duplicate":     mkzip(t, ok("x"), ok("y")),
		"no SKILL.md":   mkzip(t, ent{name: "other.md", body: "x"}),
		"SKILL in sub":  mkzip(t, ent{name: "sub/SKILL.md", body: "x"}),
		"too big file":  mkzip(t, ok("x"), ent{name: "big", body: big}),
		"nul":           mkzip(t, ok("x"), ent{name: "a\x00b", body: "x"}),
		"not zip":       []byte("hello"),
	}
	for name, z := range cases {
		dest := filepath.Join(t.TempDir(), "s")
		if err := Unpack(z, dest); err == nil {
			t.Errorf("%s: accepted", name)
		}
		if _, err := os.Lstat(filepath.Join(filepath.Dir(dest), "evil")); err == nil {
			t.Errorf("%s: wrote outside", name)
		}
	}
}

func TestUnpackCaps(t *testing.T) {
	var many []ent
	many = append(many, ok("x"))
	for i := 0; i < MaxEntries; i++ {
		many = append(many, ent{name: "f" + strings.Repeat("a", i%3) + string(rune('a'+i%26)) + itoa(i), body: "x"})
	}
	if err := Unpack(mkzip(t, many...), filepath.Join(t.TempDir(), "s")); err == nil {
		t.Error("too many entries accepted")
	}
	var parts []ent
	parts = append(parts, ok("x"))
	chunk := strings.Repeat("y", MaxFile)
	for i := 0; i < 9; i++ { // 9 x 2 MiB > the 16 MiB total cap
		parts = append(parts, ent{name: "c" + itoa(i), body: chunk})
	}
	if err := Unpack(mkzip(t, parts...), filepath.Join(t.TempDir(), "s")); err == nil {
		t.Error("total over cap accepted")
	}
}

func itoa(i int) string {
	b, _ := json.Marshal(i)
	return string(b)
}

// fakeHub serves the v1.115.0 shape: list pages, archive, 403 for a key.
func fakeHub(t *testing.T, zip []byte, names ...string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/skill-hub/skills", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		type s struct {
			Name string `json:"name"`
		}
		var out struct {
			Skills     []s  `json:"skills"`
			Count      int  `json:"count"`
			NextOffset *int `json:"next_offset"`
		}
		for _, n := range names {
			out.Skills = append(out.Skills, s{n})
		}
		out.Count = len(names)
		json.NewEncoder(w).Encode(out)
	})
	mux.HandleFunc("/skill-hub/skills/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		if !strings.HasSuffix(r.URL.Path, "/archive") {
			http.NotFound(w, r)
			return
		}
		w.Write(zip)
	})
	return httptest.NewServer(mux)
}

func refresher(t *testing.T, base string) *litellmauth.Refresher {
	t.Helper()
	c := &litellmauth.Client{Base: base, HTTP: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	// a provided token: Access returns it as is (no ClientID, no refresh)
	dir := t.TempDir()
	if err := litellmauth.Save(litellmauth.File, dir, litellmauth.Session{Endpoint: base, RefreshToken: "tok"}); err != nil {
		t.Fatal(err)
	}
	return &litellmauth.Refresher{C: c, Storage: litellmauth.File, Dir: dir}
}

func TestPullWritesSkills(t *testing.T) {
	srv := fakeHub(t, mkzip(t, ok("PONG")), "pong-skill")
	defer srv.Close()
	dir := filepath.Join(t.TempDir(), "litellm")
	names, err := Pull(context.Background(), refresher(t, srv.URL), dir)
	if err != nil || len(names) != 1 || names[0] != "pong-skill" {
		t.Fatalf("names=%v err=%v", names, err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "pong-skill", "SKILL.md"))
	if err != nil || string(b) != "PONG" {
		t.Fatalf("SKILL.md %q %v", b, err)
	}
	if _, err := os.Stat(dir + ".new"); err == nil {
		t.Fatal("stage left behind")
	}
}

func TestPullRefusesBadName(t *testing.T) {
	srv := fakeHub(t, mkzip(t, ok("x")), "../up")
	defer srv.Close()
	if _, err := Pull(context.Background(), refresher(t, srv.URL), filepath.Join(t.TempDir(), "l")); err == nil {
		t.Fatal("bad skill name accepted")
	}
}

func TestPullKeepsOldOnBadArchive(t *testing.T) {
	srv := fakeHub(t, mkzip(t, ent{name: "../x", body: "x"}), "pong-skill")
	defer srv.Close()
	dir := filepath.Join(t.TempDir(), "l")
	os.MkdirAll(filepath.Join(dir, "old"), 0o755)
	if _, err := Pull(context.Background(), refresher(t, srv.URL), dir); err == nil {
		t.Fatal("bad archive accepted")
	}
	if _, err := os.Stat(filepath.Join(dir, "old")); err != nil {
		t.Fatal("old copy removed")
	}
}

func TestListRefusesNonAdvancingPage(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/skill-hub/skills", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"skills":[{"name":"a"}],"count":2,"next_offset":0}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	if _, err := List(context.Background(), refresher(t, srv.URL)); err == nil {
		t.Fatal("loop accepted")
	}
}

// TestForbiddenKeyFails: an llm_api key gets 403 on the skill hub (LiteLLM
// v1.115.0, checked live). The fake answers 403 for that token; the pull and
// the list must fail with the status and write nothing.
func TestForbiddenKeyFails(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/skill-hub/skills", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"detail":"Virtual key is not allowed to call this route"}`, http.StatusForbidden)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	r := refresher(t, srv.URL)
	_, err := List(context.Background(), r)
	if err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("want a 403 error, got %v", err)
	}
	dir := filepath.Join(t.TempDir(), "litellm")
	if _, err := Pull(context.Background(), r, dir); err == nil {
		t.Fatal("pull with a forbidden key succeeded")
	}
	if _, err := os.Stat(dir); err == nil {
		t.Fatal("pull wrote a folder for a forbidden key")
	}
}
