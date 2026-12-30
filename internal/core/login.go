package core

import "io"

// Login is a service the user signs in to once (ADR 0105). zero keeps no
// copy of the user's rights: the sign-in is the user's, kept by the OS keyring
// (default) or, on explicit request, a 0600 file. zero's `zero auth` and
// `zero doctor` both use this one interface. A per-workspace credential is not
// part of it: that is ForgeHost.Mint or ModelProvider.Grant.
type Login interface {
	// Name is the short id: gitlab, litellm.
	Name() string
	// Target is what the user named: the GitLab host or the LiteLLM endpoint.
	Target() string
	// Status is nil when the sign-in works now; otherwise the error names the
	// command that fixes it.
	Status() error
	// Login signs in; out is where a browser address or prompt is printed.
	Login(out io.Writer) error
	// Logout removes the sign-in and revokes it at the service when it can.
	Logout() error
	// Plaintext reports whether the sign-in is kept in a plain-text file.
	// zero doctor reports it (install.md: --insecure-storage).
	Plaintext() bool
}
