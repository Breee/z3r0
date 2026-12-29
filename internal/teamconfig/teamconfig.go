// Package teamconfig makes a change to the team config, a git repo at
// ~/.config/zero (ADR 0089). A change is pulled, made on its own branch,
// committed, pushed and offered as a merge request. The change is not live
// until the merge request is merged: the checkout goes back to main.
//
// Fail closed: a dirty tree, a failed or conflicting pull, a rebase in
// progress, a secret in the change or a file outside the team config leaves
// the config as it was. zero never force-pushes and never pushes to main.
package teamconfig

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/workspace"

	"go.yaml.in/yaml/v3"
)

// Main is the branch the team config is changed from and reverts to.
const Main = "main"

// Ignore is the .gitignore written into the team config when it has none:
// backups zero makes of config.yaml are never committed (ADR 0089).
const Ignore = "*.bak*\n*.tmp\n"

// Dir is the team config repo: the directory of zero's config file.
func Dir() string { return filepath.Dir(workspace.Path()) }

// Branch names the branch of one change: zero/config-<user>-<date>.
func Branch(user string, now time.Time) string {
	return "zero/config-" + user + "-" + now.Format("2006-01-02")
}

// Change is one config change: the edit runs on the change branch, validate
// checks the edited config, and openMR opens the merge request for the pushed
// branch and returns its URL.
type Change struct {
	Dir    string
	Branch string
	Title  string
	Edit   func() error
	// Validate checks the whole config after Edit; an error refuses the change.
	Validate func() error
	OpenMR   func(branch, title, body string) (url string, err error)
}

// Run makes the change and returns the merge request URL.
func Run(c Change) (string, error) {
	if err := repoOK(c.Dir); err != nil {
		return "", err
	}
	if rebaseInProgress(c.Dir) {
		return "", rebaseRefusal(c.Dir)
	}
	if err := clean(c.Dir); err != nil {
		return "", err
	}
	if err := onMain(c.Dir); err != nil {
		return "", err
	}
	if _, err := git(c.Dir, "pull", "--rebase", "origin", Main); err != nil {
		if rebaseInProgress(c.Dir) {
			return "", rebaseRefusal(c.Dir)
		}
		return "", fmt.Errorf("pull of %s failed: %w\nzero: config not changed", c.Dir, err)
	}
	branch, err := freeBranch(c.Dir, c.Branch)
	if err != nil {
		return "", err
	}
	c.Branch = branch
	if _, err := git(c.Dir, "checkout", "-b", c.Branch); err != nil {
		return "", err
	}
	if err := c.apply(); err != nil {
		return "", c.abort(err)
	}
	staged, err := c.stage()
	if err != nil {
		return "", c.abort(err)
	}
	if _, err := git(c.Dir, "commit", "-q", "-m", c.Title); err != nil {
		return "", c.abort(err)
	}
	if _, err := git(c.Dir, "push", "-u", "origin", c.Branch); err != nil {
		return "", c.leave(fmt.Errorf("push of %s failed: %w\nzero: config not changed; the commit stays on %s", c.Branch, err, c.Branch))
	}
	body := "Changed files: " + strings.Join(staged, ", ") + "\n\nOpened by zero (ADR 0089). Not live for the team until merged."
	url, err := c.OpenMR(c.Branch, c.Title, body)
	if err != nil {
		return "", c.leave(fmt.Errorf("branch %s is pushed but its merge request failed: %w\nzero: config not changed", c.Branch, err))
	}
	if _, err := git(c.Dir, "checkout", "-q", Main); err != nil {
		return url, fmt.Errorf("merge request %s is open, but could not return to %s: %w", url, Main, err)
	}
	return url, nil
}

