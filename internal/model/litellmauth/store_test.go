package litellmauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// fakeKeyring answers secret-tool from a map, the way the real service does.
func fakeKeyring(t *testing.T, up bool) map[string]string {
	t.Helper()
	m := map[string]string{}
	var mu sync.Mutex
	old := secretTool
	secretTool = func(stdin string, args ...string) (string, error) {
		if !up {
			return "", ErrNoKeyring
		}
		mu.Lock()
		defer mu.Unlock()
		acct := args[len(args)-1]
		switch args[0] {
		case "store":
			m[acct] = stdin
			return "", nil
		case "lookup":
			v, ok := m[acct]
			if !ok {
				return "", ErrNoKeyring
			}
			return v, nil
		case "clear":
			delete(m, acct)
			return "", nil
		}
		return "", errors.New("unknown verb")
	}
	t.Cleanup(func() { secretTool = old })
	return m
}

func TestKeyringIsTheDefaultAndNeverFallsBackToAFile(t *testing.T) {
	dir := t.TempDir()
	fakeKeyring(t, false)
	s := Session{Endpoint: "https://llm.example.com", ClientID: "c", RefreshToken: "r"}
	err := Save(Keyring, dir, s)
	if err == nil || !strings.Contains(err.Error(), "--insecure-storage") {
		t.Fatalf("keyring down: want refusal naming --insecure-storage, got %v", err)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Fatalf("keyring failure wrote a file: %v", ents)
	}
}

func TestKeyringRoundTripStoresNoPlaintextFile(t *testing.T) {
	dir := t.TempDir()
	m := fakeKeyring(t, true)
	s := Session{Endpoint: "https://llm.example.com", ClientID: "c", RefreshToken: "refresh-xyz"}
	if err := Save(Keyring, dir, s); err != nil {
		t.Fatal(err)
	}
	got, err := Load(Keyring, dir, s.Endpoint)
	if err != nil || got.RefreshToken != "refresh-xyz" {
		t.Fatalf("round trip: %+v %v", got, err)
	}
	if PlaintextFor(dir, s.Endpoint) {
		t.Fatal("keyring save reported a plaintext file")
	}
	if len(m) != 1 {
		t.Fatalf("keyring holds %d entries, want 1", len(m))
	}
}

func TestFileStorageIs0600AndReportedAsPlaintext(t *testing.T) {
	dir := t.TempDir()
	s := Session{Endpoint: "https://llm.example.com", ClientID: "c", RefreshToken: "r"}
	if err := Save(File, dir, s); err != nil {
		t.Fatal(err)
	}
	if !PlaintextFor(dir, s.Endpoint) {
		t.Fatal("file storage not reported as plaintext")
	}
	fi, err := os.Stat(filepath.Join(dir, "litellm-llm.example.com.json"))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("file mode %v %v, want 0600", fi.Mode().Perm(), err)
	}
	if err := Delete(File, dir, s.Endpoint); err != nil {
		t.Fatal(err)
	}
	if PlaintextFor(dir, s.Endpoint) {
		t.Fatal("delete left the file")
	}
}

