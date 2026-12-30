package zero

import (
	"bytes"
	"io"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// Everything the screen does it does by running zero, as the CLI would. The
// child has no terminal: no stdin, its own session (no /dev/tty), output
// captured. Only the agent gets the terminal (agentCmd).

type (
	bgDone struct {
		name, what, out string
		// key is the busy-map key the work was started under when it is not
		// name (a rename is busy under the old name, shown as the new one).
		key  string
		err  error
		pick bool
	}
	agentDone struct {
		name, last string
		err        error
	}
	rmUnpushed struct {
		name, text string
		err        error
	}
	doctorDone struct {
		gen int
		out string
		err error
	}
)

// readUnpushed is what zero rm prints before it asks. Tests replace it.
var readUnpushed = UnpushedOf

// workFn runs one workspace action in-process: the screen runs no zero child.
// what names it for the tests: "new NAME", "add NAME", "drop NAME", "vscode
// NAME"; args are the paths of new (create), add and drop. Tests replace it.
var workFn = func(what string, args []string, w io.Writer) error {
	verb, name, _ := strings.Cut(what, " ")
	switch verb {
	case "vscode":
		s, err := Open(name, false)
		if err != nil {
			return err
		}
		return s.Code(w)
	case "new":
		return Workspace(w, name, append([]string{"create"}, args...))
	}
	return Workspace(w, name, append([]string{verb}, args...))
}

// doctorFn is zero doctor, in-process. Tests replace it.
var doctorFn = Doctor

// lastLine is the last line of s with text in it.
func lastLine(s string) string {
	last := ""
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			last = l
		}
	}
	return last
}

// bg runs work in the background for the workspace name, one at a time per
// workspace; note is shown while it runs, what with its last line after. The
// work is in-process (ADR 0096): the screen runs no zero child.
func (m home) bg(name, note, what string, work func(io.Writer) error) (home, tea.Cmd) {
	if b := m.busy[name]; b != "" {
		m.msg = name + ": wait, " + b
		return m, nil
	}
	m.busy = maps.Clone(m.busy)
	if m.busy == nil {
		m.busy = map[string]string{}
	}
	m.busy[name] = note
	m.msg = note
	pick := m.pick == name
	return m, func() tea.Msg {
		var buf bytes.Buffer
		err := work(&buf)
		return bgDone{name: name, what: what, out: buf.String(), err: err, pick: pick}
	}
}

// bgRename renames a workspace through the API in the background.
func (m home) bgRename(from, to string) (home, tea.Cmd) {
	if b := m.busy[from]; b != "" {
		m.msg = from + ": wait, " + b
		return m, nil
	}
	m.busy = maps.Clone(m.busy)
	if m.busy == nil {
		m.busy = map[string]string{}
	}
	note := "renaming " + from + " ..."
	m.busy[from] = note
	m.msg = note
	pick := m.pick == from
	return m, func() tea.Msg {
		err := renameAPI(from, to)
		return bgDone{name: to, key: from, what: "rename " + from, err: err, pick: pick}
	}
}

// bgAPI runs down or rm through the API in the background. The screen asked
// the user already: rm answers the server's rm question yes; down has no
// question, and any question that comes back is a No (ADR 0096).
func (m home) bgAPI(name, note, what, op string) (home, tea.Cmd) {
	if b := m.busy[name]; b != "" {
		m.msg = name + ": wait, " + b
		return m, nil
	}
	m.busy = maps.Clone(m.busy)
	if m.busy == nil {
		m.busy = map[string]string{}
	}
	m.busy[name] = note
	m.msg = note
	pick := m.pick == name
	return m, func() tea.Msg {
		out, err := Action(op, name, nil, func(q Operation) bool { return op == "rm" && q.Result != nil && q.Result.Kind == "rm" }, nil)
		return bgDone{name: name, what: what, out: out, err: err, pick: pick}
	}
}

func (m home) bgEnded(msg bgDone) (home, tea.Cmd) {
	m.busy = maps.Clone(m.busy)
	key := msg.name
	if msg.key != "" {
		key = msg.key
	}
	delete(m.busy, key)
	last := lastLine(msg.out)
	switch {
	case msg.err != nil && last == "":
		last = lastLine(msg.err.Error())
	case last == "":
		last = "done"
	}
	m.msg = msg.what + ": " + last
	if msg.err != nil && msg.pick && m.pick == msg.name {
		m.pick = ""
	}
	c := m.load()
	return m, c
}

// busyNote is what runs in the background, for the status line.
func (m home) busyNote() string {
	var ns []string
	for _, n := range slices.Sorted(maps.Keys(m.busy)) {
		ns = append(ns, m.busy[n])
	}
	return strings.Join(ns, " · ")
}

