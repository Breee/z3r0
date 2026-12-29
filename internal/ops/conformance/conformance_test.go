package conformance

import (
	"testing"

	"github.com/Breee/z3r0/internal/ops"
)

// The in-memory store is both the real implementation and the fake: there is
// no other backend for operations.
func TestConformance(t *testing.T) {
	Run(t, ops.New())
}