// Sync pulls the team config before zero up starts a workspace, so the
// workspace runs under the team's latest policy (ADR 0089, point 6). It is
// not a change: an offline pull or a dirty tree is a warning, and zero goes on
// with the local config. A rebase in progress or a conflicting pull refuses,
// as for a change. A config dir that is not a git repo, or has no origin, is
// local-only and is left alone.
func Sync(dir string) (warning string, err error) {
	if repoOK(dir) != nil {
		return "", nil
	}
	if rebaseInProgress(dir) {
		return "", rebaseRefusal(dir)
	}
	if _, err := git(dir, "remote", "get-url", "origin"); err != nil {
		return "", nil
	}
	if err := onMain(dir); err != nil {
		return "not pulled: " + err.Error(), nil
	}
	if st, err := git(dir, "status", "--porcelain"); err != nil || st != "" {
		return "not pulled: " + dir + " has local changes; zero uses the local config", nil
	}
	if _, err := git(dir, "pull", "--rebase", "origin", Main); err != nil {
		if rebaseInProgress(dir) {
			return "", rebaseRefusal(dir)
		}
		return "could not pull " + dir + ", zero uses the local config: " + err.Error(), nil
	}
	return "", nil
}

// freeBranch returns name, or name-2, name-3, ... when that name is taken
// locally or on origin. zero never reuses a branch: an earlier change's branch
// may hold its own pending merge request.
func freeBranch(dir, name string) (string, error) {
	remote, err := git(dir, "ls-remote", "--heads", "origin")
	if err != nil {
		return "", err
	}
	for n := 1; n < 100; n++ {
		cand := name
		if n > 1 {
			cand = fmt.Sprintf("%s-%d", name, n)
		}
		if _, err := git(dir, "rev-parse", "--verify", "--quiet", "refs/heads/"+cand); err == nil {
			continue
		}
		if slices.Contains(refNames(remote), cand) {
			continue
		}
		return cand, nil
	}
	return "", fmt.Errorf("no free branch name from %s; delete an old zero/config branch", name)
}

// refNames is the branch names of ls-remote --heads output.
func refNames(out string) []string {
	var names []string
	for _, line := range strings.Split(out, "\n") {
		if _, ref, ok := strings.Cut(line, "\t"); ok {
			names = append(names, strings.TrimPrefix(ref, "refs/heads/"))
		}
	}
	return names
}

func (c Change) apply() error {
	if err := c.Edit(); err != nil {
		return err
	}
	if err := ensureIgnore(c.Dir); err != nil {
		return err
	}
	return c.Validate()
}

