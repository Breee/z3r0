package zero

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/gate"
)

// The branch ownership record (ADR 0085): which workspace created each
// zero/<topic> branch. zero-cp keeps it on the host, outside the workspace
// state dir, so it survives `zero rm`; the sandbox never sees it.

var branchMu sync.Mutex

func branchRecordPath() string { return filepath.Join(core.StateRoot(), "branch-owners.json") }

// branchOwners reads the record: ref -> workspace ID.
func branchOwners() (map[string]string, error) {
	m := map[string]string{}
	b, err := os.ReadFile(branchRecordPath())
	if os.IsNotExist(err) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("branch ownership record %s: %w", branchRecordPath(), err)
	}
	return m, nil
}

// legacyBranch is the session branch of a sandbox before ADR 0085
// (zero/<name>): it still counts as created by that workspace (migration).
func legacyBranch(ws string) string {
	return "refs/heads/zero/" + strings.TrimPrefix(ws, "zero-")
}

// branchOwner tells which workspace created ref. A branch with no record is
// owned by the workspace whose legacy session branch it is.
func branchOwner(ws, ref string) string {
	branchMu.Lock()
	defer branchMu.Unlock()
	m, err := branchOwners()
	if err != nil {
		return ""
	}
	if o, ok := m[ref]; ok {
		return o
	}
	if ref == legacyBranch(ws) || ref == "refs/heads/zero/"+ws {
		return ws
	}
	return ""
}

// claimBranch records ws as creator of ref. A ref already owned by another
// workspace is not taken over.
func claimBranch(ws, ref string) error {
	branchMu.Lock()
	defer branchMu.Unlock()
	m, err := branchOwners()
	if err != nil {
		return err
	}
	if o, ok := m[ref]; ok && o != ws {
		return fmt.Errorf("%s is owned by another workspace", ref)
	}
	m[ref] = ws
	return writeBranchOwners(m)
}

// releaseBranch drops a claim whose push did not reach the forge.
func releaseBranch(ws, ref string) {
	branchMu.Lock()
	defer branchMu.Unlock()
	m, err := branchOwners()
	if err != nil || m[ref] != ws {
		return
	}
	delete(m, ref)
	writeBranchOwners(m)
}

func writeBranchOwners(m map[string]string) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(branchRecordPath()), 0o700); err != nil {
		return err
	}
	tmp := branchRecordPath() + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, branchRecordPath())
}

// checkBranches applies ADR 0085 to the updates of one push of workspace ws.
// On success it returns the refs it claimed for the push (created by it);
// the caller releases them if the forge does not take the push.
func checkBranches(ws string, ups []gate.Update) (claimed []string, err error) {
	owner := func(ref string) string { return branchOwner(ws, ref) }
	if err := gate.CheckRefs(ups, ws, owner); err != nil {
		return nil, err
	}
	for _, u := range ups {
		if u.Old != gate.ZeroSHA {
			continue
		}
		if err := claimBranch(ws, u.Ref); err != nil {
			releaseAll(ws, claimed)
			return nil, err
		}
		claimed = append(claimed, u.Ref)
	}
	return claimed, nil
}

func releaseAll(ws string, refs []string) {
	for _, r := range refs {
		releaseBranch(ws, r)
	}
}
