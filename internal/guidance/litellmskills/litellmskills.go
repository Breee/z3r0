// Package litellmskills pulls skills from a LiteLLM Skills Hub (ADR 0105,
// LiteLLM v1.115.0: GET /skill-hub/skills and /skill-hub/skills/{name}/archive)
// into a host directory. The sandbox gets the folders through the usual skill
// path (hostfiles, read-only). The skill content is remote input: every
// archive is checked before anything is written (see Unpack).
package litellmskills

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Breee/z3r0/internal/model/litellmauth"
)

// Limits on remote input. A skill is a few text files; anything bigger is
// refused rather than cut short.
const (
	MaxArchive  = 8 << 20  // the ZIP as downloaded
	MaxFile     = 2 << 20  // one file after decompression
	MaxTotal    = 16 << 20 // all files of one skill after decompression
	MaxEntries  = 200      // files and folders in one ZIP
	MaxListJSON = 1 << 20  // one page of the list
	pageSize    = 100      // the proxy's limit for limit= (1..100)
)

// nameRE is a skill name that is safe as one folder name on the host.
var nameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

// ErrNoSkillHub means the LiteLLM has no skills feature: the list route answers
// 404 (an older LiteLLM). Skills are optional, so the caller may go on without.
var ErrNoSkillHub = errors.New("this LiteLLM has no skills")

// List returns the names of the skills the sign-in may see, in the proxy's
// order, following next_offset across pages.
func List(ctx context.Context, r *litellmauth.Refresher) ([]string, error) {
	var names []string
	for offset := 0; ; {
		var page struct {
			Skills []struct {
				Name string `json:"name"`
			} `json:"skills"`
			NextOffset *int `json:"next_offset"`
		}
		if err := get(ctx, r, fmt.Sprintf("/skill-hub/skills?limit=%d&offset=%d", pageSize, offset), MaxListJSON, &page); err != nil {
			var se *statusError
			if offset == 0 && errors.As(err, &se) && se.code == http.StatusNotFound {
				return nil, fmt.Errorf("%w: %s answers 404", ErrNoSkillHub, se.path)
			}
			return nil, err
		}
		for _, s := range page.Skills {
			if !nameRE.MatchString(s.Name) {
				return nil, fmt.Errorf("litellm skill hub: a skill name %q is not usable on the host", s.Name)
			}
			names = append(names, s.Name)
		}
		if page.NextOffset == nil {
			return names, nil
		}
		if *page.NextOffset <= offset {
			return nil, fmt.Errorf("litellm skill hub: the list does not advance (offset %d)", offset)
		}
		offset = *page.NextOffset
	}
}

// Archive downloads the ZIP of one skill.
func Archive(ctx context.Context, r *litellmauth.Refresher, name string) ([]byte, error) {
	var b []byte
	err := get(ctx, r, "/skill-hub/skills/"+url.PathEscape(name)+"/archive", MaxArchive, &b)
	return b, err
}

// Pull lists the skills, downloads each one, unpacks it and replaces dir with
// the result: dir/<name>/SKILL.md for every skill. Nothing is written into dir
// until every skill has passed the checks, so a failure leaves the old copy.
// It returns the names it wrote.
func Pull(ctx context.Context, r *litellmauth.Refresher, dir string) ([]string, error) {
	names, err := List(ctx, r)
	if err != nil {
		return nil, err
	}
	stage := dir + ".new"
	if err := os.RemoveAll(stage); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(stage, 0o755); err != nil {
		return nil, err
	}
	defer os.RemoveAll(stage)
	for _, name := range names {
		data, err := Archive(ctx, r, name)
		if err != nil {
			return nil, fmt.Errorf("skill %s: %w", name, err)
		}
		if err := Unpack(data, filepath.Join(stage, name)); err != nil {
			return nil, fmt.Errorf("skill %s: %w", name, err)
		}
	}
	if err := os.RemoveAll(dir); err != nil {
		return nil, err
	}
	if err := os.Rename(stage, dir); err != nil {
		return nil, err
	}
	return names, nil
}