// agentCmd is the agent of a workspace: the one child that gets the terminal,
// the ssh attach of `zero opencode` (attachArgv). The screen waits for it and
// comes back as it was. A sandbox that is not up fails the attach, and the
// error comes back as agentDone.
func agentCmd(name string, env []string) (*exec.Cmd, error) {
	s, err := Open(name, false)
	if err != nil {
		return nil, err
	}
	argv := attachArgv(s)
	c := exec.Command(argv[0], argv[1:]...)
	if env != nil {
		c.Env = append(os.Environ(), env...)
	}
	return c, nil
}

func (m home) runAgent(name string, env []string) (home, tea.Cmd) {
	var buf bytes.Buffer
	c, err := agentCmd(name, env)
	if err != nil {
		return m, func() tea.Msg { return agentDone{name: name, err: err} }
	}
	c.Stderr = io.MultiWriter(os.Stderr, &buf)
	return m, tea.ExecProcess(c, func(err error) tea.Msg {
		return agentDone{name: name, last: lastLine(buf.String()), err: err}
	})
}

func (m home) agentEnded(msg agentDone) (home, tea.Cmd) {
	m.msg = "agent " + msg.name + ": ended"
	if msg.err != nil {
		m.msg = "agent " + msg.name + ": " + msg.err.Error()
		if msg.last != "" {
			m.msg = "agent " + msg.name + ": " + msg.last
		}
	}
	c := m.load()
	return m, c
}

// rmView asks before the sandbox of a workspace is removed: it shows what only
// the sandbox holds, and asks y or n (default No).
type rmView struct {
	name, unpushed string
	loading        bool
}

func (m home) openRemove(name string) (tea.Model, tea.Cmd) {
	if b := m.busy[name]; b != "" {
		m.msg = name + ": wait, " + b
		return m, nil
	}
	m.mode, m.rv = homeRemove, &rmView{name: name, loading: true}
	return m, func() tea.Msg {
		t, err := readUnpushed(name)
		return rmUnpushed{name, t, err}
	}
}

func (m home) removeKey(k string) (tea.Model, tea.Cmd) {
	rk := newRemoveKeys()
	switch {
	case is(k, rk.Yes):
		v := m.rv
		m.mode, m.rv = m.base(), nil
		return m.bgAPI(v.name, "removing "+v.name+" ...", "rm "+v.name, "rm")
	case is(k, rk.No), k == "enter":
		m.mode, m.rv, m.msg = m.base(), nil, "remove "+m.rv.name+": cancelled"
	}
	return m, nil
}

func (m home) removeLines(w, h int) []string {
	v := m.rv
	tw := max(w-2, 10)
	un := v.unpushed
	if v.loading {
		un = "reading ..."
	}
	var lines []string
	for _, l := range wrap("Remove the sandbox of "+v.name+". The workspace stays; its directories on the host stay. To delete the workspace too: zero -w "+v.name+" workspace rm", tw) {
		lines = append(lines, " "+l)
	}
	lines = append(lines, "")
	for _, l := range startWrap("unpushed: "+un, tw) {
		lines = append(lines, " "+cLabel.Render(l))
	}
	lines = append(lines, "", " "+cHead.Render("Remove "+v.name+"?"))
	return fill(lines, h, footer(newRemoveKeys()), tw)
}

// fill keeps lines to h-1 and puts the key line last.
func fill(lines []string, h int, foot string, tw int) []string {
	lines = lines[:min(len(lines), max(h-1, 0))]
	for len(lines) < h-1 {
		lines = append(lines, "")
	}
	return append(lines, " "+cFaint.Render(clipTo(foot, tw)))
}

// dirView removes one directory from a workspace: pick it, then Remove or
// Cancel; Cancel is where the choice starts.
type dirView struct {
	name   string
	dirs   []string
	cur    int
	picked bool
	yes    bool
}

func (m home) openDirRemove(name string) (tea.Model, tea.Cmd) {
	w := m.ws[name]
	if w == nil || len(w.Directories) == 0 {
		return m, nil
	}
	m.mode, m.dv = homeDirRm, &dirView{name: name, dirs: slices.Clone(w.Directories)}
	return m, nil
}

