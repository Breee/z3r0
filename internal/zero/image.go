package zero

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Breee/z3r0/internal/policy"

	"github.com/Breee/z3r0/internal/core"
)

// The sandbox base image of a workspace (issue #343). Neither key set: the
// published dev image, pinned by digest. image: is any reference, resolved to a
// digest at create. build: is built from the workspace's own Containerfile and
// tagged localhost/zero-<workspace>; the file must be approved first.

// buildTag is the local tag of a workspace's built image.
func buildTag(workspace string) string {
	return "localhost/zero-" + workspace
}

// baseImage is the reference the sandbox is created from. With build: the image
// is built first, on every create; with image: it is resolved to a digest;
// with neither, the published dev image.
func (s *Sandbox) baseImage() (string, error) {
	if s.preImage != "" {
		return s.preImage, nil
	}
	switch {
	case s.Build != nil:
		if isVM(s.gw) {
			return "", fmt.Errorf("workspace %s: build: is not supported on the MicroVM backend yet; use image: or a container backend", s.Workspace)
		}
		return s.build()
	case s.Image != "":
		return s.resolveImageDigest(s.Image)
	}
	return devImage, nil
}

// buildContext resolves the build of the workspace against its first
// directory: the context directory and the Containerfile or Dockerfile.
func (s *Sandbox) buildContext() (ctx, file string, err error) {
	b := s.Build
	ctx = resolveWorkspacePath(s.Top, b.Context)
	if b.Dockerfile != "" {
		file = resolveWorkspacePath(s.Top, b.Dockerfile)
	} else {
		file = filepath.Join(ctx, "Containerfile")
		if !core.FileExists(file) {
			file = filepath.Join(ctx, "Dockerfile")
		}
	}
	if !core.FileExists(file) {
		return "", "", fmt.Errorf("build: no Dockerfile at %s; set build: { dockerfile: ... } or add a Containerfile to %s", file, ctx)
	}
	return ctx, file, nil
}

// resolveWorkspacePath makes p absolute against the workspace's first directory.
func resolveWorkspacePath(top, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(top, p)
}

