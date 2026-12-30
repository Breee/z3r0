package zero

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

const (
	walkDepth = 4     // how deep a search looks below the root of the tree
	walkCap   = 50000 // directories a search looks at, at most
	findCap   = 2000  // directories a search shows, at most
)

const newHint = "A Git repository is cloned into the sandbox; other directories are copied in read-only."

// dirNode is one directory of the tree, its children read when it opens.
type dirNode struct {
	path, name string
	git        bool // holds .git: a Git repository
	bad        bool // could not be read
	read, open bool
	parent     *dirNode
	kids       []*dirNode
}

type dirRow struct {
	n     *dirNode
	depth int
	faint bool // only on the way to a found directory
}

type walkHit struct {
	path  string
	git   bool
	depth int
}

type newWalked struct {
	gen  int
	all  []walkHit
	more bool
}

// newView makes a workspace inside the screen: a name, then directories. With
// add set it adds directories to that workspace instead.
type newView struct {
	name, err     string
	add           string
	tree          bool // the name is done, the tree is shown
	root          *dirNode
	rows          []dirRow
	cur, top      int
	hidden        bool
	typing        bool // the search is being typed
	query         string
	gen           int
	walking       bool
	all           []walkHit
	allMore, more bool
	ticked        []string
}

func isHidden(name string) bool { return strings.HasPrefix(name, ".") }

func isGit(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil
}

// load reads the child directories once; an unreadable one is marked.
func (n *dirNode) load() {
	if n.read {
		return
	}
	n.read = true
	es, err := os.ReadDir(n.path)
	n.bad = err != nil
	for _, e := range es {
		if e.IsDir() {
			p := filepath.Join(n.path, e.Name())
			n.kids = append(n.kids, &dirNode{path: p, name: e.Name(), git: isGit(p), parent: n})
		}
	}
}

// treeRoot is the home directory when dir is in it, else /.
func treeRoot(dir string) string {
	home, err := os.UserHomeDir()
	if err == nil {
		if rel, err := filepath.Rel(home, dir); err == nil && rel != ".." && !strings.HasPrefix(rel, "../") {
			return home
		}
	}
	return "/"
}

// newTree is the tree from root, opened down to dir, with the cursor on it.
func newTree(root, dir string) *newView {
	v := &newView{root: &dirNode{path: root, name: root, git: isGit(root)}}
	n := v.root
	n.load()
	n.open = true
	if rel, err := filepath.Rel(root, dir); err == nil && rel != "." {
		for _, part := range strings.Split(rel, string(filepath.Separator)) {
			i := slices.IndexFunc(n.kids, func(k *dirNode) bool { return k.name == part })
			if i < 0 {
				break
			}
			n = n.kids[i]
			n.load()
			n.open = true
			v.hidden = v.hidden || isHidden(part)
		}
	}
	v.refilter()
	v.cur = max(slices.IndexFunc(v.rows, func(r dirRow) bool { return r.n == n }), 0)
	return v
}

func (m home) openNew() (tea.Model, tea.Cmd) {
	dir, _ := os.Getwd()
	m.msg, m.mode, m.nv = "", homeNew, newTree(treeRoot(dir), dir)
	return m, nil
}

// openAddDirs opens the tree at the first directory of the workspace, to add
// more to it.
func (m home) openAddDirs(name string) (tea.Model, tea.Cmd) {
	dir, _ := os.Getwd()
	if w := m.ws[name]; w != nil && len(w.Directories) > 0 {
		dir = w.Directories[0]
	}
	v := newTree(treeRoot(dir), dir)
	v.name, v.add, v.tree = name, name, true
	m.msg, m.mode, m.nv = "", homeNew, v
	return m, nil
}

