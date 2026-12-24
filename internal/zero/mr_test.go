package zero

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/core"
)

// TestMRRefusals: zero mr refuses before any token is minted (#189).
func TestMRRefusals(t *testing.T) {
	ok := MROpts{Title: "Add x", Source: "zero/x", Target: "main"}
	for _, tc := range []struct {
		name  string
		caps  []string
		forge bool
		opts  MROpts
		want  string
	}{
		{"no grant", []string{"git.read"}, true, ok, "does not grant " + core.CapMRCreate},
		{"no title", []string{core.CapMRCreate}, true, MROpts{Source: "a", Target: "main"}, "needs --title"},
		{"blank title", []string{core.CapMRCreate}, true, MROpts{Title: " ", Source: "a", Target: "main"}, "needs --title"},
		{"no source", []string{core.CapMRCreate}, true, MROpts{Title: "t", Target: "main"}, "needs --title"},
		{"no forge", []string{core.CapMRCreate}, false, ok, "no GitLab project"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			s := &Sandbox{Name: "w", State: dir, Caps: tc.caps}
			if tc.forge {
				s.write("forge", "gitlab", 0o600)
				s.write("forge.path", "g/p", 0o600)
			}
			var out bytes.Buffer
			err := s.MR(&out, tc.opts)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if _, statErr := os.Stat(filepath.Join(dir, "forge.minting")); statErr == nil {
				t.Error("a token was minted before the refusal")
			}
		})
	}
}

func TestMRTwoProjectsRefused(t *testing.T) {
	dir := t.TempDir()
	s := &Sandbox{Name: "w", State: dir, Caps: []string{core.CapMRCreate}}
	s.write("forge", "gitlab", 0o600)
	s.write("forge.path", "g/a\ng/b\n", 0o600)
	var out bytes.Buffer
	if err := s.MR(&out, MROpts{Title: "t", Source: "a", Target: "main"}); err == nil || !strings.Contains(err.Error(), "has 2 projects") {
		t.Fatalf("err = %v", err)
	}
}
