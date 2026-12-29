package install

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

var progressT0 = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

func progressPlain(m progressModel) string { return askAnsi.ReplaceAllString(m.frame(), "") }

// progressSend is the model after one message.
func progressSend(m progressModel, msg tea.Msg) progressModel {
	next, _ := m.Update(msg)
	return next.(progressModel)
}

// progressAt sets the clock the screen counts seconds with.
func progressAt(m progressModel, d time.Duration) progressModel {
	return progressSend(m, progressTick{progressT0.Add(d)})
}

func progressStepMsg(m progressModel, text string) progressModel {
	return progressSend(m, progressLine{"step", text})
}

func progressOut(m progressModel, lines ...string) progressModel {
	for _, l := range lines {
		m = progressSend(m, progressLine{"", l})
	}
	return m
}

func progressKey(m progressModel, k rune) (progressModel, bool) {
	msg := tea.KeyPressMsg{Code: k}
	if k >= ' ' && k < 0x7f {
		msg.Text = string(k)
	}
	next, cmd := m.Update(msg)
	return next.(progressModel), cmd != nil
}

func TestProgressSteps(t *testing.T) {
	m := newProgress(80, 24)
	m = progressAt(m, 0)
	m = progressStepMsg(m, "Checking this computer")
	m = progressAt(m, 2*time.Second)
	m = progressStepMsg(m, "Creating a service user for zero (keeps sandboxes out of your files)")
	m = progressAt(m, 5*time.Second)
	out := progressPlain(m)
	if !strings.Contains(out, "✓ Checking this computer 2s") {
		t.Errorf("finished step not ticked with its seconds:\n%s", out)
	}
	if !strings.Contains(out, "Creating a service user for zero (keeps sandboxes out of your files) 3s") {
		t.Errorf("running step without its seconds:\n%s", out)
	}
	if strings.Contains(out, "✓ Creating a service user for zero (keeps sandboxes out of your files)") {
		t.Errorf("running step already ticked:\n%s", out)
	}
	if !strings.Contains(out, "Stage: installing") || !strings.Contains(out, "Z3R0") || !strings.Contains(out, "ctrl+c stop the setup") {
		t.Errorf("screen lacks the install look:\n%s", out)
	}
}

func TestProgressSpin(t *testing.T) {
	m := newProgress(80, 24)
	m = progressAt(m, 0)
	m = progressStepMsg(m, "Setting up Podman")
	out := progressPlain(m)
	if !strings.ContainsAny(out, strings.Join(progressSpin, "")) {
		t.Errorf("no spinner on the running step:\n%s", out)
	}
}

func TestProgressOutput(t *testing.T) {
	m := newProgress(80, 24)
	m = progressAt(m, 0)
	m = progressStepMsg(m, "Setting up Podman")
	m = progressOut(m, "out one", "out two", "out three", "out four", "out five", "out six")
	out := progressPlain(m)
	if !strings.Contains(out, "out six") || !strings.Contains(out, "out three") {
		t.Errorf("last output lines not shown:\n%s", out)
	}
	if strings.Contains(out, "out one") || strings.Contains(out, "out two") {
		t.Errorf("more than the last four output lines:\n%s", out)
	}
}

func TestProgressOutputWrap(t *testing.T) {
	m := newProgress(40, 16)
	m = progressAt(m, 0)
	m = progressStepMsg(m, "Setting up Podman")
	m = progressOut(m, "zero install: "+strings.Repeat("x", 40)+" tail")
	out := progressPlain(m)
	for _, l := range strings.Split(out, "\n") {
		if lipgloss.Width(l) > 40 {
			t.Errorf("line wider than the window: %q", l)
		}
	}
	if !strings.Contains(out, "zero install:") || !strings.Contains(out, "tail") {
		t.Errorf("wrapped line not shown:\n%s", out)
	}
}

