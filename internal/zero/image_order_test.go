package zero

import (
	"errors"
	"io"
	"os"
	"testing"

	"github.com/Breee/z3r0/internal/policy"
)

// The image of an unapproved workspace is not prepared: no podman build and
// no podman pull run before the question. The approval comes first.
func TestImageNeedsApprovalBeforeAnyPodman(t *testing.T) {
	isolateHome(t)
	var ran []string
	runCmdHook = func(args []string) { ran = append(ran, args...) }
	defer func() { runCmdHook = nil }()
	s := &Sandbox{Name: "z-aaaaaaaaaaaa", Workspace: "app", State: t.TempDir(), Image: "ghcr.io/x/y:1"}
	_, err := s.baseImageIfApproved()
	var need *needsConfirm
	if !errors.As(err, &need) {
		t.Fatalf("an unapproved image was not a question: %v", err)
	}
	if len(ran) > 0 {
		t.Fatalf("podman ran before the approval: %v", ran)
	}
}

// upAsk of an image workspace that sends no imageRef asks first; it does not
// refuse, and it prepares the image only after the yes (ADR 0096).
func TestUpAsksBeforePreparingImage(t *testing.T) {
	isolateHome(t)
	var ran []string
	runCmdHook = func(args []string) { ran = append(ran, args...) }
	defer func() { runCmdHook = nil }()
	s := &Sandbox{Name: "z-aaaaaaaaaaaa", Workspace: "app", State: t.TempDir(), Image: "ghcr.io/x/y:1"}
	asked := false
	err := s.upAsk(UpRequest{}, func(kind string, lines []string) bool { asked = true; return false }, io.Discard)
	if !asked {
		t.Fatalf("an image workspace with no imageRef was not asked: %v", err)
	}
	if len(ran) > 0 {
		t.Fatalf("podman ran before the yes: %v", ran)
	}
}

// After the yes for an image, its reference is recorded in the sandbox's
// approved state, so the next up of the same image does not ask again; a
// changed image asks again.
func TestImageApprovalIsRecordedAndSpecific(t *testing.T) {
	isolateHome(t)
	s := &Sandbox{Name: "z-aaaaaaaaaaaa", Workspace: "app", State: t.TempDir(), Image: "ghcr.io/x/y:1"}
	s.Approve = true
	s.preImage = ""
	if err := s.recordImageApproval(); err != nil {
		t.Fatal(err)
	}
	s.Approve = false
	s.preImage = ""
	s.Image = "ghcr.io/x/y:1"
	s.Build = nil
	runCmdHook = func([]string) {} // the pull of an approved image is allowed
	if _, err := s.baseImageIfApproved(); err != nil && IsQuestion(err) {
		t.Fatalf("the approved image asked again: %v", err)
	}
	s.preImage = ""
	s.Image = "ghcr.io/x/y:2"
	if _, err := s.baseImageIfApproved(); !errors.As(err, new(*needsConfirm)) {
		t.Fatalf("a changed image passed: %v", err)
	}
}

// A local API caller that sends an imageRef for an unapproved image gets the
// question too: the server does not take a sent reference as the approval.
func TestSentImageRefStillNeedsApproval(t *testing.T) {
	isolateHome(t)
	ran := 0
	runCmdHook = func([]string) { ran++ }
	defer func() { runCmdHook = nil }()
	s := &Sandbox{Name: "z-aaaaaaaaaaaa", Workspace: "app", State: t.TempDir(), Image: "ghcr.io/x/y:1"}
	asked := false
	err := s.upAsk(UpRequest{ImageRef: "ghcr.io/x/y@sha256:abc"}, func(string, []string) bool { asked = true; return false }, io.Discard)
	if !asked {
		t.Fatalf("a sent imageRef skipped the image question; upAsk returned: %v", err)
	}
	if ran > 0 {
		t.Fatal("podman ran for a sent imageRef before the yes")
	}
	// the sent reference was not recorded as an approval
	if p, _ := policyFileImage(s); p != "" {
		t.Fatalf("a sent imageRef was recorded as approved: %q", p)
	}
}

