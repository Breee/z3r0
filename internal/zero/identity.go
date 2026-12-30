package zero

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"log"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/sandbox/openshell"
	"github.com/Breee/z3r0/internal/setup"
)

// The identity part (ADR 0068): `zero install --identity` runs a SPIRE server
// under the login user and one SPIRE agent per runtime under the system
// user. zero registers one entry per sandbox, so the sandbox supervisor, not
// the agent in it, can prove which sandbox it is.
const identityTTL = "300"

var identityMarker = "/var/lib/zero/identity/on"

// identityPaths is the SPIRE part install recorded (setup.yaml, ADR 0073).
// A missing record means identity was never installed: PATH and the default
// trust domain.
var identityPathsFile = setup.PathsFile

func identityPaths() setup.Paths {
	p, err := setup.ReadPaths(identityPathsFile)
	if err != nil || p.SpireServer == "" {
		p.SpireServer = "spire-server"
	}
	if p.TrustDomain == "" {
		p.TrustDomain = setup.DefaultTrustDomain
	}
	return p
}

func identityOn() bool { return core.FileExists(identityMarker) }

func identityDir() string { return filepath.Join(core.StateRoot(), "identity") }

func spire(args ...string) (string, error) {
	args = append(args, "-socketPath", filepath.Join(identityDir(), "api.sock"))
	return core.Sh(identityPaths().SpireServer, args...)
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
	return "spiffe://" + identityPaths().TrustDomain + "/spire/agent/x509pop/" + hex.EncodeToString(sum[:]), nil
}

