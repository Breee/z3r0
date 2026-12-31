package install

import (
	"os"
	"strings"
	"testing"
)

// An upgrade must replace a running zero-cp: `zero up` starts zero-cp only when
// it does not answer, so an old process that still answers keeps the old code.
// Where install cannot restart the unit (no user session bus), it must say so
// and name the restart, not promise that zero up replaces it.
func TestInstallSaysHowToReplaceZeroCP(t *testing.T) {
	src, err := os.ReadFile("install.sh")
	if err != nil {
		t.Fatal(err)
	}
	s := string(src)
	if strings.Contains(s, "zero up will start zero-cp") {
		t.Fatal("install.sh says zero up starts zero-cp; a running old zero-cp answers and is kept")
	}
	if !strings.Contains(s, "systemctl --user restart zero-cp") {
		t.Fatal("install.sh never names the restart of zero-cp for the no-bus case")
	}
}
