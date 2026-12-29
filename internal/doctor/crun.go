package doctor

import (
	"regexp"
	"strings"
)

// CrunMinVersion is the first crun that builds images on Ubuntu 24.04 (crun
// 1.14.1 fails with "unknown version specified"; runc works).
var CrunMinVersion = [2]int{1, 15}

var versionRe = regexp.MustCompile(`(\d+)\.(\d+)(?:\.(\d+))?`)

// CrunProblem warns when podman's OCI runtime is crun older than 1.15. It
// returns "" when the runtime is not crun, the version is at least 1.15, or
// the version cannot be read (no guess is a warning). version is the
// runtime's version string, for example "1.14.1" or "crun version 1.14.1".
func CrunProblem(runtime, version string) string {
	if runtime != "crun" {
		return ""
	}
	m := versionRe.FindStringSubmatch(version)
	if m == nil {
		return ""
	}
	major, minor := atoi(m[1]), atoi(m[2])
	if major > CrunMinVersion[0] || (major == CrunMinVersion[0] && minor >= CrunMinVersion[1]) {
		return ""
	}
	return "podman uses crun " + strings.TrimSpace(m[0]) + "; crun below 1.15 fails building images (unknown version specified on Ubuntu 24.04); fix: set runtime = \"runc\" under [engine] in containers.conf, or upgrade crun to 1.15 or later"
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		n = n*10 + int(c-'0')
	}
	return n
}
