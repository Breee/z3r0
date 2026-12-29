package fake

import (
	"testing"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/sandbox/conformance"
)

var _ core.SandboxProvider = (*Provider)(nil)

func TestConformance(t *testing.T) {
	conformance.Run(t, New())
}
