// Package keyring is the one place zero touches the OS keyring: the GitLab
// MR-status read token (ADR 0103) lives here, never in a sandbox state dir.
package keyring

import (
	zkeyring "github.com/zalando/go-keyring"
)

// service is the keyring service name the status token is stored under. The
// user within the service is the forge host, so one token per host.
const service = "zero-gitlab-status-token"

// Set, Get and Delete are variables so a test can fake the OS keyring without
// touching the real one.
var (
	Set    = zkeyring.Set
	Get    = zkeyring.Get
	Delete = zkeyring.Delete
)

// ErrNotFound is Get's error when no token is stored for a host.
var ErrNotFound = zkeyring.ErrNotFound

// MockInit switches the OS keyring to an in-memory store for tests, so
// nothing real is touched.
func MockInit() { zkeyring.MockInit() }

// SetToken stores host's status token.
func SetToken(host, token string) error { return Set(service, host, token) }

// Token reads host's stored status token; "" and ErrNotFound when there is none.
func Token(host string) (string, error) { return Get(service, host) }

// DeleteToken removes host's stored status token, if any. Deleting a token
// that is not there is not an error.
func DeleteToken(host string) error {
	err := Delete(service, host)
	if err == ErrNotFound {
		return nil
	}
	return err
}
