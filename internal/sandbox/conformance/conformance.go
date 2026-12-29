// Package conformance holds the checks every core.SandboxProvider must pass.
package conformance

import (
	"slices"
	"testing"

	"github.com/Breee/z3r0/internal/core"
)

// Run checks the lifecycle and credential methods of p.
func Run(t *testing.T, p core.SandboxProvider) {
	t.Helper()
	const n = "conf-box"
	state := func() (string, bool) {
		list, err := p.List()
		if err != nil {
			t.Fatalf("List: %v", err)
		}
		for _, s := range list {
			if s.Name == n {
				return s.State, true
			}
		}
		return "", false
	}

	if err := p.Create(core.SandboxSpec{Name: n, Image: "img"}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if s, ok := state(); !ok || s != "running" {
		t.Fatalf("after Create: state %q listed %v, want running", s, ok)
	}
	if err := p.Stop(n); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if s, _ := state(); s != "stopped" {
		t.Fatalf("after Stop: state %q, want stopped", s)
	}
	if err := p.Start(n); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if s, _ := state(); s != "running" {
		t.Fatalf("after Start: state %q, want running", s)
	}
	c := core.Credential{Env: "CONF_TOKEN", Secret: "s3cret", Hosts: []string{"example.com"}, Header: "authorization"}
	if err := p.Bind(n, "conf-cred", c); err != nil {
		t.Fatalf("Bind: %v", err)
	}
	if b, ok := p.(interface{ Bound(string) []string }); ok {
		if !slices.Contains(b.Bound(n), "conf-cred") {
			t.Fatalf("after Bind: the credential is not bound to %s", n)
		}
	}
	if err := p.Unbind(n, "conf-cred"); err != nil {
		t.Fatalf("Unbind: %v", err)
	}
	if b, ok := p.(interface{ Bound(string) []string }); ok {
		if slices.Contains(b.Bound(n), "conf-cred") {
			t.Fatalf("after Unbind: the credential is still bound to %s", n)
		}
	}
	if err := p.Delete(n); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, ok := state(); ok {
		t.Fatal("after Delete: sandbox still listed")
	}
}