// fakeLiteLLM serves discovery, token, register, revoke and key endpoints.
// rotations counts refreshes; a refresh with an old token is invalid_grant.
func fakeLiteLLM(t *testing.T) (*httptest.Server, *int) {
	t.Helper()
	rot := 0
	var cur = "r0"
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/litellm-cli-auth", func(w http.ResponseWriter, _ *http.Request) {
		json.NewEncoder(w).Encode(Discovery{ContractVersion: 1, Issuer: srv.URL,
			AuthorizationEndpoint: srv.URL + "/authorize", TokenEndpoint: srv.URL + "/token",
			RegistrationEndpoint: srv.URL + "/register", RevocationEndpoint: srv.URL + "/revoke",
			Resource: srv.URL, CodeChallengeMethods: []string{"S256"}})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.Form.Get("refresh_token") != cur {
			w.WriteHeader(400)
			w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		rot++
		cur = "r" + string(rune('0'+rot))
		json.NewEncoder(w).Encode(map[string]any{"access_token": "acc", "refresh_token": cur, "expires_in": 3600})
	})
	mux.HandleFunc("/key/generate", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer acc" {
			w.WriteHeader(401)
			return
		}
		var b map[string]any
		json.NewDecoder(r.Body).Decode(&b)
		if _, ok := b["models"]; !ok {
			w.WriteHeader(400)
			return
		}
		w.Write([]byte(`{"key":"sk-test-minted"}`))
	})
	mux.HandleFunc("/key/delete", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{}`)) })
	mux.HandleFunc("/revoke", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) })
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, &rot
}

func TestRefreshRotatesAndStoresBeforeUse(t *testing.T) {
	srv, rot := fakeLiteLLM(t)
	dir := t.TempDir()
	c, _ := New(srv.URL)
	if err := Save(File, dir, Session{Endpoint: c.Base, ClientID: "cid", RefreshToken: "r0"}); err != nil {
		t.Fatal(err)
	}
	r := &Refresher{C: c, Storage: File, Dir: dir}
	if _, _, err := r.Access(context.Background()); err != nil {
		t.Fatal(err)
	}
	got, _ := Load(File, dir, c.Base)
	if got.RefreshToken != "r1" || *rot != 1 {
		t.Fatalf("stored token %q after %d refresh(es), want r1 after 1", got.RefreshToken, *rot)
	}
}

func TestConcurrentRefreshesSpendOneRotation(t *testing.T) {
	srv, rot := fakeLiteLLM(t)
	dir := t.TempDir()
	c, _ := New(srv.URL)
	if err := Save(File, dir, Session{Endpoint: c.Base, ClientID: "cid", RefreshToken: "r0"}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := &Refresher{C: c, Storage: File, Dir: dir}
			_, _, err := r.Access(context.Background())
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		if e != nil {
			t.Fatalf("serialised refresh failed: %v", e)
		}
	}
	if *rot != 8 {
		t.Fatalf("%d rotations for 8 refreshes, want 8 (each uses the stored token)", *rot)
	}
}

func TestMintSetsModelsAndDeletes(t *testing.T) {
	srv, _ := fakeLiteLLM(t)
	dir := t.TempDir()
	c, _ := New(srv.URL)
	if err := Save(File, dir, Session{Endpoint: c.Base, ClientID: "cid", RefreshToken: "r0"}); err != nil {
		t.Fatal(err)
	}
	r := &Refresher{C: c, Storage: File, Dir: dir}
	key, err := Mint(context.Background(), r, "zero-ws", []string{"fake-model"}, 0)
	if err != nil || key != "sk-test-minted" {
		t.Fatalf("mint: %q %v", key, err)
	}
	if _, err := Mint(context.Background(), r, "zero-ws", nil, 0); err == nil {
		t.Fatal("mint with no models accepted")
	}
	if err := Unmint(context.Background(), r, key); err != nil {
		t.Fatalf("delete: %v", err)
	}
}

func TestReusedRefreshEndsTheSessionLocally(t *testing.T) {
	srv, _ := fakeLiteLLM(t)
	dir := t.TempDir()
	c, _ := New(srv.URL)
	if err := Save(File, dir, Session{Endpoint: c.Base, ClientID: "cid", RefreshToken: "stale"}); err != nil {
		t.Fatal(err)
	}
	r := &Refresher{C: c, Storage: File, Dir: dir}
	_, _, err := r.Access(context.Background())
	if err == nil || !strings.Contains(err.Error(), "sign in again") {
		t.Fatalf("reuse: %v", err)
	}
	if PlaintextFor(dir, c.Base) {
		t.Fatal("dead session kept on disk")
	}
}

func TestProvidedTokenFileMustBe0600(t *testing.T) {
	p := filepath.Join(t.TempDir(), "tok")
	os.WriteFile(p, []byte("sk-user-token\n"), 0o644)
	if _, err := ProvidedFrom(p); err == nil {
		t.Fatal("group/world-readable token file accepted")
	}
	os.Chmod(p, 0o600)
	tok, err := ProvidedFrom(p)
	if err != nil || tok != "sk-user-token" {
		t.Fatalf("0600 file: %q %v", tok, err)
	}
}

// A keyring that refuses to clear is an error: Logout must not report success
// while the refresh token is still in the keyring.
func TestKeyringDeleteErrorSurfaces(t *testing.T) {
	old := secretTool
	t.Cleanup(func() { secretTool = old })
	secretTool = func(stdin string, args ...string) (string, error) {
		if args[0] == "clear" {
			return "", fmt.Errorf("%w: secret service: locked", ErrNoKeyring)
		}
		return "", nil
	}
	if err := Delete(Keyring, t.TempDir(), "https://llm.example.com"); err == nil {
		t.Fatal("a keyring clear that fails was reported as deleted")
	}
}

// secret-tool clear exits 1 with empty stderr when no item matches; that is
// nothing to delete, not an error. Any other failure stays an error.
func TestKeyringClearNoMatchIsNotAnError(t *testing.T) {
	cases := []struct {
		name    string
		err     error
		wantErr bool
	}{
		{"no match (exit 1, empty stderr)", &toolError{code: 1, stderr: ""}, false},
		{"exit 1 with stderr", &toolError{code: 1, stderr: "secret service: locked"}, true},
		{"other exit code", &toolError{code: 2, stderr: ""}, true},
		{"not runnable", &toolError{code: -1, stderr: ""}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			old := secretTool
			t.Cleanup(func() { secretTool = old })
			secretTool = func(stdin string, args ...string) (string, error) {
				if args[0] == "clear" {
					return "", c.err
				}
				return "", nil
			}
			err := Delete(Keyring, t.TempDir(), "https://llm.example.com")
			if (err != nil) != c.wantErr {
				t.Fatalf("Delete err=%v, wantErr=%v", err, c.wantErr)
			}
		})
	}
}

// Against a real secret-tool binary (a fake one on PATH, so no real keyring
// is touched): exit 1 with empty stderr clears fine, anything else fails.
func TestDeleteWithFakeSecretToolBinary(t *testing.T) {
	bin := t.TempDir()
	write := func(body string) {
		if err := os.WriteFile(filepath.Join(bin, "secret-tool"), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	write("exit 1\n")
	if err := Delete(Keyring, t.TempDir(), "https://llm.example.com"); err != nil {
		t.Fatalf("no-match clear (exit 1, empty stderr) failed: %v", err)
	}
	write("echo 'secret service: locked' >&2\nexit 1\n")
	if err := Delete(Keyring, t.TempDir(), "https://llm.example.com"); err == nil {
		t.Fatal("exit 1 with stderr was reported as cleared")
	}
	write("exit 2\n")
	if err := Delete(Keyring, t.TempDir(), "https://llm.example.com"); err == nil {
		t.Fatal("exit 2 was reported as cleared")
	}
}