// Unpack writes the ZIP into dest (a new folder). It refuses, before writing
// anything it cannot undo: an entry that is not a plain file or folder (so no
// symlink, device or hard link), a name that is absolute, has a "..", a
// backslash, or leaves dest, a duplicate name, too many entries, a file or total
// over the caps, and an archive with no SKILL.md at its root. Files get mode
// 0644 and folders 0755, whatever the archive says: no execute bit comes from it.
func Unpack(data []byte, dest string) error {
	if len(data) > MaxArchive {
		return fmt.Errorf("archive is over %d bytes", MaxArchive)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return fmt.Errorf("not a ZIP archive")
	}
	if len(zr.File) > MaxEntries {
		return fmt.Errorf("archive has %d entries, limit is %d", len(zr.File), MaxEntries)
	}
	type item struct {
		rel string
		dir bool
		f   func() (io.ReadCloser, error)
		n   uint64
	}
	var items []item
	seen := map[string]bool{}
	hasSkill := false
	var total uint64
	for _, f := range zr.File {
		rel, err := cleanEntry(f.Name)
		if err != nil {
			return err
		}
		mode := f.Mode()
		if mode&os.ModeSymlink != 0 || (!mode.IsDir() && !mode.IsRegular()) {
			return fmt.Errorf("entry %q is not a plain file or folder", f.Name)
		}
		if seen[rel] {
			return fmt.Errorf("entry %q is listed twice", f.Name)
		}
		seen[rel] = true
		if f.UncompressedSize64 > MaxFile {
			return fmt.Errorf("entry %q is over %d bytes", f.Name, MaxFile)
		}
		total += f.UncompressedSize64
		if total > MaxTotal {
			return fmt.Errorf("archive is over %d bytes unpacked", MaxTotal)
		}
		isDir := mode.IsDir() || (len(f.Name) > 0 && f.Name[len(f.Name)-1] == '/')
		if rel == "SKILL.md" && !isDir {
			hasSkill = true
		}
		items = append(items, item{rel: rel, dir: isDir, f: f.Open, n: f.UncompressedSize64})
	}
	if !hasSkill {
		return fmt.Errorf("archive has no SKILL.md at its root")
	}
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return err
	}
	for _, it := range items {
		p := filepath.Join(dest, filepath.FromSlash(it.rel))
		if it.dir {
			if err := os.MkdirAll(p, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := writeFile(p, it.f, it.n); err != nil {
			return fmt.Errorf("entry %q: %w", it.rel, err)
		}
	}
	return nil
}

// cleanEntry returns the slash-separated relative name of a ZIP entry, or an
// error if it is not a plain relative path inside the skill folder.
func cleanEntry(name string) (string, error) {
	if name == "" || len(name) > 255 {
		return "", fmt.Errorf("an entry name is empty or too long")
	}
	for _, r := range name {
		if r == 0 || r == '\\' || r == ':' || r < 0x20 || r == 0x7f {
			return "", fmt.Errorf("entry %q has an unusable character", name)
		}
	}
	if name[0] == '/' {
		return "", fmt.Errorf("entry %q is absolute", name)
	}
	rel := strings.TrimSuffix(name, "/")
	for _, part := range strings.Split(rel, "/") {
		if part == "" || part == "." || part == ".." {
			return "", fmt.Errorf("entry %q leaves the skill folder", name)
		}
	}
	return rel, nil
}

// writeFile copies one entry with the size it declared plus one byte to
// detect a lie: a file longer than its header says is refused.
func writeFile(p string, open func() (io.ReadCloser, error), size uint64) error {
	rc, err := open()
	if err != nil {
		return err
	}
	defer rc.Close()
	out, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	n, err := io.Copy(out, io.LimitReader(rc, int64(size)+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if uint64(n) != size {
		return fmt.Errorf("the content is not the size its header says")
	}
	return nil
}

// get reads one GET with the sign-in and decodes the answer into out: a
// *[]byte takes the raw bytes (capped at max), anything else is JSON. The
// proxy's redirects are not followed (the client refuses them), and an error
// names the path and the status, never the token.
func get(ctx context.Context, r *litellmauth.Refresher, path string, max int64, out any) error {
	access, _, err := r.Access(ctx)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.C.Base+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+access)
	resp, err := r.C.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return &statusError{path: pathOnly(path), code: resp.StatusCode, status: resp.Status}
	}
	if resp.ContentLength > max {
		return fmt.Errorf("%s: answer is over %d bytes", pathOnly(path), max)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return err
	}
	if int64(len(raw)) > max {
		return fmt.Errorf("%s: answer is over %d bytes", pathOnly(path), max)
	}
	if b, ok := out.(*[]byte); ok {
		*b = raw
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("%s: answer is not JSON", pathOnly(path))
	}
	return nil
}

// statusError is a non-2xx answer; the path has no query and never the token.
type statusError struct {
	path   string
	code   int
	status string
}

func (e *statusError) Error() string { return e.path + ": " + e.status }

func pathOnly(p string) string {
	for i := range p {
		if p[i] == '?' {
			return p[:i]
		}
	}
	return p
}
