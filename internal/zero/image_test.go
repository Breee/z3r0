package zero

import (
	"os"
	"os/user"

	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/workspace"
)

// TestBuildContextDefaults: context is the workspace's first directory; the
// file is Containerfile, else Dockerfile; relative paths resolve against top.
func TestBuildContextDefaults(t *testing.T) {
	top := t.TempDir()
	write := func(name string) {
		if err := os.WriteFile(filepath.Join(top, name), []byte("FROM scratch\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s := &Sandbox{Top: top, Build: &workspace.Build{Context: "."}}

	if _, _, err := s.buildContext(); err == nil || !strings.Contains(err.Error(), "no Dockerfile") {
		t.Fatalf("no file: err = %v, want no Dockerfile", err)
	}
	write("Dockerfile")
	_, file, err := s.buildContext()
	if err != nil || file != filepath.Join(top, "Dockerfile") {
		t.Fatalf("Dockerfile only: file=%q err=%v", file, err)
	}
	write("Containerfile")
	_, file, _ = s.buildContext()
	if filepath.Base(file) != "Containerfile" {
		t.Errorf("Containerfile must win over Dockerfile, got %q", file)
	}
}

// TestBaseImageSelection: build: is built (tag localhost/zero-NAME), image: is
// kept as given when it has a digest, neither gives the published dev image.
func TestBaseImageSelection(t *testing.T) {
	s := &Sandbox{Workspace: "api", Build: &workspace.Build{Context: "."}, gw: "openshell"}
	if got := buildTag(s.Workspace); got != "localhost/zero-api" {
		t.Errorf("buildTag = %q, want localhost/zero-api", got)
	}
	s = &Sandbox{Workspace: "api", Image: "ghcr.io/x/y@sha256:abc", gw: "openshell"}
	got, err := s.baseImage()
	if err != nil || got != "ghcr.io/x/y@sha256:abc" {
		t.Errorf("image with digest: got %q, %v", got, err)
	}
	s = &Sandbox{Workspace: "api", gw: "openshell"}
	got, err = s.baseImage()
	if err != nil || got != devImage {
		t.Errorf("neither key: got %q, %v, want devImage", got, err)
	}
}

// TestImageRepo: the repository part of a reference without its tag.
func TestImageRepo(t *testing.T) {
	cases := map[string]string{
		"node":                        "node",
		"ghcr.io/breee/z3r0-dev-go:1": "ghcr.io/breee/z3r0-dev-go",
		"localhost:5000/x":            "localhost:5000/x",
		"localhost:5000/x:2":          "localhost:5000/x",
	}
	for in, want := range cases {
		if got := imageRepo(in); got != want {
			t.Errorf("imageRepo(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestBuildApprovalHash: the sha256 of the Containerfile; an unapproved or
// changed file is refused, naming the path, the hash and the command.
func TestBuildApprovalHash(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "Containerfile")
	if err := os.WriteFile(file, []byte("FROM scratch\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sum, err := fileSHA256(file)
	if err != nil || len(sum) != 64 {
		t.Fatalf("fileSHA256 = %q, %v", sum, err)
	}
	t.Setenv("XDG_CONFIG_HOME", dir)
	if err := os.MkdirAll(filepath.Join(dir, "zero"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "zero", "config.yaml"), []byte("workspaces:\n  api:\n    directories: [/src/api]\n    build: .\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	s := &Sandbox{Workspace: "api", Build: &workspace.Build{Context: "."}}
	err = s.checkBuildApproval(file)
	if err == nil || !strings.Contains(err.Error(), "not approved yet") || !strings.Contains(err.Error(), "zero -w api up --approve") {
		t.Fatalf("unapproved: err = %v", err)
	}
	// the approval is the per-sandbox policy.approved, not the team config
	s.State = t.TempDir()
	approved := "build . Containerfile  sha256:" + sum
	if err := os.WriteFile(filepath.Join(s.State, "policy.approved"), []byte("image: "+approved+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.checkBuildApproval(file); err != nil {
		t.Fatalf("approved hash must pass: %v", err)
	}
	if err := os.WriteFile(file, []byte("FROM alpine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	err = s.checkBuildApproval(file)
	if err == nil || !strings.Contains(err.Error(), "changed since it was approved") {
		t.Fatalf("changed file: err = %v", err)
	}
}

// TestLoadIntoGatewayNoBlock: a load that exits without reading the image must
// fail the load, not leave save blocked on the pipe (issue #343).
func TestLoadIntoGatewayNoBlock(t *testing.T) {
	done := make(chan error, 1)
	go func() {
		done <- pipeImage(exec.Command("sh", "-c", "yes x | head -c 50000000"),
			exec.Command("sh", "-c", "exit 3"), "localhost/x")
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("load exited 3; want an error")
		}
	case <-time.After(20 * time.Second):
		t.Fatal("loadIntoGateway blocked: save never returned after load exited")
	}
}

// TestGatewayPodmanRunsFromRoot: the gateway user cannot enter the workspace
// directory, so its podman command must run from "/", not the current directory
// (issue #343: podman load exited 1 from the workspace).
func TestGatewayPodmanRunsFromRoot(t *testing.T) {
	u := &user.User{Username: "zero", HomeDir: "/home/zero", Uid: "1001"}
	cmd := gatewayCommand(u, "load")
	if cmd.Dir != "/" {
		t.Errorf("gateway podman Dir = %q, want /", cmd.Dir)
	}
	if got := strings.Join(cmd.Args, " "); !strings.Contains(got, "-u zero env HOME=/home/zero") || !strings.HasSuffix(got, "podman load") {
		t.Errorf("gateway argv = %q", got)
	}
}

// Item 5: the server never pulls or builds a custom image itself (its unit has
// NoNewPrivileges, so it cannot sudo to the gateway user). A build or image
// workspace whose up request carries no imageRef is refused, and one that does
// is created from that reference.
func TestUpRefusesCustomImageWithoutPreparedRef(t *testing.T) {
	s := &Sandbox{Name: "zero-img", Workspace: "img", Image: "example.org/app:1"}
	if !s.needsImagePrep() {
		t.Fatal("an image: workspace is not marked for the CLI to prepare")
	}
	s.preImage = "example.org/app@sha256:aa"
	ref, err := s.baseImage()
	if err != nil || ref != "example.org/app@sha256:aa" {
		t.Fatalf("baseImage with a prepared ref = %q, %v", ref, err)
	}
}

// A missing gateway user is an error: the caller's own podman store is never
// used in its place (fail closed, P3).
func TestGatewayPodmanFailsClosedWhenUserMissing(t *testing.T) {
	old := core.SystemUserFile
	defer func() { core.SystemUserFile = old }()
	core.SystemUserFile = filepath.Join(t.TempDir(), "user")
	if err := os.WriteFile(core.SystemUserFile, []byte("zero-no-such-user-for-test\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd, ok, err := gatewayPodman("ps")
	if err == nil || ok || cmd != nil {
		t.Fatalf("gatewayPodman with a missing user = %v, %v, %v; want an error and no command", cmd, ok, err)
	}
	if !strings.Contains(err.Error(), "sudo zero install") {
		t.Errorf("error does not say how to fix it: %v", err)
	}
}
