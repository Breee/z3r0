package litellm

import (
	"bytes"
	"strings"
	"testing"
)

func TestFreeSpaceReadsTempDir(t *testing.T) {
	free, err := FreeSpace(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if free == 0 {
		t.Fatal("no free space reported for a temp dir")
	}
}

func TestCheckFreeSpaceSaysNeedUpFront(t *testing.T) {
	var out bytes.Buffer
	if err := checkFreeSpace(&out, t.TempDir()); err != nil {
		t.Fatalf("enough space expected: %v", err)
	}
	if !strings.Contains(out.String(), "needs about 4 GB free") {
		t.Fatalf("the need is not said up front: %q", out.String())
	}
}

func TestCheckFreeSpaceRefusesWhenShort(t *testing.T) {
	old := ProxyFreeBytes
	t.Cleanup(func() { ProxyFreeBytes = old })
	ProxyFreeBytes = 1 << 62 // more than any disk has
	var out bytes.Buffer
	err := checkFreeSpace(&out, t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "not enough free space") {
		t.Fatalf("expected refusal before the pull, got %v", err)
	}
}

func TestCheckFreeSpaceUnreadablePathDoesNotBlock(t *testing.T) {
	var out bytes.Buffer
	if err := checkFreeSpace(&out, "/nonexistent-zero-445"); err != nil {
		t.Fatalf("an unreadable path must not block: %v", err)
	}
}
