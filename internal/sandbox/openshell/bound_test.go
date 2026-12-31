package openshell

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// fakeGet puts an openshell on PATH whose "provider get" prints stderr and
// exits with status; every call's argv is logged.
func fakeGet(t *testing.T, stderr string, status int) string {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "argv.log")
	script := "#!/bin/sh\necho \"$*\" >> " + log + "\n" +
		"case \"$*\" in *\" provider get \"*) echo \"" + stderr + "\" >&2; exit " + strconv.Itoa(status) + ";; esac\nexit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "openshell"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}

// Item 1 (#552): the binding is asked for on its own gateway, and it is found.
func TestCredentialBoundFoundNamesGateway(t *testing.T) {
	log := fakeGet(t, "", 0)
	ok, err := For("openshell-vm").CredentialBound("zero-a-copilot")
	if err != nil || !ok {
		t.Fatalf("CredentialBound = %v, %v; want true, nil", ok, err)
	}
	b, _ := os.ReadFile(log)
	if !strings.Contains(string(b), "--gateway openshell-vm provider get zero-a-copilot") {
		t.Errorf("argv %q does not name the gateway", string(b))
	}
}

// Item 1 (#552): only "provider not found" means the binding is absent.
func TestCredentialBoundAbsentOnNotFound(t *testing.T) {
	fakeGet(t, "Error: provider not found", 1)
	ok, err := For("openshell").CredentialBound("zero-a-copilot")
	if err != nil || ok {
		t.Fatalf("CredentialBound = %v, %v; want false, nil", ok, err)
	}
}

// Item 1 (#552), fail closed: any other failure is an error, never "absent".
func TestCredentialBoundErrorIsNotAbsent(t *testing.T) {
	fakeGet(t, "Error: gateway unreachable", 1)
	ok, err := For("openshell").CredentialBound("zero-a-copilot")
	if err == nil {
		t.Fatalf("CredentialBound = %v, nil; want the error", ok)
	}
	if ok {
		t.Error("an error answered bound")
	}
	if !strings.Contains(err.Error(), "gateway unreachable") || !strings.Contains(err.Error(), "gateway openshell") {
		t.Errorf("error %q does not carry the cause and the gateway", err)
	}
}