// refilter lists the rows: the open tree, or what the search found and the
// directories on the way to it.
func (v *newView) refilter() {
	v.rows, v.more = nil, false
	if v.query == "" {
		var walk func(n *dirNode, d int)
		walk = func(n *dirNode, d int) {
			v.rows = append(v.rows, dirRow{n: n, depth: d})
			if n.open {
				for _, k := range n.kids {
					if v.hidden || !isHidden(k.name) {
						walk(k, d+1)
					}
				}
			}
		}
		walk(v.root, 0)
	} else {
		q := strings.ToLower(v.query)
		keep := map[string]bool{}
		found := 0
		for _, h := range v.all {
			if !strings.Contains(strings.ToLower(filepath.Base(h.path)), q) {
				continue
			}
			if found++; found > findCap {
				v.more = true
				break
			}
			keep[h.path] = true
			for p := filepath.Dir(h.path); p != v.root.path && len(p) > len(v.root.path); p = filepath.Dir(p) {
				if _, ok := keep[p]; !ok {
					keep[p] = false
				}
			}
		}
		v.rows = append(v.rows, dirRow{n: v.root, faint: true})
		for _, h := range v.all {
			if on, ok := keep[h.path]; ok {
				v.rows = append(v.rows, dirRow{n: &dirNode{path: h.path, name: filepath.Base(h.path), git: h.git}, depth: h.depth, faint: !on})
			}
		}
		v.more = v.more || v.allMore
	}
	v.cur = min(v.cur, max(len(v.rows)-1, 0))
}

// walkDirs is every directory below root to walkDepth, without hidden ones,
// node_modules and vendor, and not inside Git repositories.
func walkDirs(gen int, root string) tea.Cmd {
	return func() tea.Msg {
		var all []walkHit
		more := false
		var walk func(dir string, d int)
		walk = func(dir string, d int) {
			es, _ := os.ReadDir(dir)
			for _, e := range es {
				n := e.Name()
				if !e.IsDir() || isHidden(n) || n == "node_modules" || n == "vendor" {
					continue
				}
				if len(all) >= walkCap {
					more = true
					return
				}
				p := filepath.Join(dir, n)
				g := isGit(p)
				all = append(all, walkHit{p, g, d})
				if !g && d < walkDepth {
					walk(p, d+1)
				}
			}
		}
		walk(root, 1)
		return newWalked{gen, all, more}
	}
}

func (m home) newKey(k, text string) (tea.Model, tea.Cmd) {
	v := *m.nv
	m.nv = &v
	v.err = ""
	if !v.tree {
		switch k {
		case "esc":
			m.mode, m.nv = m.base(), nil
		case "backspace":
			if r := []rune(v.name); len(r) > 0 {
				v.name = string(r[:len(r)-1])
			}
		case "enter":
			v.name = strings.TrimSpace(v.name)
			if err := newNameErrIn(m.wsNames(), v.name); err != nil {
				v.err = err.Error()
			} else {
				v.tree = true
			}
		default:
			v.name += text
		}
		return m, nil
	}
	if v.typing {
		switch k {
		case "esc":
			v.typing, v.query = false, ""
		case "enter":
			v.typing = false
		case "backspace":
			if r := []rune(v.query); len(r) > 0 {
				v.query = string(r[:len(r)-1])
			}
		default:
			v.query += text
		}
		v.cur = 0
		v.refilter()
		return m, nil
	}
	nk := newNewKeys(true, v.add != "")
	var r *dirRow
	if v.cur < len(v.rows) {
		r = &v.rows[v.cur]
	}
	switch {
	case is(k, nk.Back) && v.query != "":
		v.query, v.cur = "", 0
	case is(k, nk.Back):
		m.mode, m.nv = m.base(), nil
		return m, nil
	case is(k, nk.Up):
		v.cur = max(v.cur-1, 0)
	case is(k, nk.Down):
		v.cur = min(v.cur+1, max(len(v.rows)-1, 0))
	case is(k, nk.Search):
		v.typing, v.query, v.cur = true, "", 0
		if v.all == nil && !v.walking {
			v.gen++
			v.walking = true
			return m, walkDirs(v.gen, v.root.path)
		}
	case is(k, nk.Hidden):
		v.hidden = !v.hidden
	case is(k, nk.Tick) && r != nil:
		if i := slices.Index(v.ticked, r.n.path); i >= 0 {
			v.ticked = slices.Delete(slices.Clone(v.ticked), i, i+1)
		} else {
			v.ticked = append(slices.Clone(v.ticked), r.n.path)
		}
	case is(k, nk.Open) && r != nil && v.query == "":
		r.n.load()
		r.n.open = true
	case is(k, nk.Close) && r != nil && v.query == "":
		if r.n.open && r.n != v.root {
			r.n.open = false
		} else if p := r.n.parent; p != nil {
			v.cur = max(slices.IndexFunc(v.rows, func(x dirRow) bool { return x.n == p }), 0)
		}
	case is(k, nk.Create) && v.add != "":
		m.mode, m.nv = m.base(), nil
		return m.bg(v.add, "adding directories to "+v.add+" ...", "add to "+v.add, v.work(v.add))
	case is(k, nk.Create):
		m.mode, m.nv, m.pick = homeList, nil, v.name
		return m.bg(v.name, "creating "+v.name+" ...", "new "+v.name, v.work(""))
	}
	v.refilter()
	return m, nil
}

