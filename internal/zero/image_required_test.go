package zero

import (
	"errors"
	"io"
	"testing"

	"github.com/Breee/z3r0/internal/ops"
)

// An approved image that the request does not carry is answered as
// image_required: the server runs no podman build or pull for it (ADR 0096,
// addendum). The client prepares the image and sends it.
func TestUpApprovedWithoutImageRefIsImageRequired(t *testing.T) {
	isolateHome(t)
	var ran []string
	runCmdHook = func(args []string) { ran = append(ran, args...) }
	defer func() { runCmdHook = nil }()
	s := &Sandbox{Name: "z-aaaaaaaaaaaa", Workspace: "app", State: t.TempDir(), Image: "ghcr.io/x/y:1"}
	// the yes was given before: the approval is on record
	s.Approve = true
	if err := s.recordImageApproval(); err != nil {
		t.Fatal(err)
	}
	s.Approve = false
	asked := false
	err := s.upAsk(UpRequest{}, func(string, []string) bool { asked = true; return true }, io.Discard)
	if !errors.Is(err, errImageRequired) {
		t.Fatalf("up with an approved image and no imageRef: %v, want image_required", err)
	}
	if asked {
		t.Fatal("an approved image was asked again")
	}
	if len(ran) > 0 {
		t.Fatalf("the server ran podman for an image it was not sent: %v", ran)
	}
}

// The code of that failure is image_required, the code the client acts on.
func TestImageRequiredErrorCode(t *testing.T) {
	var coded interface{ ErrorCode() string }
	if !errors.As(errImageRequired, &coded) || coded.ErrorCode() != codeImageRequired {
		t.Fatalf("image_required has code %v", coded)
	}
	if codeImageRequired != "image_required" {
		t.Fatalf("code is %q", codeImageRequired)
	}
	_ = ops.Failed
}