// stage adds the change and checks what it adds: only config.yaml, .gitignore
// and workspaces.d/*.yaml, and no secret in the added lines.
func (c Change) stage() ([]string, error) {
	// Only the paths the team config may hold are staged; an untracked backup
	// or scratch file is left alone, never added and never deleted.
	var add []string
	for _, p := range []string{"config.yaml", ".gitignore", "workspaces.d"} {
		if _, err := os.Stat(filepath.Join(c.Dir, p)); err == nil {
			add = append(add, p)
		}
	}
	if len(add) > 0 {
		if _, err := git(c.Dir, append([]string{"add", "--"}, add...)...); err != nil {
			return nil, err
		}
	}
	untracked, err := git(c.Dir, "ls-files", "--others", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	for _, f := range strings.Split(untracked, "\n") {
		if f != "" && !allowed(f) {
			return nil, fmt.Errorf("%s is not in the team config's allowed files (config.yaml, .gitignore, workspaces.d/*.yaml); move it out or ignore it, then retry (ADR 0089)", f)
		}
	}
	names, err := git(c.Dir, "diff", "--cached", "--name-only")
	if err != nil {
		return nil, err
	}
	if names == "" {
		return nil, fmt.Errorf("the change has no effect on the team config; nothing to commit")
	}
	files := strings.Split(names, "\n")
	for _, f := range files {
		if !allowed(f) {
			return nil, fmt.Errorf("%s would be committed; only config.yaml, .gitignore and workspaces.d/*.yaml belong in the team config (ADR 0089)", f)
		}
	}
	diff, err := git(c.Dir, "diff", "--cached", "-U0")
	if err != nil {
		return nil, err
	}
	if file, ok := secretIn(diff); ok {
		return nil, fmt.Errorf("the change holds a secret in %s; secrets are never committed to the team config (ADR 0089); remove it and retry", file)
	}
	return files, nil
}

// abort ends a change that failed before its commit: the tracked edits and
// the branch go, the checkout is main again, and err is returned. Untracked
// files are not touched.
func (c Change) abort(err error) error {
	if _, rerr := git(c.Dir, "reset", "-q", "--hard"); rerr != nil {
		return fmt.Errorf("%w; zero could not reset %s: %v; fix it by hand", err, c.Dir, rerr)
	}
	if _, rerr := git(c.Dir, "checkout", "-q", Main); rerr != nil {
		return fmt.Errorf("%w; zero could not return to %s: %v", err, Main, rerr)
	}
	_, _ = git(c.Dir, "branch", "-D", c.Branch)
	return fmt.Errorf("%w\nzero: config not changed", err)
}

// leave ends a change that failed after its commit: the checkout goes back to
// main so the config stays as the team has it; the branch stays for a retry.
// The checkout is not forced: after the commit the tracked tree is clean (only
// allowed files were staged, and a stray untracked file was refused before the
// commit), so a plain checkout never discards work. If git refuses, the error
// says so and nothing is reset.
func (c Change) leave(err error) error {
	if _, rerr := git(c.Dir, "checkout", "-q", Main); rerr != nil {
		return fmt.Errorf("%w; zero could not return to %s: %v", err, Main, rerr)
	}
	return err
}

var allowedRe = regexp.MustCompile(`^(config\.yaml|\.gitignore|workspaces\.d/[a-z0-9-]{1,40}\.yaml)$`)

func allowed(file string) bool { return allowedRe.MatchString(file) }

var secretRe = regexp.MustCompile(`glpat-[A-Za-z0-9_-]{16,}|sk-[A-Za-z0-9]{20,}|AKIA[0-9A-Z]{16}|-----BEGIN [A-Z ]*PRIVATE KEY-----`)

// secretIn reports the file of the first added line that looks like a secret.
// The value itself is never returned.
func secretIn(diff string) (string, bool) {
	file := ""
	for _, line := range strings.Split(diff, "\n") {
		if name, ok := strings.CutPrefix(line, "+++ b/"); ok {
			file = name
			continue
		}
		if strings.HasPrefix(line, "+") && secretRe.MatchString(line) {
			return file, true
		}
	}
	return "", false
}

// ensureIgnore writes the .gitignore of the team config when it has none.
func ensureIgnore(dir string) error {
	p := filepath.Join(dir, ".gitignore")
	if _, err := os.Stat(p); err == nil {
		return nil
	}
	return os.WriteFile(p, []byte(Ignore), 0o600)
}

func repoOK(dir string) error {
	out, err := git(dir, "rev-parse", "--is-inside-work-tree")
	if err != nil || out != "true" {
		return fmt.Errorf("%s is not a git repo; the team config must be one (ADR 0089): clone the team config to %s", dir, dir)
	}
	return nil
}

func onMain(dir string) error {
	cur, err := git(dir, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return err
	}
	if cur != Main {
		return fmt.Errorf("%s is on branch %s, not %s; check out %s by hand, then retry", dir, cur, Main, Main)
	}
	return nil
}

func clean(dir string) error {
	out, err := git(dir, "status", "--porcelain")
	if err != nil {
		return err
	}
	if out != "" {
		return fmt.Errorf("%s has local changes; commit or discard them by hand, then retry: git -C %s status\nzero: config not changed", dir, dir)
	}
	return nil
}

// rebaseInProgress reports whether a rebase of the team config is still open.
func rebaseInProgress(dir string) bool {
	gd, err := git(dir, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return false
	}
	for _, d := range []string{"rebase-merge", "rebase-apply"} {
		if _, err := os.Stat(filepath.Join(gd, d)); err == nil {
			return true
		}
	}
	return false
}

// rebaseRefusal is the refusal of ADR 0089 with the commands the user runs.
func rebaseRefusal(dir string) error {
	return fmt.Errorf("pull of %s conflicts; config not changed.\nResolve, then retry:\n  git -C %s status\n  git -C %s rebase --continue   # after fixing and git add\n  git -C %s rebase --abort      # to give up the rebase", dir, dir, dir, dir)
}

// runGit runs one command. Tests replace it to record the git arguments.
var runGit = core.Sh

// git runs git in dir and returns its trimmed stdout.
func git(dir string, args ...string) (string, error) {
	return runGit("git", append([]string{"-C", dir}, args...)...)
}

// SetList sets the string list at path in the YAML file to values, keeping
// the comments and every other key. Missing mappings are created. An empty
// values list writes an empty list.
func SetList(file string, path []string, values []string) error {
	seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	for _, v := range values {
		seq.Content = append(seq.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v})
	}
	return Set(file, path, seq)
}

