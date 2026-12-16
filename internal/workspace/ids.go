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
	// Left are IDs whose name left the config and was not a rename; their
	// state stays until zero ctx rm.
	Left map[string]string `yaml:"left,omitempty"`
}

const idHead = "# Written by zero, not by hand (ADR 0077): the fixed ID of each workspace\n# name in ~/.config/zero/config.yaml. The ID names its state, sandbox and tokens.\n"

func idPath() string { return filepath.Join(core.StateRoot(), "workspaces.yaml") }

func readIDs() (*idFile, error) {
	f := &idFile{Version: 1, Workspaces: map[string]string{}, Left: map[string]string{}}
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
	if f.Left == nil {
		f.Left = map[string]string{}
	}
	for n, id := range f.Workspaces {
		if !IDRe.MatchString(id) {
			return nil, fmt.Errorf("%s: workspace %q has the ID %q, which zero does not make; restore the file from a backup", idPath(), n, id)
		}
	}
	for id := range f.Left {
		if !IDRe.MatchString(id) {
			return nil, fmt.Errorf("%s: left ID %q is not one zero makes; restore the file from a backup", idPath(), id)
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

// Left is the IDs whose workspace left the config, ID to old name.
func Left() (map[string]string, error) {
	f, err := readIDs()
	if err != nil {
		return nil, err
	}
	return f.Left, nil
}

// Renamed is the question zero cannot answer itself: names in the config
// without an ID while IDs lost their name (ADR 0077 rule 6).
type Renamed struct{ New, Gone []string }

func (r *Renamed) Error() string {
	return fmt.Sprintf("workspace(s) %s are new in %s while %s left it; zero does not guess whether one was renamed: if so, zero ctx rename OLD NEW; else zero ctx rm OLD", quoteJoin(r.New), Path(), quoteJoin(r.Gone))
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

// Assign gives every name an ID (ADR 0077 rules 3, 4, 6). An old workspace
// keeps zero-<name> when it has state under it; a state under zero-<name>
// that OpenShell could never have held (too long) is returned in stale for
// the caller to clean up. Names that are new while mapped names left the
// config are not assigned: *Renamed asks the user.
func Assign(names []string) (stale []string, err error) {
	err = withIDs(func(f *idFile) (bool, error) {
		changed := false
		var fresh, gone []string
		for n, id := range f.Workspaces {
			if slices.Contains(names, n) {
				continue
			}
			// An ID without state holds nothing: forget it.
			if !core.FileExists(filepath.Join(core.StateRoot(), id)) {
				delete(f.Workspaces, n)
				changed = true
				continue
			}
			gone = append(gone, n)
		}
		for _, n := range names {
			if _, ok := f.Workspaces[n]; ok {
				continue
			}
			old := legacyPrefix + n
			if IDRe.MatchString(old) && core.FileExists(filepath.Join(core.StateRoot(), old)) {
				if len(old) <= maxSandbox {
					f.Workspaces[n], changed = old, true
					continue
				}
				stale = append(stale, old)
			}
			fresh = append(fresh, n)
		}
		if len(fresh) > 0 && len(gone) > 0 {
			sort.Strings(fresh)
			sort.Strings(gone)
			return changed, &Renamed{New: fresh, Gone: gone}
		}
		for _, n := range fresh {
			id, err := newID()
			if err != nil {
				return changed, err
			}
			f.Workspaces[n], changed = id, true
		}
		return changed, nil
	})
	return stale, err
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
		return true, nil
	})
}

// Forget drops the ID of name, or of a left ID.
func Forget(nameOrID string) error {
	return withIDs(func(f *idFile) (bool, error) {
		if _, ok := f.Workspaces[nameOrID]; ok {
			delete(f.Workspaces, nameOrID)
			return true, nil
		}
		if _, ok := f.Left[nameOrID]; ok {
			delete(f.Left, nameOrID)
			return true, nil
		}
		return false, nil
	})
}

// Leave records that name left the config without a rename; its ID moves to
// Left until zero ctx rm removes its state.
func Leave(name string) error {
	return withIDs(func(f *idFile) (bool, error) {
		id, ok := f.Workspaces[name]
		if !ok {
			return false, nil
		}
		delete(f.Workspaces, name)
		f.Left[id] = name
		return true, nil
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
