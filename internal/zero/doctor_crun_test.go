package zero

import (
	"errors"
	"os/user"
	"reflect"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/core"
)

func TestServiceCrunLine(t *testing.T) {
	fake := func(name, ver string, err error) func(string) (string, error) {
		return func(format string) (string, error) {
			if strings.Contains(format, "Name") {
				return name, err
			}
			return ver, nil
		}
	}
	cases := []struct {
		name string
		info func(string) (string, error)
		warn string
	}{
		{"old crun warns", fake("crun", "1.14.1", nil), "crun 1.14.1"},
		{"crun 1.15 is fine", fake("crun", "1.15.0", nil), ""},
		{"runc is fine", fake("runc", "1.1.12", nil), ""},
		{"missing gateway user prints nothing", fake("", "", user.UnknownUserError("zero-gw")), ""},
		{"unreadable runtime is a warning", fake("", "", errors.New("sudo: a password is required")), "cannot read it"},
	}
	for _, c := range cases {
		got := serviceCrunLine(c.info)
		if c.warn == "" {
			if got != "" {
				t.Errorf("%s: want no line, got %q", c.name, got)
			}
			continue
		}
		if !strings.HasPrefix(got, "warn  ") || !strings.Contains(got, c.warn) {
			t.Errorf("%s: got %q, want warn containing %q", c.name, got, c.warn)
		}
	}
	if got := serviceCrunLine(fake("crun", "1.14.1", nil)); !strings.Contains(got, `runtime = "runc"`) {
		t.Errorf("the fix is not named: %q", got)
	}
}

// An unreadable runtime names the lingering fix for the service user (P4).
func TestServiceCrunLineNamesLingerFix(t *testing.T) {
	info := func(string) (string, error) { return "", errors.New("sudo: a password is required") }
	got := serviceCrunLine(info)
	if !strings.Contains(got, "sudo loginctl enable-linger "+core.SystemUser()) {
		t.Errorf("warning does not name the linger fix: %q", got)
	}
}

// Doctor's sudo call must not prompt (-n); image pulls keep their argv.
func TestGatewaySudoArgv(t *testing.T) {
	u := &user.User{Username: "zero-gw", Uid: "1001", HomeDir: "/var/lib/zero-gw"}
	want := []string{"-u", "zero-gw", "env", "HOME=/var/lib/zero-gw", "XDG_RUNTIME_DIR=/run/user/1001", "podman", "info"}
	if got := gatewayCommand(u, "info").Args[1:]; !reflect.DeepEqual(got, want) {
		t.Errorf("image path argv = %q, want %q", got, want)
	}
	want = append([]string{"-n"}, want...)
	if got := gatewaySudo(u, []string{"-n"}, "info").Args[1:]; !reflect.DeepEqual(got, want) {
		t.Errorf("doctor argv = %q, want %q", got, want)
	}
}

// podman's multi-line stderr shows only its final error in the warning.
func TestServiceCrunLineKeepsLastStderrLine(t *testing.T) {
	stderr := "time=\"x\" level=warning msg=\"Falling back\"\nError: could not create pause process pid file directory: mkdir libpod: permission denied"
	info := func(string) (string, error) { return "", errors.New(stderr) }
	got := serviceCrunLine(info)
	if strings.Contains(got, "\n") || !strings.Contains(got, "mkdir libpod: permission denied") || strings.Contains(got, "Falling back") {
		t.Errorf("want only the last stderr line, got %q", got)
	}
}

// A failed version read is a warning too, not silence (#552 item 9).
func TestServiceCrunLineVersionErrorWarns(t *testing.T) {
	info := func(format string) (string, error) {
		if strings.Contains(format, "Version") {
			return "", errors.New("sudo: a password is required")
		}
		return "runc", nil
	}
	got := serviceCrunLine(info)
	if !strings.HasPrefix(got, "warn  ") || !strings.Contains(got, "cannot read it") {
		t.Errorf("version error not reported: %q", got)
	}
}