// Set puts val at path in the YAML file, keeping the comments and every other
// key; missing mappings are created. val is a scalar or sequence node.
func Set(file string, path []string, val *yaml.Node) error {
	doc, cur, err := load(file)
	if err != nil {
		return err
	}
	for i, key := range path[:len(path)-1] {
		next := mapValue(cur, key)
		if next == nil {
			next = &yaml.Node{Kind: yaml.MappingNode}
			cur.Content = append(cur.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, next)
		}
		if next.Kind != yaml.MappingNode {
			return fmt.Errorf("%s: %s is not a mapping", file, strings.Join(path[:i+1], "."))
		}
		cur = next
	}
	last := path[len(path)-1]
	for i := 0; i+1 < len(cur.Content); i += 2 {
		if cur.Content[i].Value == last {
			val.HeadComment = cur.Content[i+1].HeadComment
			val.LineComment = cur.Content[i+1].LineComment
			cur.Content[i+1] = val
			return write(file, &doc)
		}
	}
	cur.Content = append(cur.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: last}, val)
	return write(file, &doc)
}

// Value is the node at path in the YAML file, or nil when the path is not there.
func Value(file string, path []string) (*yaml.Node, error) {
	_, cur, err := load(file)
	if err != nil {
		return nil, err
	}
	for _, key := range path {
		if cur.Kind != yaml.MappingNode {
			return nil, nil
		}
		if cur = mapValue(cur, key); cur == nil {
			return nil, nil
		}
	}
	return cur, nil
}

// Unset removes the key at path; a missing key is not an error.
func Unset(file string, path []string) error {
	doc, cur, err := load(file)
	if err != nil {
		return err
	}
	for _, key := range path[:len(path)-1] {
		if cur = mapValue(cur, key); cur == nil || cur.Kind != yaml.MappingNode {
			return nil
		}
	}
	last := path[len(path)-1]
	for i := 0; i+1 < len(cur.Content); i += 2 {
		if cur.Content[i].Value == last {
			cur.Content = append(cur.Content[:i], cur.Content[i+2:]...)
			return write(file, &doc)
		}
	}
	return nil
}

// load reads the YAML file as a document whose top level is a mapping; a
// missing or empty file is an empty mapping.
func load(file string) (yaml.Node, *yaml.Node, error) {
	var doc yaml.Node
	if b, err := os.ReadFile(file); err == nil && len(bytes.TrimSpace(b)) > 0 {
		if err := yaml.Unmarshal(b, &doc); err != nil {
			return doc, nil, fmt.Errorf("%s: %w", file, err)
		}
	}
	if doc.Kind != yaml.DocumentNode {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode}}}
	}
	cur := doc.Content[0]
	if cur.Kind != yaml.MappingNode {
		return doc, nil, fmt.Errorf("%s: the top level is not a mapping", file)
	}
	return doc, cur, nil
}

func mapValue(m *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

// write saves doc with a two-space indent, the layout of zero's config, so a
// change shows as the lines it changes and not a re-indent of the file.
func write(file string, doc *yaml.Node) error {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return err
	}
	if err := enc.Close(); err != nil {
		return err
	}
	return os.WriteFile(file, buf.Bytes(), 0o600)
}

// User is the login name a branch is named after.
func User() string {
	if u := os.Getenv("USER"); u != "" {
		return u
	}
	out, err := exec.Command("id", "-un").Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(out))
}
