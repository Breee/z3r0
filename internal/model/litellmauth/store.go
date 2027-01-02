package litellmauth

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Session is what zero keeps per LiteLLM endpoint: the public client id and
// the refresh token. The access token is never stored; it is obtained by a
// refresh when needed. The refresh token is the credential (Z-INV-4).
type Session struct {
	Endpoint     string `json:"endpoint"`
	ClientID     string `json:"client_id"`
	RefreshToken string `json:"refresh_token"`
}

// Storage says where the session lives: the OS keyring (default, like the
// GitLab login through glab) or a plain 0600 file (only with --insecure-storage).
type Storage string

const (
	Keyring Storage = "keyring"
	File    Storage = "file"
)

// ErrNoKeyring means the keyring was asked for and cannot be used. zero never
// falls back to the file on its own.
var ErrNoKeyring = errors.New("the OS keyring is not reachable (secret-tool, from libsecret-tools, needs a running secret service)")

const service = "zero-litellm"

// secretTool runs secret-tool. A variable so tests can answer it.
var secretTool = func(stdin string, args ...string) (string, error) {
	cmd := exec.Command("secret-tool", args...)
	cmd.Stdin = strings.NewReader(stdin)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		se := &toolError{stderr: strings.TrimSpace(errb.String()), code: -1}
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			se.code = ee.ExitCode()
		}
		return out.String(), se
	}
	return out.String(), nil
}

// toolError is a failed secret-tool run: its exit status and stderr. It is an
// ErrNoKeyring, so callers that only ask whether the keyring works still do.
type toolError struct {
	code   int
	stderr string
}

func (e *toolError) Error() string {
	return fmt.Sprintf("%v: %s", ErrNoKeyring, e.stderr)
}

func (e *toolError) Unwrap() error { return ErrNoKeyring }

// clearNoMatch is secret-tool's answer to clearing an item that is not there:
// exit status 1 with nothing on stderr (libsecret returns FALSE, no error).
func clearNoMatch(err error) bool {
	var te *toolError
	return errors.As(err, &te) && te.code == 1 && te.stderr == ""
}

// Save writes the session to the chosen storage. A keyring failure is an error.
func Save(st Storage, dir string, s Session) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	switch st {
	case Keyring:
		if _, err := secretTool(string(b), "store", "--label=zero LiteLLM "+s.Endpoint, "service", service, "account", s.Endpoint); err != nil {
			return fmt.Errorf("%w; to keep it in a 0600 file instead, add --insecure-storage", err)
		}
		return nil
	case File:
		return writeFile(filePath(dir, s.Endpoint), b)
	}
	return fmt.Errorf("unknown storage %q", st)
}

// Load reads the session for endpoint from the chosen storage.
func Load(st Storage, dir, endpoint string) (Session, error) {
	var s Session
	var raw string
	switch st {
	case Keyring:
		out, err := secretTool("", "lookup", "service", service, "account", endpoint)
		if err != nil {
			return s, fmt.Errorf("no LiteLLM sign-in for %s (%w); sign in: zero auth login litellm --endpoint %s", endpoint, err, endpoint)
		}
		raw = out
	case File:
		b, err := os.ReadFile(filePath(dir, endpoint))
		if err != nil {
			return s, fmt.Errorf("no LiteLLM sign-in for %s; sign in: zero auth login litellm --endpoint %s --insecure-storage", endpoint, endpoint)
		}
		raw = string(b)
	}
	if err := json.Unmarshal([]byte(raw), &s); err != nil || s.RefreshToken == "" {
		return Session{}, fmt.Errorf("stored LiteLLM sign-in for %s is unreadable; sign in again", endpoint)
	}
	return s, nil
}

// Delete removes the session for endpoint. Nothing stored is not an error; a
// keyring that fails to clear is one, because the refresh token would remain.
func Delete(st Storage, dir, endpoint string) error {
	switch st {
	case Keyring:
		if _, err := secretTool("", "clear", "service", service, "account", endpoint); err != nil && !clearNoMatch(err) {
			return fmt.Errorf("the keyring did not clear the sign-in for %s: %w", endpoint, err)
		}
		return nil
	case File:
		if err := os.Remove(filePath(dir, endpoint)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// PlaintextFor reports whether a file-stored session exists for endpoint.
// zero doctor reports it the way it reports a plain-text glab login.
func PlaintextFor(dir, endpoint string) bool {
	_, err := os.Stat(filePath(dir, endpoint))
	return err == nil
}

func filePath(dir, endpoint string) string {
	r := strings.NewReplacer("https://", "", "http://", "", "/", "_", ":", "_")
	return filepath.Join(dir, "litellm-"+r.Replace(endpoint)+".json")
}

func writeFile(p string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// Resolve is where the sign-in for endpoint is kept: the plain-text file when
// one was written with --insecure-storage, else the keyring. The file is the
// record of that choice, so status and the model path read what login wrote.
func Resolve(dir, endpoint string) Storage {
	if PlaintextFor(dir, endpoint) {
		return File
	}
	return Keyring
}

// KeyringSet stores val in the OS keyring under service and account. A
// failure is an error: nothing falls back to a file (ADR 0110 keeps MCP
// sign-ins in the keyring only).
func KeyringSet(service, account, label, val string) error {
	if _, err := secretTool(val, "store", "--label="+label, "service", service, "account", account); err != nil {
		return err
	}
	return nil
}

// KeyringGet reads the value stored under service and account.
func KeyringGet(service, account string) (string, error) {
	return secretTool("", "lookup", "service", service, "account", account)
}

// KeyringClear removes the value under service and account; nothing stored is
// not an error.
func KeyringClear(service, account string) error {
	if _, err := secretTool("", "clear", "service", service, "account", account); err != nil && !clearNoMatch(err) {
		return err
	}
	return nil
}