// work makes a workspace NAME with the ticked directories, or adds them to
// workspace add (when set), in-process. With none ticked, the one under the
// cursor is used.
func (v *newView) work(add string) func(io.Writer) error {
	dirs := v.ticked
	if len(dirs) == 0 && v.cur < len(v.rows) {
		dirs = []string{v.rows[v.cur].n.path}
	}
	if add != "" {
		return func(w io.Writer) error { return workFn("add "+add, dirs, w) }
	}
	return func(w io.Writer) error { return workFn("new "+v.name, dirs, w) }
}

// clipLeft keeps the end of s in w cells.
func clipLeft(s string, w int) string {
	if lipgloss.Width(s) <= w {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && lipgloss.Width("…"+string(r)) > w {
		r = r[1:]
	}
	return "…" + string(r)
}

// newLines draws the name or the tree into h lines of w cells; the key line
// is always the last.
func (m home) newLines(w, h int) []string {
	v := m.nv
	tw := max(w-2, 10)
	var lines []string
	if !v.tree {
		lines = append(lines, " "+cTitle.Render("Name of the new workspace: ")+v.name+"█",
			" "+cFaint.Render(clipTo("a-z, 0-9 and -, up to 40", tw)))
		if v.err != "" {
			lines = append(lines, " "+cBad.Render(clipTo(v.err, tw)))
		}
		lines = lines[:min(len(lines), max(h-1, 0))]
		for len(lines) < h-1 {
			lines = append(lines, "")
		}
		return append(lines, " "+cFaint.Render(clipTo("enter next · esc back", tw)))
	}
	title := v.name
	if v.add != "" {
		title = "add to " + v.add
	}
	lines = append(lines, " "+cTitle.Render(clipTo(fmt.Sprintf("%s · %d ticked", title, len(v.ticked)), tw)))
	for _, l := range wrap(newHint, tw) {
		lines = append(lines, " "+cFaint.Render(l))
	}
	if v.typing || v.query != "" {
		s := "/" + v.query
		if v.typing {
			s += "█"
		}
		switch {
		case v.walking:
			s += "  searching ..."
		case v.more:
			s += fmt.Sprintf("  %d shown, more ...", min(len(v.rows)-1, findCap))
		}
		lines = append(lines, " "+cKey.Render(clipTo(s, tw)))
	}
	body := max(h-len(lines)-1, 1)
	if v.cur < v.top {
		v.top = v.cur
	}
	if v.cur >= v.top+body {
		v.top = v.cur - body + 1
	}
	v.top = min(v.top, max(len(v.rows)-body, 0))
	for i := v.top; i < min(v.top+body, len(v.rows)); i++ {
		r := v.rows[i]
		box := "[ ] "
		if slices.Contains(v.ticked, r.n.path) {
			box = "[x] "
		}
		arrow := "▸ "
		if r.n.open && v.query == "" {
			arrow = "▾ "
		}
		name, mark := r.n.name, ""
		if r.n == v.root {
			name = r.n.path
		}
		if r.n.git {
			mark += " git"
		}
		if r.n.bad {
			mark += " (unreadable)"
		}
		lead := box + strings.Repeat("  ", min(r.depth, 12)) + arrow
		name = clipLeft(name, max(tw-lipgloss.Width(lead+mark), 1))
		l := " " + lead + name
		switch {
		case i == v.cur:
			l = cSel.Render(pad(l+mark, tw))
		case r.faint:
			l = cFaint.Render(l) + cFaint.Render(mark)
		default:
			l += cOK.Render(mark)
		}
		lines = append(lines, l)
	}
	for len(lines) < h-1 {
		lines = append(lines, "")
	}
	lines = lines[:max(h-1, 0)]
	verb := "create"
	if v.add != "" {
		verb = "add"
	}
	return append(lines, " "+cFaint.Render(clipTo("space tick · enter "+verb+" · → open · / search · . hidden · esc back", tw)))
}
