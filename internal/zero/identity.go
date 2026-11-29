package zero

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Breee/z3r0/internal/core"
)

// The identity part (ADR 0068): `zero install --identity` runs a SPIRE server
// under the login user and one SPIRE agent per runtime under the system
// user. zero registers one entry per sandbox, so the sandbox supervisor, not
// the agent in it, can prove which sandbox it is.
const (
	identityDomain = "openshell.local"
	identityTTL    = "300"
)

var (
	identityMarker = "/var/lib/zero/identity/on"
	spireServer    = "/usr/local/lib/zero/spire-1.12.4/spire-server"
)

func identityOn() bool { return core.FileExists(identityMarker) }

func identityDir() string { return filepath.Join(core.StateRoot(), "identity") }

func spire(args ...string) (string, error) {
	args = append(args, "-socketPath", filepath.Join(identityDir(), "api.sock"))
	return core.Sh(spireServer, args...)
}

// identityAgent is the SPIFFE ID of the SPIRE agent of a runtime. SPIRE
// derives it from the SHA-1 fingerprint of the agent certificate (x509pop).
func identityAgent(runtime string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(identityDir(), "agent-"+runtime+".crt"))
	if err != nil {
		return "", fmt.Errorf("identity: no agent for runtime %s; run: sudo zero install --identity: %w", runtime, err)
	}
	block, _ := pem.Decode(raw)
	if block == nil {
		return "", fmt.Errorf("identity: agent certificate of runtime %s is not PEM", runtime)
	}
	sum := sha1.Sum(block.Bytes)
	return "spiffe://" + identityDomain + "/spire/agent/x509pop/" + hex.EncodeToString(sum[:]), nil
}

// identitySelectors match the supervisor container of one sandbox. The
// OpenShell drivers label their containers differently.
func identitySelectors(runtime, sandboxID string) []string {
	managed := "docker:label:openshell.ai/managed-by:openshell"
	if runtime == core.DefaultRuntime {
		managed = "docker:label:openshell.managed:true"
	}
	return []string{managed, "docker:label:openshell.ai/sandbox-id:" + sandboxID}
}

func identityID(sandboxID string) string {
	return "spiffe://" + identityDomain + "/openshell/sandbox/" + sandboxID
}

type identityEntry struct {
	ID       string `json:"id"`
	SpiffeID struct {
		Path string `json:"path"`
	} `json:"spiffe_id"`
}

func identityEntries() ([]identityEntry, error) {
	out, err := spire("entry", "show", "-output", "json")
	if err != nil {
		return nil, fmt.Errorf("identity: list entries: %w", err)
	}
	var r struct {
		Entries []identityEntry `json:"entries"`
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		return nil, fmt.Errorf("identity: list entries: %w", err)
	}
	return r.Entries, nil
}

func (s *Sandbox) sandboxID() (string, error) {
	out, err := core.Sh("openshell", "sandbox", "get", s.Name, "--output", "json")
	if err != nil {
		return "", err
	}
	var r struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil || r.ID == "" {
		return "", fmt.Errorf("no sandbox id in the answer of openshell sandbox get")
	}
	return r.ID, nil
}

// syncIdentity registers the sandbox with the identity part. With the part
// off it does nothing. An entry of an earlier sandbox of this workspace goes.
func (s *Sandbox) syncIdentity() error {
	if !identityOn() || isVM(s.gw) {
		return nil
	}
	id, err := s.sandboxID()
	if err != nil {
		return fmt.Errorf("identity: %w", err)
	}
	entries, err := identityEntries()
	if err != nil {
		return err
	}
	// zero-cp finds the sandbox of an identity by this file.
	if err := s.write("identity.id", id, 0o600); err != nil {
		return err
	}
	have := s.read("identity.entry")
	for _, e := range entries {
		if e.ID == have && e.SpiffeID.Path == "/openshell/sandbox/"+id {
			return nil
		}
	}
	if err := s.dropIdentity(); err != nil {
		return err
	}
	runtime := s.read("runtime")
	if runtime == "" {
		runtime = core.DefaultRuntime
	}
	parent, err := identityAgent(runtime)
	if err != nil {
		return err
	}
	args := []string{"entry", "create", "-output", "json", "-parentID", parent, "-spiffeID", identityID(id), "-jwtSVIDTTL", identityTTL}
	for _, sel := range identitySelectors(runtime, id) {
		args = append(args, "-selector", sel)
	}
	out, err := spire(args...)
	if err != nil {
		return fmt.Errorf("identity: register %s: %w", s.Name, err)
	}
	var r struct {
		Results []struct {
			Entry identityEntry `json:"entry"`
		} `json:"results"`
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil || len(r.Results) == 0 || r.Results[0].Entry.ID == "" {
		return fmt.Errorf("identity: register %s: no entry id in: %s", s.Name, strings.TrimSpace(out))
	}
	return s.write("identity.entry", r.Results[0].Entry.ID, 0o600)
}

// dropIdentity removes the entry of the sandbox. After it the supervisor
// gets no new proof; one it holds ends within identityTTL seconds.
func (s *Sandbox) dropIdentity() error {
	have := s.read("identity.entry")
	os.Remove(s.path("identity.id"))
	if have == "" {
		return nil
	}
	if !identityOn() {
		return fmt.Errorf("identity: %s has entry %s but the identity part is off; switch it on to remove it: sudo zero install --identity", s.Name, have)
	}
	entries, err := identityEntries()
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.ID == have {
			if _, err := spire("entry", "delete", "-entryID", have); err != nil {
				return fmt.Errorf("identity: remove entry of %s: %w", s.Name, err)
			}
			break
		}
	}
	return os.Remove(s.path("identity.entry"))
}

// identityOrphans lists sandbox entries no state dir in dirs records.
func identityOrphans(dirs []string) ([]string, error) {
	if !identityOn() {
		return nil, nil
	}
	entries, err := identityEntries()
	if err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for _, d := range dirs {
		known[readState(d, "identity.entry")] = true
	}
	var out []string
	for _, e := range entries {
		if strings.HasPrefix(e.SpiffeID.Path, "/openshell/sandbox/") && !known[e.ID] {
			out = append(out, fmt.Sprintf("identity entry %s %s (no sandbox); to remove it: %s entry delete -entryID %s -socketPath %s",
				e.ID, e.SpiffeID.Path, spireServer, e.ID, filepath.Join(identityDir(), "api.sock")))
		}
	}
	return out, nil
}
