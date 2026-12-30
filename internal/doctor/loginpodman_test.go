package doctor

import (
	"strings"
	"testing"
)

func TestLoginConfProblem(t *testing.T) {
	ok := "[engine]\nhelper_binaries_dir = [\"/usr/local/bin\"]\n"
	if p := LoginConfProblem(ok, true); p != "" {
		t.Errorf("configured file: %q", p)
	}
	if p := LoginConfProblem("", false); !strings.Contains(p, "containers.conf") || !strings.Contains(p, "sudo zero install --podman") {
		t.Errorf("missing file must name the fix: %q", p)
	}
	if p := LoginConfProblem("[engine]\n", true); !strings.Contains(p, "helper_binaries_dir") {
		t.Errorf("file without helpers: %q", p)
	}
}

func TestLoginPolicyProblem(t *testing.T) {
	if p := LoginPolicyProblem(true); p != "" {
		t.Errorf("an existing policy is the user's and is not judged: %q", p)
	}
	if p := LoginPolicyProblem(false); !strings.Contains(p, "policy.json") || !strings.Contains(p, "fix:") {
		t.Errorf("missing policy must name the fix: %q", p)
	}
}

func TestLoginLingerAndSocket(t *testing.T) {
	if p := LoginLingerProblem("alice", true); p != "" {
		t.Errorf("linger on: %q", p)
	}
	if p := LoginLingerProblem("alice", false); !strings.Contains(p, "sudo loginctl enable-linger alice") {
		t.Errorf("linger off must print the command with the user: %q", p)
	}
	if p := LoginSocketProblem(true); p != "" {
		t.Errorf("socket active: %q", p)
	}
	if p := LoginSocketProblem(false); !strings.Contains(p, "systemctl --user enable --now podman.socket") {
		t.Errorf("socket off: %q", p)
	}
}

func TestPasstProblem(t *testing.T) {
	if p := PasstProblem(true); p != "" {
		t.Errorf("passt found: %q", p)
	}
	if p := PasstProblem(false); !strings.Contains(p, "sudo uniget install passt") {
		t.Errorf("passt missing: %q", p)
	}
}
