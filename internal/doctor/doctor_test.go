package doctor

import (
	"strings"
	"testing"
)

func TestDriverProblem(t *testing.T) {
	for _, c := range []struct {
		rt, drv, want string
	}{
		{"podman", "podman", ""},
		{"podman", "docker", "compute driver docker, want podman; run: sudo zero install --podman"},
		{"docker-rootless", "docker", ""},
		{"docker-rootless", "podman", "compute driver podman, want docker; run: sudo zero install --docker-rootless"},
		{"docker", "docker", ""},
		{"docker", "vm", "compute driver vm, want docker; run: sudo zero install --docker"},
		{"vm", "vm", ""},
		{"vm", "podman", "compute driver podman, want vm; run: sudo zero install --vm"},
	} {
		if got := DriverProblem(c.rt, c.drv); got != c.want {
			t.Errorf("DriverProblem(%q, %q) = %q, want %q", c.rt, c.drv, got, c.want)
		}
	}
}

func TestDoctorLines(t *testing.T) {
	for remote, want := range map[string]string{
		"":                                "has no origin",
		"/srv/git/x.git":                  "is not on GitLab",
		"git@github.com:Breee/z3r0.git\n": "github.com:Breee/z3r0.git is not on GitLab",
		"https://git.example.org/a/b.git": "glab auth login --hostname git.example.org",
		"\x1b[2Jgit@github.com:a/b.git":   "",
	} {
		got := NoForgeHere(remote)
		if !strings.Contains(got, want) || strings.ContainsRune(got, 0x1b) || !strings.Contains(got, "cannot push") {
			t.Errorf("NoForgeHere(%q) = %q", remote, got)
		}
	}
}
