package zero

import (
	"reflect"
	"testing"
)

func TestHelperLine(t *testing.T) {
	conf := "[engine]\nhelper_binaries_dir = [\"/usr/local/bin\", \"/usr/local/libexec/podman\"]\n"
	want := []string{"/usr/local/bin", "/usr/local/libexec/podman"}
	if got := helperLine(conf); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q want %q", got, want)
	}
	if got := helperLine("[engine]\n"); got != nil {
		t.Errorf("no key: %q", got)
	}
}
