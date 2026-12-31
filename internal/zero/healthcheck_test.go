package zero

import (
	"strings"
	"testing"
)

// A zero-cp of this build passes the health check.
func TestCheckHealthAcceptsMatchingBuild(t *testing.T) {
	if err := checkHealth(Health{APIVersion: APIVersion, ZeroVersion: Version()}); err != nil {
		t.Fatalf("a matching zero-cp was refused: %v", err)
	}
}

// A zero-cp of another build is refused with the command that replaces it.
// The CLI never restarts or starts zero-cp, so the refusal names the command.
func TestCheckHealthRefusesOtherBuildWithCommand(t *testing.T) {
	err := checkHealth(Health{APIVersion: APIVersion, ZeroVersion: "0ldbuild"})
	if err == nil {
		t.Fatal("a zero-cp of another build was accepted")
	}
	msg := err.Error()
	if !strings.Contains(msg, `zero-cp runs build "0ldbuild"`) || !strings.Contains(msg, "sudo zero install") {
		t.Fatalf("refusal does not name the build and the command: %v", err)
	}
}

// Another API version is refused as before.
func TestCheckHealthRefusesOtherAPI(t *testing.T) {
	err := checkHealth(Health{APIVersion: "0", ZeroVersion: Version()})
	if err == nil || !strings.Contains(err.Error(), "speaks API") {
		t.Fatalf("want an API refusal, got %v", err)
	}
}