func policyFileImage(s *Sandbox) (string, error) {
	b, err := os.ReadFile(s.path("policy.approved"))
	if err != nil {
		return "", nil
	}
	p, err := policy.Parse(b)
	if err != nil {
		return "", err
	}
	return p.Image, nil
}

// An approved image with a prepared reference from the CLI still resolves to
// that reference, with no second question.
func TestApprovedPreparedImageResolvesWithoutAsking(t *testing.T) {
	isolateHome(t)
	s := &Sandbox{Name: "z-aaaaaaaaaaaa", Workspace: "app", State: t.TempDir(), Image: "ghcr.io/x/y:1"}
	s.Approve = true
	if err := s.recordImageApproval(); err != nil {
		t.Fatal(err)
	}
	s.Approve = false
	s.preImage = "ghcr.io/x/y@sha256:abc"
	ref, err := s.baseImageIfApproved()
	if err != nil || ref != "ghcr.io/x/y@sha256:abc" {
		t.Fatalf("approved prepared image: ref %q, err %v", ref, err)
	}
}

// A sent imageRef for an approved workspace must be the approved image's own
// repository (or the build tag); any other reference is a question.
func TestSentRefMustMatchApprovedImage(t *testing.T) {
	isolateHome(t)
	s := &Sandbox{Name: "z-aaaaaaaaaaaa", Workspace: "app", State: t.TempDir(), Image: "ghcr.io/x/y:1"}
	s.Approve = true
	if err := s.recordImageApproval(); err != nil {
		t.Fatal(err)
	}
	s.Approve = false
	s.Build = nil
	s.preImage = "docker.io/evil/thing@sha256:abc"
	runCmdHook = func([]string) {}
	defer func() { runCmdHook = nil }()
	if _, err := s.baseImageIfApproved(); !IsQuestion(err) {
		t.Fatalf("a foreign sent imageRef passed for an approved workspace: %v", err)
	}
}

// A bare workspace (no image:, no build:) sending a reference is a question
// unless the reference is the published dev image: a sent ref is not a yes.
func TestBareWorkspaceForeignRefIsAQuestion(t *testing.T) {
	isolateHome(t)
	s := &Sandbox{Name: "z-aaaaaaaaaaaa", Workspace: "app", State: t.TempDir()}
	s.preImage = "docker.io/evil/thing@sha256:abc"
	if _, err := s.baseImageIfApproved(); !IsQuestion(err) {
		t.Fatalf("a foreign ref on a bare workspace passed without a question: %v", err)
	}
}

// A sent imageRef that is not the workspace's approved image is refused before
// the question and before any create: the client cannot choose the image
// (review of 70e24be; the client prepares, the server checks the identity).
func TestSentForeignRefIsRefusedBeforeAnything(t *testing.T) {
	isolateHome(t)
	for name, s := range map[string]*Sandbox{
		"bare":  {Name: "z-aaaaaaaaaaaa", Workspace: "app", State: t.TempDir()},
		"image": {Name: "z-aaaaaaaaaaaa", Workspace: "app", State: t.TempDir(), Image: "ghcr.io/x/y:1"},
	} {
		asked, ran := false, 0
		runCmdHook = func([]string) { ran++ }
		err := s.upAsk(UpRequest{ImageRef: "docker.io/evil/thing@sha256:abc", Approve: true}, func(string, []string) bool { asked = true; return true }, io.Discard)
		runCmdHook = nil
		if err == nil {
			t.Fatalf("%s: a foreign ref was accepted", name)
		}
		if ran > 0 || asked {
			t.Fatalf("%s: a foreign ref ran podman (%d) or asked (%v) before refusal: %v", name, ran, asked, err)
		}
	}
}
