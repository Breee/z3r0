package workspace

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"syscall"
	"unicode"

	"go.yaml.in/yaml/v3"

	"github.com/Breee/z3r0/internal/core"
)

// A workspace has a name, chosen by the user, and an ID, made by zero once
// (ADR 0077). Every technical name is built from the ID; the mapping lives
// in zero's state, not in the user's config.

// IDRe is what an ID looks like: z-<12 hex>, or zero-<old name> for a
// workspace made before IDs.
var IDRe = regexp.MustCompile(`^(z-[0-9a-f]{12}|zero-[a-z0-9-]{1,40})$`)

// maxSandbox is the longest sandbox name OpenShell accepts
// (MAX_ROUTABLE_NAME_LEN).
const maxSandbox = 19

const legacyPrefix = "zero-"

// MaxNameLen is the longest workspace name.
const MaxNameLen = 100

// ValidName says why name cannot be a workspace name, or nil.
func ValidName(name string) error {
	switch {
	case name == "":
		return fmt.Errorf("a workspace name cannot be empty")
	case len([]rune(name)) > MaxNameLen:
		return fmt.Errorf("workspace name %q is longer than %d characters", name, MaxNameLen)
	case strings.TrimSpace(name) != name:
		return fmt.Errorf("workspace name %q starts or ends with a space", name)
	case strings.HasPrefix(name, "-"):
		return fmt.Errorf("workspace name %q starts with -, which reads as an option", name)
	case strings.IndexFunc(name, unicode.IsControl) >= 0:
		return fmt.Errorf("workspace name %q holds a control character or line break", name)
	}
	return nil
}

type idFile struct {
	Version    int               `yaml:"version"`
	Workspaces map[string]string `yaml:"workspaces"`
	// Directories remembers, by absolute path, the workspace chosen there.
	// The same lock as the workspace IDs protects both records (ADR 0080).
	Directories map[string]string `yaml:"directories,omitempty"`
}

const idHead = "# Written by zero, not by hand (ADR 0077): the fixed ID of each workspace\n# name in ~/.config/zero/config.yaml. The ID names its state, sandbox and tokens.\n"

func idPath() string { return filepath.Join(core.StateRoot(), "workspaces.yaml") }

