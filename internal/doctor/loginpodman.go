package doctor

import (
	"strings"
)

// The login user's podman (ADR 0102). `zero install --podman` sets these up
// for the login user, and `zero doctor` checks them. Every fix is a command.
const (
	LoginConfFix   = "sudo zero install --podman (it asks before it writes the file)"
	LoginPolicyFix = "sudo zero install --podman (it asks before it writes a policy that accepts every image)"
	LoginLingerFix = "sudo loginctl enable-linger USER"
	LoginSocketFix = "systemctl --user enable --now podman.socket"
	PasstFix       = "sudo uniget install passt"
)

// LoginConfProblem says why the login user's containers.conf is not usable, or
// "". An absent file is a problem; a file without helper_binaries_dir is too,
// because podman would then take the distribution's helpers before uniget's.
func LoginConfProblem(conf string, exists bool) string {
	if !exists {
		return "no ~/.config/containers/containers.conf (podman's helpers from uniget are not found); fix: " + LoginConfFix
	}
	if !strings.Contains(conf, "helper_binaries_dir") {
		return "containers.conf has no helper_binaries_dir; fix: " + LoginConfFix
	}
	return ""
}

// LoginPolicyProblem says why the login user has no image policy, or "".
// zero never writes a policy that disables signature checks by itself; an
// existing file is the user's and is not judged here.
func LoginPolicyProblem(exists bool) string {
	if exists {
		return ""
	}
	return "no ~/.config/containers/policy.json; podman refuses to pull images without it; fix: " + LoginPolicyFix
}

// LoginLingerProblem says why the login user's session does not outlive the
// login, or "". Without it the podman socket stops when the user logs out.
func LoginLingerProblem(user string, linger bool) string {
	if linger {
		return ""
	}
	return "lingering is off for " + user + ", so podman.socket stops at logout; fix: " + strings.Replace(LoginLingerFix, "USER", user, 1)
}

// LoginSocketProblem says why the login user's podman.socket does not run, or "".
func LoginSocketProblem(active bool) string {
	if active {
		return ""
	}
	return "podman.socket is not running for the login user; fix: " + LoginSocketFix
}

// PasstProblem says why rootless podman's network helper is missing, or "".
// passt provides pasta, which rootless podman uses for its network.
func PasstProblem(found bool) string {
	if found {
		return ""
	}
	return "pasta is not in PATH (passt); rootless podman has no network; fix: " + PasstFix
}