// fileSHA256 is the hex sha256 of a file: the value build_approved holds.
func fileSHA256(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// checkBuildApproval refuses a build whose Containerfile is not the approved
// one. With --approve it records the new hash in the workspace config.
func (s *Sandbox) checkBuildApproval(file string) error {
	sum, err := fileSHA256(file)
	if err != nil {
		return err
	}
	// The approval is the per-sandbox state (policy.approved, the image identity
	// with the Containerfile hash), never build_approved from the team config:
	// a team edit cannot approve a build (ADR 0096).
	approved := s.approvedBuildSum()
	if sum == approved {
		return nil
	}
	if !s.Approve {
		if approved == "" {
			return fmt.Errorf("build of %s is not approved yet (sha256 %s); review the file, then: zero -w %s up --approve", file, sum, s.Workspace)
		}
		return fmt.Errorf("%s changed since it was approved (sha256 %s, approved %s); review it, then: zero -w %s up --approve", file, sum, approved, s.Workspace)
	}
	fmt.Fprintf(os.Stderr, "build approved: %s sha256 %s\n", file, sum)
	return nil
}

// approvedBuildSum is the Containerfile hash the per-sandbox approved image
// identity was recorded with ("" when there is none).
func (s *Sandbox) approvedBuildSum() string {
	b, err := os.ReadFile(s.path("policy.approved"))
	if err != nil {
		return ""
	}
	p, err := policy.Parse(b)
	if err != nil {
		return ""
	}
	if i := strings.Index(p.Image, "sha256:"); i >= 0 && strings.HasPrefix(p.Image, "build ") {
		rest := p.Image[i+len("sha256:"):]
		if j := strings.IndexByte(rest, ' '); j >= 0 {
			return rest[:j]
		}
		return rest
	}
	return ""
}

// build makes the workspace's image: podman build in the user's store, then the
// image is copied into the gateway user's store, where the sandbox runs. The
// build gets its context only, no zero credentials and no SSH agent.
func (s *Sandbox) build() (string, error) {
	ctx, file, err := s.buildContextChecked()
	if err != nil {
		return "", err
	}
	if err := s.checkBuildApproval(file); err != nil {
		return "", err
	}
	tag := buildTag(s.Workspace)
	args := []string{"build", "--tag", tag, "--file", file}
	if s.Build.Target != "" {
		args = append(args, "--target", s.Build.Target)
	}
	keys := make([]string, 0, len(s.Build.Args))
	for k := range s.Build.Args {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		args = append(args, "--build-arg", k+"="+s.Build.Args[k])
	}
	args = append(args, ctx)
	done := s.step("building the sandbox image " + tag)
	err = runCmd(exec.Command(buildBin(s.Runtime), args...))
	done(err)
	if err != nil {
		return "", fmt.Errorf("build %s: %w", file, err)
	}
	if s.Runtime == "podman" || s.Runtime == "" {
		if err := s.loadIntoGateway(tag); err != nil {
			return "", err
		}
	}
	return tag, nil
}

// buildBin is the container tool that builds for a backend.
func buildBin(runtime string) string {
	if strings.HasPrefix(runtime, "docker") {
		return "docker"
	}
	return "podman"
}

// loadIntoGateway copies a local image into the gateway user's podman store.
// Nothing is copied when the gateway user is the current user or does not exist.
func (s *Sandbox) loadIntoGateway(tag string) error {
	load, ok, err := gatewayPodman("load")
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	return pipeImage(exec.Command("podman", "save", tag), load, tag)
}

// pipeImage streams save's stdout into load's stdin. The parent keeps no copy
// of the read end, so when load exits early save gets SIGPIPE and the pipe
// cannot block (issue #343: an io.Pipe from StdoutPipe hung in podman save).
func pipeImage(save, load *exec.Cmd, tag string) error {
	var errSave bytes.Buffer
	save.Stderr = &errSave
	pr, pw, err := os.Pipe()
	if err != nil {
		return err
	}
	save.Stdout = pw
	load.Stdin = pr
	var errLoad bytes.Buffer
	load.Stderr = &errLoad
	if err := load.Start(); err != nil {
		pr.Close()
		pw.Close()
		return err
	}
	pr.Close()
	if err := save.Start(); err != nil {
		pw.Close()
		load.Process.Kill()
		load.Wait()
		return err
	}
	pw.Close()
	loadErr := load.Wait()
	if loadErr != nil {
		save.Process.Kill()
		save.Wait()
		return fmt.Errorf("load %s into the gateway user's podman: %w: %s", tag, loadErr, strings.TrimSpace(errLoad.String()))
	}
	if err := save.Wait(); err != nil {
		return fmt.Errorf("save %s: %w: %s", tag, err, strings.TrimSpace(errSave.String()))
	}
	return nil
}

// gatewayPodman is podman as the gateway user. The bool is false when the
// current user is the gateway user: then the user's own podman is the
// gateway's. A missing gateway user is an error, never a fallback to the
// caller's own store (fail closed, P3; ADR 0046 rule 5 relies on one store).
func gatewayPodman(args ...string) (*exec.Cmd, bool, error) {
	u, err := user.Lookup(core.SystemUser())
	if err != nil {
		return nil, false, fmt.Errorf("the gateway user %s is missing (%v); run: sudo zero install", core.SystemUser(), err)
	}
	if cur, err := user.Current(); err == nil && cur.Uid == u.Uid {
		return nil, false, nil
	}
	return gatewayCommand(u, args...), true, nil
}

// gatewayCommand is sudo running podman as the gateway user u. It runs from "/":
// the gateway user cannot enter the workspace directory, and podman exits 1
// there before it reads stdin (issue #343).
func gatewayCommand(u *user.User, args ...string) *exec.Cmd {
	return gatewaySudo(u, nil, args...)
}

// gatewaySudo is gatewayCommand with extra sudo flags before -u (for example
// "-n", so sudo fails instead of prompting for a password).
func gatewaySudo(u *user.User, sudoFlags []string, args ...string) *exec.Cmd {
	argv := append(append([]string{}, sudoFlags...), "-u", u.Username, "env", "HOME="+u.HomeDir, "XDG_RUNTIME_DIR=/run/user/"+u.Uid, "podman")
	argv = append(argv, args...)
	cmd := exec.Command("sudo", argv...)
	cmd.Dir = "/"
	return cmd
}

// resolveImageDigest pulls an image: reference into the gateway store and
// returns repo@sha256:... of it. Printed as "image REF -> DIGEST" (issue #343).
func (s *Sandbox) resolveImageDigest(ref string) (string, error) {
	if strings.Contains(ref, "@sha256:") {
		return ref, nil
	}
	pull, ok, err := gatewayPodman("pull", "--quiet", ref)
	if err != nil {
		return "", err
	}
	if !ok {
		pull = exec.Command("podman", "pull", "--quiet", ref)
	}
	done := s.step("pulling the sandbox image " + ref)
	err = runCmd(pull)
	done(err)
	if err != nil {
		return "", fmt.Errorf("image %s: %w; a registry must be allowed by the podman policy (zero doctor)", ref, err)
	}
	insp, ok, err := gatewayPodman("image", "inspect", "--format", "{{.Digest}}", ref)
	if err != nil {
		return "", err
	}
	if !ok {
		insp = exec.Command("podman", "image", "inspect", "--format", "{{.Digest}}", ref)
	}
	out, err := insp.Output()
	if err != nil {
		return "", fmt.Errorf("image %s: %w", ref, err)
	}
	digest := strings.TrimSpace(string(out))
	if !strings.HasPrefix(digest, "sha256:") {
		// A local image has no registry digest; it is used by its reference.
		fmt.Fprintf(os.Stderr, "image %s (local, no registry digest)\n", ref)
		return ref, nil
	}
	fmt.Fprintf(os.Stderr, "image %s -> %s\n", ref, digest)
	return imageRepo(ref) + "@" + digest, nil
}

// imageRepo is a reference without its tag: "ghcr.io/x/y:1" is "ghcr.io/x/y".
func imageRepo(ref string) string {
	if i := strings.LastIndex(ref, ":"); i > strings.LastIndex(ref, "/") {
		return ref[:i]
	}
	return ref
}

// runCmd runs a command and keeps its stderr for the error.
// runCmdHook, when set, is called instead of running a podman build or pull.
// Tests use it to prove that no image command ran before the approval.
var runCmdHook func(args []string)

func runCmd(cmd *exec.Cmd) error {
	if runCmdHook != nil {
		runCmdHook(cmd.Args)
		return nil
	}
	var errBuf bytes.Buffer
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(errBuf.String())
		if detail == "" {
			return err
		}
		return errors.New(err.Error() + ": " + detail)
	}
	return nil
}

