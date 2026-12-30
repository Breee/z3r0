package litellm

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeRuntime puts a runtime script in a temp PATH. It answers the image
// commands the check uses: inspect fails for every ref not in present, and
// the data root is root. Anything else exits 0 (compose version, and so on).
func fakeRuntime(t *testing.T, name string, present []string, root string) {
	t.Helper()
	dir := t.TempDir()
	list := filepath.Join(dir, "present")
	if err := os.WriteFile(list, []byte(strings.Join(present, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
case "$*" in
  *"image inspect "*)
    ref=$(echo "$*" | sed 's/.*image inspect //')
    grep -qxF "$ref" ` + list + ` && exit 0 || exit 1 ;;
  *"info --format"*) echo ` + root + `; exit 0 ;;
esac
exit 0
`
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
}

func allRefs() []string {
	var refs []string
	for _, im := range proxyImages {
		refs = append(refs, im.Ref)
	}
	return refs
}

// The image list is the one compose.yaml names, digest for digest.
func TestProxyImagesAreComposeImages(t *testing.T) {
	for _, im := range proxyImages {
		if !strings.Contains(string(ComposeYAML), im.Ref) {
			t.Errorf("%s is not an image of compose.yaml", im.Ref)
		}
	}
}

func TestFreeSpaceReadsTempDir(t *testing.T) {
	free, err := FreeSpace(t.TempDir())
	if err != nil || free == 0 {
		t.Fatalf("free space of a temp dir: %d, %v", free, err)
	}
}

func TestPresentImagesSkipTheCheck(t *testing.T) {
	fakeRuntime(t, "docker", allRefs(), "/nonexistent-zero-445")
	old := proxyImages
	t.Cleanup(func() { proxyImages = old })
	proxyImages = []proxyImage{{"img-a", 1 << 62}} // would refuse if checked
	fakeRuntime(t, "docker", []string{"img-a"}, "/nonexistent-zero-445")
	var out bytes.Buffer
	if err := checkFreeSpace(&out, []string{"docker", "compose"}); err != nil || out.Len() != 0 {
		t.Fatalf("present images: err %v, out %q", err, out.String())
	}
}

func TestMissingImageNamesRuntimeAndRoot(t *testing.T) {
	root := t.TempDir()
	fakeRuntime(t, "docker", nil, root)
	var out bytes.Buffer
	if err := checkFreeSpace(&out, []string{"docker", "compose"}); err != nil {
		t.Fatalf("enough space expected: %v", err)
	}
	if !strings.Contains(out.String(), "docker needs about") || !strings.Contains(out.String(), root) {
		t.Fatalf("runtime and root not named up front: %q", out.String())
	}
}

func TestShortDiskRefusesBeforePull(t *testing.T) {
	old := proxyImages
	t.Cleanup(func() { proxyImages = old })
	proxyImages = []proxyImage{{"img-a", 1 << 62}}
	fakeRuntime(t, "docker", nil, t.TempDir())
	var out bytes.Buffer
	err := checkFreeSpace(&out, []string{"docker", "compose"})
	if err == nil || !strings.Contains(err.Error(), "docker images") {
		t.Fatalf("expected refusal naming the runtime, got %v", err)
	}
}

// podman-only: the check asks podman, not docker, and names podman.
func TestPodmanOnlyPathNamesPodman(t *testing.T) {
	root := t.TempDir()
	fakeRuntime(t, "podman", nil, root)
	var out bytes.Buffer
	if err := checkFreeSpace(&out, []string{"podman", "compose"}); err != nil {
		t.Fatalf("enough space expected: %v", err)
	}
	if !strings.Contains(out.String(), "podman needs about") || !strings.Contains(out.String(), root) {
		t.Fatalf("podman not named with its root: %q", out.String())
	}
}

// A runtime that cannot say where its images are is not a reason to stop.
func TestUnknownRootDoesNotBlock(t *testing.T) {
	old := proxyImages
	t.Cleanup(func() { proxyImages = old })
	proxyImages = []proxyImage{{"img-a", 1 << 62}}
	fakeRuntime(t, "docker", nil, "")
	var out bytes.Buffer
	if err := checkFreeSpace(&out, []string{"docker", "compose"}); err != nil {
		t.Fatalf("unknown root must not block: %v", err)
	}
}