// agentHealthy runs the agent's own healthcheck (the same check install
// makes). A crash-looping agent is active between restarts, so is-active
// cannot tell. The socket lives in the service user's home, which only root
// can read, so the check needs `sudo zero doctor`.
var agentHealthy = func(runtime string) error {
	u, err := user.Lookup(core.SystemUser())
	if err != nil {
		return fmt.Errorf("identity: no user %s; run: sudo zero install --identity", core.SystemUser())
	}
	sock := filepath.Join(u.HomeDir, ".local/state/zero-identity", openshell.Gateways[runtime], "sock/agent.sock")
	if _, err := core.Sh(identityPaths().SpireAgent, "healthcheck", "-socketPath", sock); err != nil {
		return fmt.Errorf("identity: agent for runtime %s is not healthy (it may crash-loop); check: journalctl --user -u zero-identity-agent-%s.service as user %s, then run: sudo zero install --identity", runtime, runtime, core.SystemUser())
	}
	return nil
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
	return "spiffe://" + identityPaths().TrustDomain + "/openshell/sandbox/" + sandboxID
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

// sandboxID asks the sandbox's own gateway, by name (#205, G1, G2).
func (s *Sandbox) sandboxID() (string, error) {
	return openshell.For(s.gw).ID(s.Name)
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
	have := s.read("identity.entry")
	for _, e := range entries {
		if e.ID == have && e.SpiffeID.Path == "/openshell/sandbox/"+id {
			// zero-cp finds the sandbox of an identity by identity.id.
			return s.write("identity.id", id, 0o600)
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
	if err := s.write("identity.entry", r.Results[0].Entry.ID, 0o600); err != nil {
		return err
	}
	// Written last: dropIdentity above removes identity.id, and the file must
	// exist after the first up too, not only after the next one.
	return s.write("identity.id", id, 0o600)
}

// dropIdentity removes the entry of the sandbox. After it the supervisor
// gets no new proof; one it holds ends within identityTTL seconds.
//
// It works with the identity part on or off: the entry may outlive the part
// (zero install without --identity leaves SPIRE entries). When the SPIRE
// server cannot be reached or the delete fails, rm and down do not refuse:
// a warning goes to the log and the entry ID goes to the pending record
// (identityPending), which lives outside the sandbox state dir so it survives
// rm. Every later drop retries the pending entries; zero ps lists them.
func (s *Sandbox) dropIdentity() error {
	have := s.read("identity.entry")
	id := s.read("identity.id")
	os.Remove(s.path("identity.id"))
	retryPending()
	if have == "" {
		return nil
	}
	if err := deleteEntry(have, s.Name); err != nil {
		log.Printf("identity: %v; the entry is kept in %s and is retried on the next rm or down, or remove it by hand: %s entry delete -entryID %s -socketPath %s",
			err, identityPendingFile(), identityPaths().SpireServer, have, filepath.Join(identityDir(), "api.sock"))
		if rerr := addPending(have, "/openshell/sandbox/"+id); rerr != nil {
			return fmt.Errorf("identity: record pending entry %s: %w", have, rerr)
		}
	}
	return os.Remove(s.path("identity.entry"))
}

// deleteEntry deletes one entry, if the SPIRE server has it. An entry that is
// already gone is not an error.
func deleteEntry(id, name string) error {
	entries, err := identityEntries()
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.ID == id {
			if _, err := spire("entry", "delete", "-entryID", id); err != nil {
				if notFound(err) {
					return nil
				}
				return fmt.Errorf("remove entry of %s: %w", name, err)
			}
			return nil
		}
	}
	return nil
}

// notFound reports whether a SPIRE call failed because the entry is gone:
// the entry was deleted by hand, so it counts as deleted (#406).
func notFound(err error) bool {
	return err != nil && strings.Contains(err.Error(), "entry not found")
}

// identityPendingFile records entries zero could not delete: one line per
// entry, "<entry ID>\t<SPIFFE path>". It is under the identity state dir, not
// in a sandbox dir, so rm of the sandbox keeps it.
func identityPendingFile() string { return filepath.Join(identityDir(), "pending") }

// withPending runs fn with the pending record locked (flock on its own lock
// file, as withIDs does), so two rm or down runs cannot drop each other's
// entries. fn gets the current list and returns the list to keep.
func withPending(fn func(list []identityEntry) ([]identityEntry, error)) error {
	if err := os.MkdirAll(identityDir(), 0o700); err != nil {
		return err
	}
	l, err := os.OpenFile(identityPendingFile()+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer l.Close()
	if err := syscall.Flock(int(l.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(l.Fd()), syscall.LOCK_UN)
	list, err := readPending()
	if err != nil {
		return err
	}
	keep, err := fn(list)
	if err != nil {
		return err
	}
	return writePending(keep)
}

// readPending reads the pending record. A missing file is an empty list.
func readPending() ([]identityEntry, error) {
	raw, err := os.ReadFile(identityPendingFile())
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []identityEntry
	for _, line := range strings.Split(string(raw), "\n") {
		id, path, ok := strings.Cut(line, "\t")
		if !ok || id == "" {
			continue
		}
		e := identityEntry{ID: id}
		e.SpiffeID.Path = path
		out = append(out, e)
	}
	return out, nil
}

// writePending replaces the record; an empty list removes it.
func writePending(list []identityEntry) error {
	if len(list) == 0 {
		err := os.Remove(identityPendingFile())
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	var b strings.Builder
	for _, e := range list {
		b.WriteString(e.ID + "\t" + e.SpiffeID.Path + "\n")
	}
	tmp := identityPendingFile() + ".tmp"
	if err := os.WriteFile(tmp, []byte(b.String()), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, identityPendingFile())
}

func addPending(id, path string) error {
	return withPending(func(list []identityEntry) ([]identityEntry, error) {
		e := identityEntry{ID: id}
		e.SpiffeID.Path = path
		return append(list, e), nil
	})
}

// retryPending deletes the pending entries the server can now remove. Those
// it cannot reach stay pending. The record is locked for the whole retry. A
// failure is logged once per drop, not per entry, and never returned.
func retryPending() {
	err := withPending(func(list []identityEntry) ([]identityEntry, error) {
		var left []identityEntry
		var first error
		for _, e := range list {
			if err := deleteEntry(e.ID, e.SpiffeID.Path); err != nil {
				left = append(left, e)
				if first == nil {
					first = err
				}
			}
		}
		if first != nil {
			log.Printf("identity: %d pending entr(y/ies) kept; first error: %v", len(left), first)
		}
		return left, nil
	})
	if err != nil {
		log.Printf("identity: update pending entries: %v", err)
	}
}

// prunePending removes the pending records whose entry the server does not
// list any more.
func prunePending(live []identityEntry) {
	have := map[string]bool{}
	for _, e := range live {
		have[e.ID] = true
	}
	err := withPending(func(list []identityEntry) ([]identityEntry, error) {
		var keep []identityEntry
		for _, e := range list {
			if have[e.ID] {
				keep = append(keep, e)
			}
		}
		return keep, nil
	})
	if err != nil {
		log.Printf("identity: prune pending entries: %v", err)
	}
}

// identityOrphans lists sandbox entries no state dir in dirs records, and the
// pending entries (deletes that failed). With the part off and nothing
// pending there is nothing to list.
func identityOrphans(dirs []string) ([]string, error) {
	if identityOn() {
		// A pending entry the server no longer has was deleted by hand: drop
		// it from the record (#406). A server that cannot answer keeps it.
		if live, err := identityEntries(); err == nil {
			prunePending(live)
		} else {
			log.Printf("identity: keep pending entries, the SPIRE server did not answer: %v", err)
		}
	}
	pending, err := readPending()
	if err != nil {
		return nil, err
	}
	pendingIDs := map[string]bool{}
	var out []string
	for _, e := range pending {
		pendingIDs[e.ID] = true
		out = append(out, fmt.Sprintf("identity entry %s %s (pending: the SPIRE server could not delete it); to remove it: %s entry delete -entryID %s -socketPath %s",
			e.ID, e.SpiffeID.Path, identityPaths().SpireServer, e.ID, filepath.Join(identityDir(), "api.sock")))
	}
	if !identityOn() {
		// The part is off, so its socket is gone and the server cannot answer:
		// only the pending entries above are listed (#469).
		return out, nil
	}
	entries, err := identityEntries()
	if err != nil {
		return out, err
	}
	known := map[string]bool{}
	for _, d := range dirs {
		known[readState(d, "identity.entry")] = true
	}
	for _, e := range entries {
		if strings.HasPrefix(e.SpiffeID.Path, "/openshell/sandbox/") && !known[e.ID] && !pendingIDs[e.ID] {
			out = append(out, fmt.Sprintf("identity entry %s %s (no sandbox); to remove it: %s entry delete -entryID %s -socketPath %s",
				e.ID, e.SpiffeID.Path, identityPaths().SpireServer, e.ID, filepath.Join(identityDir(), "api.sock")))
		}
	}
	return out, nil
}
