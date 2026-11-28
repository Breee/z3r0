package openshell

import (
	"maps"
	"slices"
	"testing"

	"github.com/Breee/z3r0/internal/core"
)

func TestRuntimeGateways(t *testing.T) {
	want := map[string]string{
		"podman":          "openshell",
		"docker-rootless": "openshell-docker",
		"docker":          "openshell-docker-root",
	}
	if !maps.Equal(Gateways, want) {
		t.Errorf("gateways = %v, want %v", Gateways, want)
	}
	if !slices.Equal(core.Runtimes, []string{"podman", "docker-rootless", "docker"}) {
		t.Errorf("runtimes = %v", core.Runtimes)
	}
	if GatewayName("") != DefaultGateway || GatewayName("other") != "other" {
		t.Error("GatewayName does not pin the default")
	}
}