func (m home) dirKey(k string) (tea.Model, tea.Cmd) {
	v := *m.dv
	m.dv = &v
	dk := newDirKeys(v.picked)
	switch {
	case is(k, dk.Back):
		m.mode, m.dv = m.base(), nil
	case is(k, dk.Up):
		v.cur = max(v.cur-1, 0)
	case is(k, dk.Down):
		v.cur = min(v.cur+1, len(v.dirs)-1)
	case is(k, dk.Switch):
		v.yes = !v.yes
	case is(k, dk.Choose) && !v.picked:
		v.picked, v.yes = true, false
	case is(k, dk.Choose) && !v.yes:
		m.mode, m.dv, m.msg = m.base(), nil, "remove directory: cancelled"
	case is(k, dk.Choose):
		m.mode, m.dv = m.base(), nil
		dir := v.dirs[v.cur]
		return m.bg(v.name, "removing a directory from "+v.name+" ...", "remove from "+v.name, func(w io.Writer) error {
			return workFn("drop "+v.name, []string{dir}, w)
		})
	}
	return m, nil
}

func (m home) dirLines(w, h int) []string {
	v := m.dv
	tw := max(w-2, 10)
	var lines []string
	if !v.picked {
		lines = append(lines, " "+clipTo("Which directory leaves "+v.name+"?", tw), "")
		for i, d := range v.dirs {
			l := "  " + clipLeft(d, tw-2)
			if i == v.cur {
				l = cSel.Render(pad("> "+clipLeft(d, tw-2), tw))
			}
			lines = append(lines, " "+l)
		}
	} else {
		for _, l := range wrap("Remove "+v.dirs[v.cur]+" from "+v.name+"? The directory itself stays; zero up applies the change.", tw) {
			lines = append(lines, " "+l)
		}
		cancel, rm := "[ Cancel ]", "[ Remove ]"
		if v.yes {
			rm = cSel.Render(rm)
		} else {
			cancel = cSel.Render(cancel)
		}
		lines = append(lines, "", " "+cancel+"  "+rm)
	}
	return fill(lines, h, footer(newDirKeys(v.picked)), tw)
}

// The doctor view runs zero doctor and shows what it said.
func (m home) openDoctor() (tea.Model, tea.Cmd) {
	m.mode, m.msg = homeDoctor, ""
	return m.runDoctor()
}

func (m home) runDoctor() (home, tea.Cmd) {
	m.docGen++
	m.docRunning = true
	m.doc = newPane()
	m = m.layout()
	gen := m.docGen
	return m, func() tea.Msg {
		var buf bytes.Buffer
		err := doctorFn(&buf)
		return doctorDone{gen, buf.String(), err}
	}
}

// doctorLine marks a line of zero doctor by its first word; the word stays,
// so the line reads the same without colour.
func doctorLine(l string) string {
	f := strings.Fields(l)
	if len(f) == 0 {
		return ""
	}
	switch f[0] {
	case "ok":
		return " " + cOK.Render(f[0]) + strings.TrimPrefix(l, f[0])
	case "FAIL":
		return " " + cBad.Render(l)
	case "warn":
		return " " + cStatus["paused"].Render(f[0]) + strings.TrimPrefix(l, f[0])
	case "na", "skip":
		return " " + cFaint.Render(l)
	}
	return " " + l
}

func (m home) doctorEnded(msg doctorDone) (home, tea.Cmd) {
	if msg.gen != m.docGen {
		return m, nil
	}
	m.docRunning = false
	p := newPane()
	p.follow = false
	for _, l := range strings.Split(strings.TrimRight(msg.out, "\n"), "\n") {
		p = p.add(doctorLine(l))
	}
	m.doc = p
	m = m.layout()
	m.doc.vp.GotoTop()
	m.docErr = ""
	if msg.err != nil {
		m.docErr = lastLine(msg.out)
		if m.docErr == "" {
			m.docErr = msg.err.Error()
		}
	}
	return m, nil
}

func (m home) doctorKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	dk := newDoctorKeys()
	switch {
	case is(k, dk.Back):
		m.mode = m.base()
		m.docGen++
	case is(k, dk.Again):
		if !m.docRunning {
			return m.runDoctor()
		}
	case is(k, dk.Up, dk.Down):
		m.doc.vp, _ = m.doc.vp.Update(msg)
	}
	return m, nil
}

func (m home) doctorLines(w, h int) []string {
	tw := max(w-2, 10)
	head := " " + cFaint.Render("zero doctor")
	switch {
	case m.docRunning:
		head = " " + cFaint.Render("running zero doctor ...")
	case m.docErr != "":
		head = " " + cBad.Render(clipTo("FAIL: "+m.docErr, tw))
	}
	lines := []string{head}
	if !m.docRunning {
		lines = append(lines, strings.Split(m.doc.vp.View(), "\n")...)
	}
	return fill(lines, h, footer(newDoctorKeys()), tw)
}