func TestProgressFailed(t *testing.T) {
	m := newProgress(80, 24)
	m = progressAt(m, 0)
	m = progressStepMsg(m, "Creating a service user for zero (keeps sandboxes out of your files)")
	m = progressAt(m, 4*time.Second)
	m = progressOut(m, "zero install: missing podman (Debian/Ubuntu: apt install podman)")
	m = progressSend(m, progressExit{errors.New("exit 1")})
	out := progressPlain(m)
	for _, want := range []string{"✗ Creating a service user for zero (keeps sandboxes out of your files) 4s", "zero install: missing podman", "Fix the line above, then run: sudo zero install.", "enter close"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "zero is set up.") || strings.Contains(out, "Press enter") {
		t.Errorf("a failure ended like a success:\n%s", out)
	}
}

func TestProgressFailedTail(t *testing.T) {
	m := newProgress(80, 24)
	m = progressAt(m, 0)
	m = progressStepMsg(m, "Setting up Podman")
	var lines []string
	for i := 0; i < 14; i++ {
		lines = append(lines, fmt.Sprintf("line %d", i))
	}
	m = progressOut(m, lines...)
	m = progressSend(m, progressExit{errors.New("exit 1")})
	out := progressPlain(m)
	if !strings.Contains(out, "line 13") || !strings.Contains(out, "line 4") {
		t.Errorf("the last ten output lines are not shown:\n%s", out)
	}
	if strings.Contains(out, "line 3") {
		t.Errorf("more than ten output lines:\n%s", out)
	}
}

func TestProgressSuccess(t *testing.T) {
	m := newProgress(80, 24)
	m = progressAt(m, 0)
	m = progressStepMsg(m, "Setting up Podman")
	m = progressAt(m, 9*time.Second)
	m = progressSend(m, progressLine{"done", "zero is set up. Sandboxes run in Podman."})
	m = progressSend(m, progressExit{nil})
	out := progressPlain(m)
	for _, want := range []string{"✓ Setting up Podman 9s", "zero is set up.", "Sandboxes run in Podman.", "Press enter to go on", "enter close"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "Fix that") {
		t.Errorf("a success ended like a failure:\n%s", out)
	}
}

func TestProgressKeys(t *testing.T) {
	m := newProgress(80, 24)
	if _, quit := progressKey(m, tea.KeyEnter); quit {
		t.Error("enter left while the script runs")
	}
	if _, quit := progressKey(m, tea.KeyEscape); quit {
		t.Error("esc left while the script runs")
	}
	if _, quit := progressKey(m, 3); !quit {
		t.Error("ctrl+c did not stop")
	}
	m = progressSend(m, progressExit{nil})
	if n, quit := progressKey(m, tea.KeyEnter); !quit || !n.byEnter {
		t.Error("enter did not close the finished screen")
	}
}

func TestProgressSizes(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {50, 18}} {
		m := newProgress(size[0], size[1])
		m = progressAt(m, 0)
		for i := 0; i < 8; i++ {
			m = progressStepMsg(m, fmt.Sprintf("Step %d with a long plain description of what it does", i))
			m = progressOut(m, "an output line that is long enough to need clipping at this width")
		}
		m = progressAt(m, 20*time.Second)
		out := progressPlain(m)
		lines := strings.Split(out, "\n")
		if len(lines) > size[1] {
			t.Errorf("%dx%d: %d lines", size[0], size[1], len(lines))
		}
		for _, l := range lines {
			if lipgloss.Width(l) > size[0] {
				t.Errorf("%dx%d: line wider than the window: %q", size[0], size[1], l)
			}
		}
		if !strings.Contains(out, "Step 7") {
			t.Errorf("%dx%d: the running step is not in view:\n%s", size[0], size[1], out)
		}
		m = progressSend(m, progressExit{nil})
		for _, l := range strings.Split(progressPlain(m), "\n") {
			if lipgloss.Width(l) > size[0] {
				t.Errorf("%dx%d after the end: line wider than the window: %q", size[0], size[1], l)
			}
		}
	}
	m := newProgress(19, 8)
	if !strings.Contains(progressPlain(m), "zero: the window is too small") {
		t.Error("small window not said")
	}
	m = newProgress(80, 7)
	if !strings.Contains(progressPlain(m), "zero: the window is too small") {
		t.Error("short window not said")
	}
	v := newProgress(80, 24).View()
	if v.WindowTitle != "zero install" || !v.AltScreen {
		t.Errorf("window: title %q alt %v", v.WindowTitle, v.AltScreen)
	}
}

