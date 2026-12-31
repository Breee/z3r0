package litellmauth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Login runs the native PKCE sign-in: discovery, a public client registered
// for a loopback redirect, the browser sign-in, the code on the loopback, and
// the token exchange. The refresh token is stored before Login returns.
func Login(ctx context.Context, c *Client, st Storage, dir string, out io.Writer) (Session, error) {
	d, err := c.Discover(ctx)
	if err != nil {
		return Session{}, err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return Session{}, fmt.Errorf("litellm: no loopback port for the sign-in: %w", err)
	}
	defer ln.Close()
	redirect := fmt.Sprintf("http://127.0.0.1:%d/callback", ln.Addr().(*net.TCPAddr).Port)
	clientID, err := c.Register(ctx, d, redirect)
	if err != nil {
		return Session{}, err
	}
	ver, err := Verifier()
	if err != nil {
		return Session{}, err
	}
	state := random()
	auth := AuthorizeURL(d, clientID, redirect, state, Challenge(ver))
	fmt.Fprintf(out, "open this address to sign in:\n%s\n", auth)
	openBrowser(auth)

	code, err := waitCode(ctx, ln, state)
	if err != nil {
		return Session{}, err
	}
	t, err := c.Exchange(ctx, d, clientID, redirect, code, ver)
	if err != nil {
		return Session{}, err
	}
	s := Session{Endpoint: c.Base, ClientID: clientID, RefreshToken: t.RefreshToken}
	if err := Save(st, dir, s); err != nil {
		return Session{}, err
	}
	return s, nil
}

// waitCode serves one request on the loopback and returns the code when the
// state matches. Anything else is refused.
func waitCode(ctx context.Context, ln net.Listener, state string) (string, error) {
	type res struct {
		code string
		err  error
	}
	ch := make(chan res, 1)
	srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/callback" || q.Get("state") != state {
			http.Error(w, "sign-in not recognised", http.StatusBadRequest)
			return
		}
		if e := q.Get("error"); e != "" {
			http.Error(w, "sign-in refused", http.StatusBadRequest)
			ch <- res{err: fmt.Errorf("litellm: sign-in refused: %s", e)}
			return
		}
		w.Write([]byte("signed in; you can close this tab\n"))
		ch <- res{code: q.Get("code")}
	})}
	go srv.Serve(ln)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	select {
	case r := <-ch:
		if r.err != nil {
			return "", r.err
		}
		if r.code == "" {
			return "", errors.New("litellm: sign-in gave no code")
		}
		return r.code, nil
	case <-ctx.Done():
		return "", errors.New("litellm: sign-in not finished in 5 minutes")
	}
}

// Refresher gives a valid access token for one endpoint. Refresh tokens are
// single-use: the rotated token is stored before the new access token is used,
// and a process-wide lock per endpoint serialises concurrent refreshes.
type Refresher struct {
	C       *Client
	Storage Storage
	Dir     string
	mu      sync.Mutex
}

var locks sync.Map // endpoint -> *sync.Mutex, shared by all Refreshers in this process

// Access returns a fresh access token and its lifetime in seconds.
func (r *Refresher) Access(ctx context.Context) (string, int, error) {
	if r.Storage == "" {
		r.Storage = Keyring
	}
	lk, _ := locks.LoadOrStore(r.C.Base, &sync.Mutex{})
	lk.(*sync.Mutex).Lock()
	defer lk.(*sync.Mutex).Unlock()
	// Across processes (the CLI and zero-cp) the file lock serialises too, for
	// the keyring as well as the file: a refresh token is single-use, so two
	// processes that both refresh would lose one of them to invalid_grant.
	unlock, err := lockFile(r.Dir, r.C.Base)
	if err != nil {
		return "", 0, err
	}
	defer unlock()
	s, err := Load(r.Storage, r.Dir, r.C.Base)
	if err != nil {
		return "", 0, err
	}
	if s.ClientID == "" {
		// A provided token (--token-file): a bearer, not rotated; used as is.
		return s.RefreshToken, 0, nil
	}
	d, err := r.C.Discover(ctx)
	if err != nil {
		return "", 0, err
	}
	t, err := r.C.Refresh(ctx, d, s.ClientID, s.RefreshToken)
	if err != nil {
		if strings.Contains(err.Error(), "invalid_grant") {
			// Another process may have rotated the token meanwhile: a newer
			// stored token is not dead, so it is kept and used on the next run.
			if cur, lerr := Load(r.Storage, r.Dir, r.C.Base); lerr == nil && cur.RefreshToken != "" && cur.RefreshToken != s.RefreshToken {
				return "", 0, fmt.Errorf("LiteLLM sign-in for %s changed in another process; run the command again", r.C.Base)
			}
			// A reuse or an expired session: the old tokens are dead. Drop them
			// so the next run asks for sign-in instead of retrying.
			_ = Delete(r.Storage, r.Dir, r.C.Base)
			return "", 0, fmt.Errorf("LiteLLM sign-in for %s has ended (%w); sign in again: zero auth login litellm --endpoint %s", r.C.Base, err, r.C.Base)
		}
		return "", 0, err
	}
	s.RefreshToken = t.RefreshToken
	if err := Save(r.Storage, r.Dir, s); err != nil {
		return "", 0, fmt.Errorf("store the rotated token: %w", err)
	}
	return t.AccessToken, t.ExpiresIn, nil
}

// Logout revokes the stored refresh token at the proxy and deletes it locally.
// A failed revoke still deletes the local copy; the error says so.
func Logout(ctx context.Context, c *Client, st Storage, dir string) error {
	s, err := Load(st, dir, c.Base)
	if err != nil {
		return nil // nothing to sign out of
	}
	var rerr error
	if d, err := c.Discover(ctx); err == nil {
		rerr = c.Revoke(ctx, d, s.RefreshToken)
	} else {
		rerr = err
	}
	if derr := Delete(st, dir, c.Base); derr != nil {
		return derr
	}
	if rerr != nil {
		return fmt.Errorf("signed out locally, but the proxy did not confirm the revoke: %w", rerr)
	}
	return nil
}

func random() string {
	b := make([]byte, 16)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// openBrowser opens the sign-in page when a desktop opener exists. The address
// is always printed too, so a headless host can paste it elsewhere.
func openBrowser(u string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", u)
	default:
		cmd = exec.Command("xdg-open", u)
	}
	if cmd.Start() == nil {
		_ = cmd.Process.Release()
	}
}
