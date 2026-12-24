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
		"vm":              VMGateway,
	}
	if !maps.Equal(Gateways, want) {
		t.Errorf("gateways = %v, want %v", Gateways, want)
	}
	if !slices.Equal(core.Runtimes, []string{"podman", "docker-rootless", "docker", "vm"}) {
		t.Errorf("runtimes = %v", core.Runtimes)
	}
	if !slices.Equal(core.Services, []string{"podman", "docker-rootless", "docker", "vm"}) {
		t.Errorf("install services = %v", core.Services)
	}
	if GatewayName("") != DefaultGateway || GatewayName("other") != "other" {
		t.Error("GatewayName does not pin the default")
	}
}

func TestParseVersion(t *testing.T) {
	for in, want := range map[string]string{
		"openshell 0.1.12\n":             "0.1.12",
		"openshell-gateway 0.1.12\nmore": "0.1.12",
		"openshell v0.2.0":               "0.2.0",
		"":                               "",
	} {
		if got := parseVersion(in); got != want {
			t.Errorf("parseVersion(%q) = %q, want %q", in, got, want)
		}
	}
}