func TestTutorialHandoverCommand(t *testing.T) {
	c := tutorialAs("bree", "/usr/local/bin/zero")
	want := "sudo -u bree -H /usr/local/bin/zero tutorial --offer"
	if got := strings.Join(c.Args, " "); got != want {
		t.Errorf("command = %q, want %q", got, want)
	}
	if c.Stdin != os.Stdin || c.Stdout != os.Stdout || c.Stderr != os.Stderr {
		t.Error("the terminal is not attached to the guided start")
	}
}

func TestMarker(t *testing.T) {
	for _, c := range []struct{ in, kind, text string }{
		{"::step Setting up Podman", "step", "Setting up Podman"},
		{"::done zero is set up. Sandboxes run in Podman.", "done", "zero is set up. Sandboxes run in Podman."},
		{"zero install: done (gateways as zero: openshell, OpenShell 0.1.12). Next: zero doctor", "", "zero install: done (gateways as zero: openshell, OpenShell 0.1.12). Next: zero doctor"},
	} {
		kind, text := marker(c.in)
		if kind != c.kind || text != c.text {
			t.Errorf("marker(%q) = %q, %q", c.in, kind, text)
		}
	}
}

func TestPlainWriter(t *testing.T) {
	var out bytes.Buffer
	w := plainWriter(&out)
	if _, err := w.Write([]byte("::step Setting up Podman\nzero install: done (x)\n::done zero is set up. Sand")); err != nil {
		t.Fatal(err)
	}
	w.flush()
	want := "zero install: Setting up Podman\nzero install: done (x)\nzero install: zero is set up. Sand\n"
	if got := out.String(); got != want {
		t.Errorf("plain output:\n%q\nwant\n%q", got, want)
	}
}

func TestScriptMarkers(t *testing.T) {
	for _, want := range []string{
		`step "Checking this computer"`,
		`step "Creating a service user for zero (keeps sandboxes out of your files)"`,
		`step "Setting up $(rt_name "$rt")"`,
		`step "Starting the OpenShell daemon for $RTS"`,
		`step "Giving your login access to the sandbox services"`,
		`step "Starting zero's helper that checks pushes and renews access"`,
		`::done zero is set up.`,
	} {
		if !strings.Contains(installScript, want) {
			t.Errorf("install.sh has no %q", want)
		}
	}
}

func TestGatewayRegistrationUsesGatewayCertificates(t *testing.T) {
	want := `sudo -u "$LU" env OPENSHELL_LOCAL_TLS_DIR="$S" "$CLI" gateway add --local`
	if !strings.Contains(installScript, want) {
		t.Fatalf("gateway registration does not pin its TLS import to the gateway: want %q", want)
	}
}

// One OpenShell daemon serves every runtime (ADR 0094): the VM runtime is a
// driver in its config, not a gateway of its own, so it keeps no container-only
// keys and needs KVM group membership.
// zero's read-only input is a bind mount sent with --driver-config-json. The
// daemon refuses it unless the podman driver allows driver config and resource
// admission is off for that driver (ADR 0094). Both must be in the drop-in, and
// only for podman.
func TestDaemonAcceptsInputBindMount(t *testing.T) {
	for _, want := range []string{
		`[openshell.drivers.podman]`,
		`allow_driver_config = true`,
		`enable_bind_mounts = true`,
		`[openshell.drivers.podman.resource_admission]`,
		`enabled = false`,
		`case " $RTS " in *" podman "*) PODMAN_CFG=`,
	} {
		if !strings.Contains(installScript, want) {
			t.Errorf("install.sh has no %q", want)
		}
	}
	// The podman tables come only from PODMAN_CFG, so a runtime that is not
	// chosen gets no podman driver config (the static block would ignore that).
	if strings.Count(installScript, "[openshell.drivers.podman]") != 1 {
		t.Error("the podman driver table must be written once, from PODMAN_CFG")
	}
	// The narrowest change: no global admission switch, no trusted label resolver.
	for _, gone := range []string{"[openshell.gateway.resource_admission]", "required_labels", "trusted_label_resolver"} {
		if strings.Contains(installScript, gone) {
			t.Errorf("install.sh sets %q; the per-driver switch is the narrowest setting", gone)
		}
	}
}

