package openshell

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/sandbox/conformance"
)

// stubCLI is a fake openshell: sandboxes are files in a state dir, phases are
// files too. Only the subcommands the lifecycle and credential calls use.
const stubCLI = `#!/bin/sh
D="$STUB_DIR"
[ "$1" = --gateway ] && shift 2
name=""; prev=""
for a; do [ "$prev" = --name ] && name=$a; prev=$a; done
case "$1 $2" in
"sandbox create") : > "$D/box-$name"; echo Ready > "$D/phase-$name" ;;
"sandbox list")
  for f in "$D"/box-*; do [ -e "$f" ] || continue; echo "${f##*/box-}"; done ;;
"sandbox get")
  [ -f "$D/box-$3" ] || exit 1; echo "Phase: $(cat "$D/phase-$3")" ;;
"sandbox stop") echo Stopped > "$D/phase-$3" ;;
"sandbox start") echo Ready > "$D/phase-$3" ;;
"sandbox delete") rm -f "$D/box-$3" ;;
esac
exit 0
`

func TestConformance(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "openshell")
	if err := os.WriteFile(bin, []byte(stubCLI), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("STUB_DIR", dir)
	old := Bin
	Bin = bin
	t.Cleanup(func() { Bin = old })

	conformance.Run(t, core.RuntimeProvider{RT: For("")})
}
