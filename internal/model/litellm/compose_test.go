package litellm

import (
	"strings"
	"testing"
)

func TestCompose(t *testing.T) {
	t.Setenv("ZERO_COMPOSE", "")
	if got := strings.Join(Compose(), " "); got != "docker compose" {
		t.Errorf("default: %q", got)
	}
	t.Setenv("ZERO_COMPOSE", "podman compose")
	if got := strings.Join(Compose(), " "); got != "podman compose" {
		t.Errorf("override: %q", got)
	}
	t.Setenv("ZERO_COMPOSE", "true")
	if got := ComposeProblem(); got != "" {
		t.Errorf("command that runs: %q", got)
	}
	t.Setenv("ZERO_COMPOSE", "false")
	if got := ComposeProblem(); !strings.Contains(got, "false does not run") || !strings.Contains(got, "ZERO_COMPOSE") {
		t.Errorf("command that fails: %q", got)
	}
}
