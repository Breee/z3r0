package doctor

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAardvarkProblem(t *testing.T) {
	dir := t.TempDir()
	ok := func(string) (string, error) { return "aardvark-dns 2.1.0", nil }
	if got := AardvarkProblem([]string{dir}, ok); !strings.Contains(got, "netavark not found") {
		t.Errorf("no netavark: %q", got)
	}
	write := func(name string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write("netavark")
	if got := AardvarkProblem([]string{dir}, ok); !strings.Contains(got, "aardvark-dns not found") || !strings.Contains(got, AardvarkFix) {
		t.Errorf("no aardvark: %q", got)
	}
	write("aardvark-dns")
	if got := AardvarkProblem([]string{dir}, ok); got != "" {
		t.Errorf("present and runs: %q", got)
	}
	bad := func(string) (string, error) { return "", errors.New("exec format error") }
	if got := AardvarkProblem([]string{dir}, bad); !strings.Contains(got, "does not run") {
		t.Errorf("does not run: %q", got)
	}
}