func readIDs() (*idFile, error) {
	f := &idFile{Version: 1, Workspaces: map[string]string{}, Directories: map[string]string{}}
	b, err := os.ReadFile(idPath())
	if os.IsNotExist(err) {
		return f, nil
	}
	if err != nil {
		return nil, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(f); err != nil && len(bytes.TrimSpace(b)) > 0 {
		return nil, fmt.Errorf("%s: %w; zero writes this file itself: restore it from a backup", idPath(), err)
	}
	if f.Workspaces == nil {
		f.Workspaces = map[string]string{}
	}
	if f.Directories == nil {
		f.Directories = map[string]string{}
	}
	for dir, name := range f.Directories {
		if !filepath.IsAbs(dir) {
			return nil, fmt.Errorf("%s: directory choice %q is not an absolute path; restore the file from a backup", idPath(), dir)
		}
		if name == "" {
			return nil, fmt.Errorf("%s: directory choice %q has no workspace; restore the file from a backup", idPath(), dir)
		}
	}
	for n, id := range f.Workspaces {
		if !IDRe.MatchString(id) {
			return nil, fmt.Errorf("%s: workspace %q has the ID %q, which zero does not make; restore the file from a backup", idPath(), n, id)
		}
	}
	return f, nil
}

// withIDs runs fn on the mapping under an exclusive lock and saves it when
// fn says it changed.
func withIDs(fn func(f *idFile) (bool, error)) error {
	if err := os.MkdirAll(core.StateRoot(), 0o700); err != nil {
		return err
	}
	l, err := os.OpenFile(filepath.Join(core.StateRoot(), "workspaces.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer l.Close()
	if err := syscall.Flock(int(l.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(l.Fd()), syscall.LOCK_UN)
	f, err := readIDs()
	if err != nil {
		return err
	}
	changed, err := fn(f)
	if err != nil || !changed {
		return err
	}
	b, err := yaml.Marshal(f)
	if err != nil {
		return err
	}
	tmp := idPath() + ".tmp"
	if err := os.WriteFile(tmp, append([]byte(idHead), b...), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, idPath())
}

// IDs is the current mapping, name to ID.
func IDs() (map[string]string, error) {
	f, err := readIDs()
	if err != nil {
		return nil, err
	}
	return f.Workspaces, nil
}

// DirectoryChoice returns the workspace remembered for the exact absolute
// directory, or "" when there is no choice. A malformed state file is reported.
func DirectoryChoice(dir string) (string, error) {
	f, err := readIDs()
	if err != nil {
		return "", err
	}
	return f.Directories[dir], nil
}

// RememberDirectory records the choice for dir under the workspace-state lock.
// Renaming a workspace changes that name in every remembered directory too.
func RememberDirectory(dir, name string) error {
	if !filepath.IsAbs(dir) {
		return fmt.Errorf("workspace directory choice must use an absolute path: %s", dir)
	}
	return withIDs(func(f *idFile) (bool, error) {
		if f.Directories[dir] == name {
			return false, nil
		}
		f.Directories[dir] = name
		return true, nil
	})
}

// Renamed is the question zero cannot answer itself: names in the config
// without an ID while IDs lost their name (ADR 0077 rule 6).
type Renamed struct{ New, Gone []string }

func (r *Renamed) Error() string {
	return fmt.Sprintf("workspace %s is new in %s while %s left it with its sandbox state; zero does not guess: if it was renamed, zero workspace rename OLD %s; else remove the old one first: zero workspace rm OLD", quoteJoin(r.New), Path(), quoteJoin(r.Gone), quoteJoin(r.New))
}

func quoteJoin(s []string) string {
	q := make([]string, len(s))
	for i, n := range s {
		q[i] = fmt.Sprintf("%q", n)
	}
	return strings.Join(q, ", ")
}

func newID() (string, error) {
	for {
		b := make([]byte, 6)
		if _, err := rand.Read(b); err != nil {
			return "", fmt.Errorf("workspace ID: %w", err)
		}
		id := "z-" + hex.EncodeToString(b)
		if _, err := os.Stat(filepath.Join(core.StateRoot(), id)); os.IsNotExist(err) {
			return id, nil
		}
	}
}

// goneNames are the mapped names that left the config with sandbox state.
func goneNames(f *idFile, config []string) []string {
	var gone []string
	for n, gid := range f.Workspaces {
		if !slices.Contains(config, n) && core.FileExists(filepath.Join(core.StateRoot(), gid)) {
			gone = append(gone, n)
		}
	}
	sort.Strings(gone)
	return gone
}

// RenamedFrom is what Ensure would ask about name, without changing
// anything: the names it may have been renamed from by hand (rule 6).
func RenamedFrom(name string, config []string) []string {
	f, err := readIDs()
	if err != nil || f.Workspaces[name] != "" || core.FileExists(filepath.Join(core.StateRoot(), legacyPrefix+name)) {
		return nil
	}
	return goneNames(f, config)
}

// Assign gives workspace name its ID, for a command that is about to create
// or start it (ADR 0077 rules 3, 4, 6); reading commands never call it.
//   - mapped: that ID;
//   - state under zero-<name> from before IDs: that, if OpenShell can hold
//     it; if not, it never had a sandbox, and stale names it for the caller
//     to clean up before calling again (nothing is recorded meanwhile);
//   - else a new ID. Unless zero itself just created the workspace
//     (created), a name that is new while names with state left the config
//     may be a rename by hand: *Renamed asks the user instead.
func Assign(name string, config []string, created bool) (id, stale string, err error) {
	if err := ValidName(name); err != nil {
		return "", "", err
	}
	err = withIDs(func(f *idFile) (bool, error) {
		if id = f.Workspaces[name]; id != "" {
			return false, nil
		}
		if old := legacyPrefix + name; !strings.HasPrefix(name, "z-") && IDRe.MatchString(old) && core.FileExists(filepath.Join(core.StateRoot(), old)) {
			if len(old) <= maxSandbox {
				id, f.Workspaces[name] = old, old
				return true, nil
			}
			stale = old
			return false, nil
		}
		if !created {
			if gone := goneNames(f, config); len(gone) > 0 {
				return false, &Renamed{New: []string{name}, Gone: gone}
			}
		}
		nid, err := newID()
		if err != nil {
			return false, err
		}
		id, f.Workspaces[name] = nid, nid
		return true, nil
	})
	return id, stale, err
}

// Lookup is the ID of name without recording anything: the mapping, or
// zero-<name> when state from before IDs exists that OpenShell can hold;
// "" when name has none yet.
func Lookup(ids map[string]string, name string) string {
	if ids[name] != "" {
		return ids[name]
	}
	if old := legacyPrefix + name; !strings.HasPrefix(name, "z-") && IDRe.MatchString(old) && len(old) <= maxSandbox && core.FileExists(filepath.Join(core.StateRoot(), old)) {
		return old
	}
	return ""
}

// Rename moves name old to new; the ID stays.
func Rename(old, new string) error {
	return withIDs(func(f *idFile) (bool, error) {
		id, ok := f.Workspaces[old]
		if !ok {
			return false, fmt.Errorf("workspace %q has no ID; zero ls lists the workspaces", old)
		}
		if _, taken := f.Workspaces[new]; taken {
			return false, fmt.Errorf("workspace %q exists", new)
		}
		delete(f.Workspaces, old)
		f.Workspaces[new] = id
		for dir, name := range f.Directories {
			if name == old {
				f.Directories[dir] = new
			}
		}
		return true, nil
	})
}

// Leave drops the entry of a name, or every entry of an ID.
func Leave(nameOrID string) error {
	return withIDs(func(f *idFile) (bool, error) {
		changed := false
		for n, id := range f.Workspaces {
			if n == nameOrID || id == nameOrID {
				delete(f.Workspaces, n)
				for dir, choice := range f.Directories {
					if choice == n {
						delete(f.Directories, dir)
					}
				}
				changed = true
			}
		}
		return changed, nil
	})
}

// StateDirs are the state directories of every workspace ID under root.
func StateDirs(root string) []string {
	var out []string
	for _, g := range []string{"z-*", legacyPrefix + "*"} {
		m, _ := filepath.Glob(filepath.Join(root, g))
		for _, d := range m {
			if IDRe.MatchString(filepath.Base(d)) {
				out = append(out, d)
			}
		}
	}
	sort.Strings(out)
	return out
}
