package openshell

import "testing"

func TestParseComputeDriver(t *testing.T) {
	for in, want := range map[string]string{
		"Gateway Info\n  Compute drivers:\n    docker\n      Driver version: 0.1.10\n": "docker",
		"Gateway Info\n  Compute drivers:\n    podman\n":                               "podman",
		"":                                "",
		"  Extensions:\n    docker (x)\n": "",
		"  Compute drivers:\n    vm\n":    "vm",
	} {
		if got := ParseComputeDriver(in); got != want {
			t.Errorf("ParseComputeDriver(%q) = %q, want %q", in, got, want)
		}
	}
}
