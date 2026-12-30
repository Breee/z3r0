package install

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// zeroCPUnit is the zero-cp user unit as install.sh writes it.
func zeroCPUnit(t *testing.T) string {
	t.Helper()
	src, err := os.ReadFile("install.sh")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?s)tee "\$LH/\.config/systemd/user/zero-cp\.service" >/dev/null <<UNIT\n(.*?)\nUNIT\n`).FindSubmatch(src)
	if m == nil {
		t.Fatal("install.sh: no zero-cp.service unit heredoc")
	}
	return string(m[1])
}

// zero-cp runs ssh (upkeep, forge tokens). A mount namespace makes ssh read
// the root-owned /etc/ssh/ssh_config.d as unowned and exit 255 (#402), so the
// unit must not set any directive that creates one. ProtectHostname and
// ProtectKernelLogs also make ssh exit 255 (#403 table).
func TestZeroCPUnitHasNoMountNamespace(t *testing.T) {
	unit := zeroCPUnit(t)
	for _, d := range []string{"PrivateTmp", "ProtectSystem", "ProtectHome", "ReadWritePaths", "ProtectKernelTunables", "ProtectControlGroups", "ProtectHostname", "ProtectKernelLogs"} {
		if strings.Contains(unit, "\n"+d+"=") || strings.HasPrefix(unit, d+"=") {
			t.Errorf("zero-cp unit sets %s: its ssh children fail with 'Bad owner or permissions' (#402)", d)
		}
	}
}

// The directives that do not need a mount namespace stay.
func TestZeroCPUnitKeepsHardening(t *testing.T) {
	unit := zeroCPUnit(t)
	for _, d := range []string{"NoNewPrivileges=yes", "RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6 AF_NETLINK", "LockPersonality=yes", "MemoryDenyWriteExecute=yes", "SystemCallArchitectures=native", "RestrictRealtime=yes"} {
		if !strings.Contains(unit, d) {
			t.Errorf("zero-cp unit lost %s", d)
		}
	}
}

// zero up runs rootless podman as a child of zero-cp (build:, image pull,
// doctor). Any RestrictNamespaces value makes it fail with "cannot set user
// namespace" (probe on a host with the unit's other directives), so the unit
// must not set it.
func TestZeroCPUnitHasNoRestrictNamespaces(t *testing.T) {
	if regexp.MustCompile(`(?m)^RestrictNamespaces=`).MatchString(zeroCPUnit(t)) {
		t.Error("zero-cp unit sets RestrictNamespaces: rootless podman children of zero-cp fail under it")
	}
}

// Rootless podman unpacks image layers as children of zero-cp. A layer with a
// setgid file fails under RestrictSUIDSGID (#403: open /usr/bin/chage: operation
// not permitted), so the unit must not set it.
func TestZeroCPUnitHasNoRestrictSUIDSGID(t *testing.T) {
	if regexp.MustCompile(`(?m)^RestrictSUIDSGID=`).MatchString(zeroCPUnit(t)) {
		t.Error("zero-cp unit sets RestrictSUIDSGID: a cold image unpack fails with 'operation not permitted' (#403)")
	}
}