// PrepareImage makes the workspace's image as the calling user, before the up
// request: build: is built and copied into the gateway store, image: is pulled
// and resolved to a digest. The reference it returns goes in UpRequest.ImageRef,
// so the server (zero-cp, NoNewPrivileges) never runs podman itself. An empty
// reference means the published dev image (no work here).
func PrepareImage(name string) (string, error) {
	s, err := apiSandbox(name)
	if err != nil {
		return "", err
	}
	if isVM(s.gw) || (s.Build == nil && s.Image == "") {
		return "", nil
	}
	// An unapproved image is a question, and podman runs only after the yes
	// (the server asks first; see upAsk).
	return s.baseImageIfApproved()
}

// needsImagePrep is true when the workspace's image is built or pulled, which
// the server must not do itself.
func (s *Sandbox) needsImagePrep() bool {
	return s.Build != nil || s.Image != ""
}

// baseImageIfApproved is baseImage behind the approval: an image or build the
// user has not approved is a question, and no podman runs for it. The approved
// state is per sandbox (policy.approved), never the team config, so a team
// edit alone cannot grant an image or a build (ADR 0096).
func (s *Sandbox) baseImageIfApproved() (string, error) { return s.imageIfApproved(false) }

// imageIfApproved is baseImageIfApproved; with checkOnly the approval is
// checked and no image is resolved (the server path, ADR 0096 addendum).
func (s *Sandbox) imageIfApproved(checkOnly bool) (string, error) {
	// A reference the caller sent is not an approval: the question comes first
	// whether or not preImage is set (ADR 0096).
	if s.Build == nil && s.Image == "" {
		// the published dev image needs no question; any other sent reference
		// is a choice of the caller's image and is asked (ADR 0096)
		if s.preImage != "" && s.preImage != devImage && !strings.HasPrefix(s.preImage, imageRepo(devImage)+"@") {
			return "", &needsConfirm{Widens: []string{"image reference " + s.preImage + " is not the published dev image"}, ShownHash: policyHashString(s.preImage), FromHash: policyHashString(devImage)}
		}
		return devImage, nil
	}
	want := s.imageRef()
	old := &policy.Policy{}
	if b, err := os.ReadFile(s.path("policy.approved")); err == nil {
		if old, err = policy.Parse(b); err != nil {
			return "", fmt.Errorf("policy.approved: %w", err)
		}
	}
	if old.Image != want {
		return "", &needsConfirm{Widens: []string{"image " + dev(old.Image) + " -> " + dev(want)}, ShownHash: policyHashString(want), FromHash: policyHashString(old.Image)}
	}
	if s.preImage == "" && checkOnly {
		// the server asks only: the image is prepared by the client
		return "", nil
	}
	if s.preImage != "" {
		// the CLI's prepared reference must be the approved image itself
		want := imageRepo(s.Image)
		if s.Build != nil {
			want = buildTag(s.Workspace)
		}
		if imageRepo(s.preImage) != want && !strings.HasPrefix(s.preImage, want+"@") {
			return "", &needsConfirm{Widens: []string{"image reference " + s.preImage + " is not the approved image " + want}, ShownHash: policyHashString(s.preImage), FromHash: policyHashString(want)}
		}
		return s.preImage, nil
	}
	return s.baseImage()
}

