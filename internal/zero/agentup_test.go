package zero

import (
	"io"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/core"
)

// Item 1 (Z-INV-1, Z-INV-2, G8): the agent paths never create or widen a sandbox
// themselves. Each path runs agentUp, which refuses a sandbox that is not up;
// the API's up (with its question, default No) is the only creator. One test per
// path, each with no sandbox: the path must refuse, and must not reach sandboxUp.

// noSandboxRuntime: the sandbox does not exist.
type noSandboxRuntime struct{ core.Runtime }

func (noSandboxRuntime) Exists(string) bool { return false }

func TestAgentPathsRefuseWithoutUpSandbox(t *testing.T) {
	dir, _ := filepathReal(t.TempDir())
	paths := map[string]func(s *Sandbox) error{
		"opencode --web": func(s *Sandbox) error { return s.Web(io.Discard) },
		"code":           func(s *Sandbox) error { return s.Code(io.Discard) },
		"copilot":        func(s *Sandbox) error { return s.Copilot(io.Discard, []string{"-p", "x", "--model", "m/x"}) },
		"claude":         func(s *Sandbox) error { return s.Claude(io.Discard, []string{"--model", "m/x", "-p", "x"}) },
		"run":            func(s *Sandbox) error { return s.Run(io.Discard, []string{"hello"}) },
	}
	for name, run := range paths {
		t.Run(name, func(t *testing.T) {
			s := editorSandbox(t, []string{dir})
			s.runtime = noSandboxRuntime{Runtime: s.runtime}
			s.Models = []string{"m"}
			oldUp := sandboxUp
			made := false
			sandboxUp = func(*Sandbox, io.Writer) (int, error) { made = true; return 0, nil }
			t.Cleanup(func() { sandboxUp = oldUp })
			err := run(s)
			if err == nil || !strings.Contains(err.Error(), "is not up") {
				t.Fatalf("%s without an up sandbox: err = %v, want a refusal that names zero up", name, err)
			}
			if made {
				t.Fatalf("%s created a sandbox itself; only the API's up may", name)
			}
		})
	}
}
