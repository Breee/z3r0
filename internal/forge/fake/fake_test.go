package fake

import (
	"testing"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/forge/conformance"
)

var _ core.ForgeHost = (*Forge)(nil)

func TestConformance(t *testing.T) {
	conformance.Run(t, New())
}