func TestMicroVMInstall(t *testing.T) {
	for _, want := range []string{
		`usermod -aG kvm "$OU"`,
		`gpasswd -d "$OU" kvm`,
		`DUNIT=openshelld.service`,
		`DPORT=17670`,
	} {
		if !strings.Contains(installScript, want) {
			t.Errorf("install.sh has no %q", want)
		}
	}
	// PoC 55: the daemon has no compute_drivers key; it detects compiled-in drivers.
	for _, gone := range []string{"openshell-vm 17671", "openshell-gateway-vm.service", "openshell-gateway-docker", "driver_dir", "ZERO_DRIVER_DIR", "openshell-gateway ", "compute_drivers"} {
		if strings.Contains(installScript, gone) {
			t.Errorf("install.sh still has the per-runtime gateway %q", gone)
		}
	}
}

func TestTutorialAsEnv(t *testing.T) {
	t.Setenv("PATH", "/usr/bin")
	t.Setenv("TERM", "xterm")
	t.Setenv("LANG", "C.UTF-8")
	t.Setenv("LC_ALL", "C")
	t.Setenv("XDG_STATE_HOME", "/root/.local/state")
	t.Setenv("XDG_CONFIG_HOME", "/root/.config")
	c := tutorialAs("bree", "/usr/bin/zero")
	want := []string{"PATH=/usr/bin", "TERM=xterm", "LANG=C.UTF-8", "LC_ALL=C"}
	if !slices.Equal(c.Env, want) {
		t.Errorf("environment = %q, want %q", c.Env, want)
	}
	if c.Stdin != os.Stdin || c.Stdout != os.Stdout || c.Stderr != os.Stderr {
		t.Error("the tutorial is not attached to the terminal")
	}
	wantArgs := []string{"sudo", "-u", "bree", "-H", "/usr/bin/zero", "tutorial", "--offer"}
	if !slices.Equal(c.Args, wantArgs) {
		t.Errorf("args = %q, want %q", c.Args, wantArgs)
	}
}

func TestStepBeforeFirstTick(t *testing.T) {
	m := progressModel{w: 80, h: 24}
	m = m.line(progressLine{kind: "step", text: "one"})
	m = m.line(progressLine{kind: "step", text: "two"})
	if d := m.steps[0].took; d < 0 || d > time.Second {
		t.Fatalf("took %v", d)
	}
	if s := m.stepLine(m.steps[1], 60); strings.Contains(s, "-") {
		t.Fatalf("negative time: %q", s)
	}
}

// A plain install with no identity must not need a trust domain: the script
// reads it as optional and requires it only when the identity part is on.
func TestTrustDomainOnlyWithIdentity(t *testing.T) {
	if strings.Contains(installScript, `TD="${ZERO_TRUST_DOMAIN:?`) {
		t.Fatal("install.sh requires ZERO_TRUST_DOMAIN even without identity")
	}
	if !strings.Contains(installScript, `TD="${ZERO_TRUST_DOMAIN:-}"`) {
		t.Fatal("install.sh does not read ZERO_TRUST_DOMAIN as optional")
	}
	want := `[ -n "$TD" ] ||`
	i := strings.Index(installScript, want)
	if i < 0 || !strings.Contains(installScript[:i], `if [ "$IDENT" = on ]; then`) {
		t.Errorf("trust domain check is not inside the identity-on branch")
	}
}