// imageRef is the approved identity of the workspace's base image: the
// reference for image:, or "build:" with the context, the Containerfile's
// sha256, args and target for build:. A change of any of them is a change.
func (s *Sandbox) imageRef() string {
	if s.Build == nil {
		return s.Image
	}
	sum, _ := s.buildSum()
	keys := make([]string, 0, len(s.Build.Args))
	for k := range s.Build.Args {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	fmt.Fprintf(&b, "build %s %s %s sha256:%s", s.Build.Context, s.Build.Dockerfile, s.Build.Target, sum)
	for _, k := range keys {
		fmt.Fprintf(&b, " arg:%s=%s", k, s.Build.Args[k])
	}
	return b.String()
}

// buildSum is the sha256 of the Containerfile the build uses, or "" when there
// is none.
func (s *Sandbox) buildSum() (string, error) {
	_, file, err := s.buildContextChecked()
	if err != nil {
		return "", err
	}
	return fileSHA256(file)
}

// dev names an image for the prompt: empty is the dev image.
func dev(ref string) string {
	if ref == "" {
		return "(dev image)"
	}
	return ref
}

// recordImageApproval writes the image identity the user approved into the
// sandbox's approved state, keeping the policy fields as they are.
func (s *Sandbox) recordImageApproval() error {
	p := &policy.Policy{Capabilities: policy.DefaultCaps}
	if b, err := os.ReadFile(s.path("policy.approved")); err == nil {
		if p, err = policy.Parse(b); err != nil {
			return fmt.Errorf("policy.approved: %w", err)
		}
	}
	p.Image = s.imageRef()
	return s.saveApproved(p)
}

// buildContextChecked is buildContext, refused when the context (after
// following symlinks) is not inside the workspace's first directory. A build
// reads its context on the host: a team config must not point it elsewhere
// (ADR 0039 and ADR 0096).
func (s *Sandbox) buildContextChecked() (string, string, error) {
	ctx, file, err := s.buildContext()
	if err != nil {
		return "", "", err
	}
	realCtx, err := core.RealPath(ctx)
	if err != nil {
		return "", "", fmt.Errorf("build context %s: %w", ctx, err)
	}
	realTop, err := core.RealPath(s.Top)
	if err != nil {
		return "", "", fmt.Errorf("workspace directory %s: %w", s.Top, err)
	}
	rel, err := filepath.Rel(realTop, realCtx)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", "", fmt.Errorf("build context %s is outside the workspace %s; a build reads its context on this machine: move it under the workspace", ctx, s.Top)
	}
	return ctx, file, nil
}

// checkSentRef refuses a client-sent image reference that is not the workspace's
// approved image: the dev image for a bare workspace, and for image: or build:
// the approved repository (or the build tag). It runs before any question and
// before any podman, so a foreign reference is never used.
func (s *Sandbox) checkSentRef(ref string) error {
	if s.Build == nil && s.Image == "" {
		if ref == devImage || strings.HasPrefix(ref, imageRepo(devImage)+"@") {
			return nil
		}
		return fmt.Errorf("image %s is not this workspace's image (the published dev image); a sent image must be the approved one", ref)
	}
	want := imageRepo(s.Image)
	if s.Build != nil {
		want = buildTag(s.Workspace)
	}
	if imageRepo(ref) == want || strings.HasPrefix(ref, want+"@") {
		return nil
	}
	return fmt.Errorf("image %s is not this workspace's image %s; a sent image must be the approved one", ref, want)
}
