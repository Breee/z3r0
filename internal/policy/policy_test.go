package policy

import (
	"fmt"
	"testing"
)

func TestWidened(t *testing.T) {
	pol := func(hosts, caps []string) *Policy {
		p := &Policy{Capabilities: caps}
		p.Network.Allow = hosts
		return p
	}
	old := pol([]string{"a.example"}, []string{"git.read", "git.push"})
	if w := Widened(old, pol(nil, []string{"git.read"})); len(w) != 0 {
		t.Errorf("narrowing reported as widening: %v", w)
	}
	if w := Widened(old, pol([]string{"a.example"}, []string{"git.push", "git.read"})); len(w) != 0 {
		t.Errorf("same policy reported as widening: %v", w)
	}
	w := Widened(old, pol([]string{"a.example", "b.example"}, []string{"git.read", "gitlab.mr.create"}))
	if fmt.Sprint(w) != "[network b.example capability gitlab.mr.create]" {
		t.Errorf("widened = %v", w)
	}
}

// TestWidenedToolsAndImage: a new tool and a changed image widen; the image
// line shows old -> new; removing a tool, or going back to the dev image, is
// not a widening of the tools.
func TestWidenedToolsAndImage(t *testing.T) {
	base := func(tools []string, img string) *Policy {
		p := &Policy{Capabilities: []string{"git.read"}, Tools: tools, Image: img}
		return p
	}
	old := base([]string{"list_issues"}, "")
	if w := Widened(old, base(nil, "")); len(w) != 0 {
		t.Errorf("removing a tool reported as widening: %v", w)
	}
	w := Widened(old, base([]string{"list_issues", "create_merge_request"}, ""))
	if fmt.Sprint(w) != "[tool create_merge_request]" {
		t.Errorf("new tool = %v", w)
	}
	w = Widened(old, base([]string{"list_issues"}, "ghcr.io/x/y:1"))
	if fmt.Sprint(w) != "[image (dev image) -> ghcr.io/x/y:1]" {
		t.Errorf("image change = %v", w)
	}
	w = Widened(base(nil, "ghcr.io/x/y:1"), base(nil, "ghcr.io/x/y:2"))
	if fmt.Sprint(w) != "[image ghcr.io/x/y:1 -> ghcr.io/x/y:2]" {
		t.Errorf("image change between two images = %v", w)
	}
}

// TestWidenedBackendUnsetIsDefault: a sandbox approved before sandbox_backend
// was recorded (empty) is the default backend, so naming it is no widening.
// A real change of backend still is.
func TestWidenedBackendUnsetIsDefault(t *testing.T) {
	base := func(backend string) *Policy {
		return &Policy{Capabilities: []string{"git.read"}, SandboxBackend: backend}
	}
	if w := Widened(base(""), base("podman")); len(w) != 0 {
		t.Errorf("unset backend -> podman reported as widening: %v", w)
	}
	if w := Widened(base("podman"), base("")); len(w) != 0 {
		t.Errorf("podman -> unset reported as widening: %v", w)
	}
	w := Widened(base("podman"), base("docker"))
	if fmt.Sprint(w) != "[sandbox_backend podman -> docker]" {
		t.Errorf("backend change = %v", w)
	}
}
