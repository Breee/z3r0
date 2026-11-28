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
	for _, rt := range core.Runtimes {
		gw := Gateways[rt]
		if gw == "" || RuntimeName(gw) != rt {
			t.Errorf("gateway of %s = %q, reverse = %q", rt, gw, RuntimeName(gw))
		}
	}
	if RuntimeName(VMGateway) != "" || RuntimeName("other") != "" {
		t.Error("VM or unknown gateway names a runtime")
	}
	if GatewayName("") != DefaultGateway || GatewayName("other") != "other" {
		t.Error("GatewayName does not pin the default")
	}
}
