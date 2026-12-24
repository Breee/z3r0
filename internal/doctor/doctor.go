// Package doctor holds the pure checks behind `zero doctor`: they take their
// inputs as arguments and only name the fix for a failed check.
package doctor

import (
	"slices"
	"strings"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/forge/gitlab"
)

// runtimeDriver is the compute driver the gateway of each runtime runs.
var runtimeDriver = map[string]string{
	"podman":          "podman",
	"docker-rootless": "docker",
	"docker":          "docker",
	"vm":              "vm",
}

// DriverProblem says what is wrong with the driver a runtime's gateway
// reports: the gateway of a runtime must run that runtime's engine.
func DriverProblem(rt, drv string) string {
	if want := runtimeDriver[rt]; drv != want {
		return "compute driver " + drv + ", want " + want + "; run: sudo zero install --" + rt
	}
	return ""
}

// NotGitlab are hosts for which a glab login is no fix.
var NotGitlab = []string{"github.com", "bitbucket.org", "codeberg.org", "dev.azure.com"}

// NoForgeHere says why a repository has no forge checks. It is no failure of
// the host setup: the sandbox works, the agent cannot push.
func NoForgeHere(remote string) string {
	remote = core.Clean(strings.TrimSpace(remote))
	if remote == "" {
		return "this repository has no origin; the agent cannot push; add one: git remote add origin URL, then: zero rm && zero up"
	}
	host, _, ok := gitlab.ParseRemote(remote)
	if !ok || slices.Contains(NotGitlab, host) {
		return "origin " + remote + " is not on GitLab; the agent cannot push; set a GitLab origin: git remote set-url origin URL, then: zero rm && zero up"
	}
	return "origin is on " + host + " with no GitLab sign-in; the agent cannot push; if it is a GitLab: glab auth login --hostname " + host + " --use-keyring, then: zero rm && zero up. The project settings are not checked until then"
}
