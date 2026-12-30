package zero

import (
	"fmt"
	"io"
	"maps"
	"os"
	"strings"
	"time"

	"github.com/Breee/z3r0/internal/core"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// The mark of zero: a ring with a stroke, in half blocks.
var smallLogo = []string{"▄▀▀▀▄", "█ ▄▀█", "▀▄▄▄▀"}

type homeMode int

const (
	homeList homeMode = iota
	homeFilter
	homeCommand
	homeDetail
	homeHelp
	homeFirst
	homeStart
	homeKind
	homeOpen
	homeNew
	homeRemove
	homeDirRm
	homeDoctor
	homeStop
	homeRename
	homeRenamed
)

// tuiStatus is the word the screen shows for a sandbox status. A workspace
// without a sandbox is off, never a bare "none": the state is either on or off.
func tuiStatus(status string) string {
	if status == "none" {
		return "off"
	}
	return status
}

type (
	homeLoaded struct {
		o        *overview
		parts    []partState
		info     map[string]wsInfo
		runtimes []string
		vmOK     bool
		err      error
	}
	homeTick         struct{}
	partsSignInStart struct{}
	partsSignIn      struct{ parts []partState }
)

// home is the workspace screen behind a bare `zero` (ADR 0059).
type home struct {
	exe            string
	rows           []wsRow
	ws             map[string]*wsView
	info           map[string]wsInfo
	runtimes       []string // installed container tools
	vmOK           bool     // the MicroVM sandbox service answered
	warn           []string
	ready          bool
	sel, w, h      int
	mode           homeMode
	input, filter  string
	msg            string
	busy           map[string]string // workspace: what runs for it in the background
	want           string            // the workspace to stay on while the filter changes
	loading, again bool              // one load at a time; again: one more after it
	fr             *firstView        // the first run being asked (mode homeFirst)
	firstPolicy    *PolicyOf         // the policy the first run chose, sent with its start
	kv             *kindView         // the sandbox kind being asked (mode homeKind)
	op             *openView         // the agent or IDE to open (mode homeOpen)
	sv             *stopView         // the stop being asked (mode homeStop)
	renameFrom     string            // the workspace being renamed (mode homeRename), or the old name asked about (homeRenamed)
	renameTo       string            // the name in the config the start found (mode homeRenamed)
	st             *startView        // the start being watched (mode homeStart)
	nv             *newView          // the workspace being made (mode homeNew)
	rv             *rmView           // the remove being asked (mode homeRemove)
	dv             *dirView          // the directory being removed (mode homeDirRm)
	doc            pane              // what zero doctor said (mode homeDoctor)
	docGen         int
	docRunning     bool
	docErr         string
	pick           string     // the workspace to select once the list has it
	sp             *startProc // the child the screen owns during a start
	startGen       int        // which start messages belong to this screen
	startFlag      string     // the kind flag for the next start
	startKind      []string   // the kind flags of an approved start again
	startApprove   bool       // the next start gets --approve
	openNext       string     // the workspace whose action (openAction) runs when its start succeeds
	openAction     string     // the action of an o or v that started the sandbox: opencode or vscode
	parts          []partState
	signIns        []partState // the slow checks, kept for one minute
	signInAt       time.Time   // when their answer was received
	signInRunning  bool
	probes         partProbes
	helpTop        int // first line of the help shown

	// The detail view, on the stack above the list while dname is set.
	dname   string
	tab     int
	gen     int // bumped on every open and close; older lines are dropped
	agentOn bool
	act     pane
	agent   pane
	eff     effects
}

func homeLoadWith(p partProbes) tea.Msg {
	o, _, parts, err := overviewRead()
	if err != nil {
		return homeLoaded{err: err}
	}
	var rts []string
	if p.runtimes != nil {
		rts = p.runtimes()
	}
	return homeLoaded{o: o, parts: partsOf(parts), info: infoOf(o.rows), runtimes: rts,
		vmOK: o.vmAvailable}
}

// partsOf is the top block from the answer of zero-cp.
func partsOf(ps []Part) []partState {
	out := make([]partState, 0, len(ps))
	for _, p := range ps {
		out = append(out, partState{Name: p.Name, State: p.State, Value: p.Value, Note: p.Note, Reason: p.Reason})
	}
	return out
}

// infoOf is the detail facts of each row, read by zero-cp (in the row).
func infoOf(rows []wsRow) map[string]wsInfo {
	out := map[string]wsInfo{}
	for _, r := range rows {
		out[r.Name] = r.info
	}
	return out
}

func homeLoad() tea.Msg { return homeLoadWith(defaultPartProbes()) }

func homeTicker() tea.Cmd {
	return tea.Tick(5*time.Second, func(time.Time) tea.Msg { return homeTick{} })
}

func (m home) Init() tea.Cmd {
	return tea.Batch(homeLoad, homeTicker(), func() tea.Msg { return partsSignInStart{} })
}

// startSignIns runs the slow checks in the background. One answer at a time;
// the timestamp of the last one keeps it useful for a minute.
func (m *home) startSignIns() tea.Cmd {
	if m.signInRunning || m.probes.config == nil {
		return nil
	}
	m.signInRunning = true
	p := m.probes
	return func() tea.Msg {
		c := p.config()
		return partsSignIn{slowParts(c, p)}
	}
}

// load starts a load unless one runs; then it asks for one more after it,
// so an older answer never replaces a newer one.
func (m *home) load() tea.Cmd {
	if m.loading {
		m.again = true
		return nil
	}
	m.loading = true
	return homeLoad
}

func (m home) shown() []wsRow {
	if m.filter == "" {
		return m.rows
	}
	var out []wsRow
	for _, r := range m.rows {
		if strings.Contains(r.Name, m.filter) {
			out = append(out, r)
		}
	}
	return out
}

func (m home) cur() *wsRow {
	rs := m.shown()
	if m.sel < 0 || m.sel >= len(rs) {
		return nil
	}
	return &rs[m.sel]
}

func (m home) rowNamed(name string) *wsRow {
	for i := range m.rows {
		if m.rows[i].Name == name {
			return &m.rows[i]
		}
	}
	return nil
}

// base is the view under a dialog: the detail view while one is open.
func (m home) base() homeMode {
	if m.dname != "" {
		return homeDetail
	}
	return homeList
}

// selectName puts the selection on the named workspace, if it is shown.
func (m *home) selectName(name string) bool {
	for i, r := range m.shown() {
		if r.Name == name {
			m.sel = i
			return true
		}
	}
	return false
}

func (m *home) clamp() {
	m.sel = max(min(m.sel, len(m.shown())-1), 0)
}

func (m home) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.eff == nil {
		m.eff = noEffects{}
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m = m.layout()
	case tailOpened:
		if msg.gen != m.gen {
			return m, nil
		}
		return m, waitTail(msg.gen, msg.agent, msg.ch)
	case tailLine:
		if msg.gen != m.gen {
			return m, nil // a left view must not write into this one
		}
		if msg.agent {
			m.agent = m.agent.add(" " + msg.line)
		} else {
			m.act = m.act.add(" " + gateText(msg.line))
		}
		return m, waitTail(msg.gen, msg.agent, msg.ch)
	case tailEnded:
		if msg.gen == m.gen && msg.agent {
			m.agent.ended = true
		}
		return m, nil
	case homeTick:
		cmds := []tea.Cmd{homeTicker()}
		if !m.loading {
			cmds = append(cmds, m.load())
		}
		if !m.signInRunning && (m.signInAt.IsZero() || time.Since(m.signInAt) >= time.Minute) {
			if c := (&m).startSignIns(); c != nil {
				cmds = append(cmds, c)
			}
		}
		return m, tea.Batch(cmds...)
	case partsSignInStart:
		return m, (&m).startSignIns()
	case partsSignIn:
		m.signIns, m.signInAt, m.signInRunning = msg.parts, time.Now(), false
		return m, nil
	case startLine:
		if msg.gen != m.startGen {
			return m, nil // an older child must not write into this view
		}
		if m.mode == homeStart && m.st != nil {
			s := m.st.update(msg)
			m.st = &s
		}
		return m, m.nextStartMsg()
	case startQuestion:
		if msg.gen != m.startGen {
			return m, nil
		}
		if m.mode == homeStart && m.st != nil {
			s := m.st.update(msg)
			m.st = &s
		}
		return m, m.nextStartMsg()
	case startAnswered:
		if msg.gen != m.startGen {
			return m, nil
		}
		if m.mode == homeStart && m.st != nil {
			s := m.st.update(msg)
			m.st = &s
		}
		return m, m.nextStartMsg()
	case startExit:
		if msg.gen != m.startGen {
			return m, nil
		}
		if m.sp != nil {
			m.sp.finished = true // never signal a reaped process group
		}
		if next := m.openNext; next != "" {
			// the action of an o or v that started the sandbox: run it if it came up
			action := m.openAction
			m.openNext, m.openAction = "", ""
			if msg.err == nil && m.st != nil && next == m.st.name {
				m.mode, m.st = m.base(), nil
				opened, cmd := m.openNow(next, action, nil)
				return opened, tea.Batch(cmd, m.load())
			}
		}
		if m.mode == homeStart && m.st != nil {
			s := m.st.update(msg)
			m.st = &s
			if s.verb == "pause" {
				m.busy = maps.Clone(m.busy)
				delete(m.busy, s.name)
			}
			return m, m.load() // fresh list for when the view closes
		}
		return m, nil
	case startTick:
		if msg.gen != m.startGen {
			return m, nil
		}
		if m.mode == homeStart && m.st != nil {
			s := m.st.update(msg)
			m.st = &s
			if !s.ended {
				return m, startTickCmd(msg.gen)
			}
		}
		return m, nil
	case homeLoaded:
		m.loading = false
		if m.again {
			m.again = false
			c := m.load()
			return m, c
		}
		if msg.err != nil {
			m.msg = msg.err.Error()
			return m, nil
		}
		m.parts, m.info, m.runtimes, m.vmOK = msg.parts, msg.info, msg.runtimes, msg.vmOK
		name := ""
		if c := m.cur(); c != nil {
			name = c.Name
		}
		m.rows, m.ws, m.warn = msg.o.rows, msg.o.viewOf(), msg.o.warn
		if m.pick != "" && m.rowNamed(m.pick) != nil {
			name, m.pick = m.pick, ""
		}
		if !m.ready {
			m.ready = true
			if d, err := selectDir(); err == nil {
				for _, r := range m.rows {
					if w := m.ws[r.Name]; w != nil && w.holds(d) {
						name = r.Name
						break
					}
				}
			}
		}
		if !m.selectName(name) {
			m.clamp()
		}
	case newWalked:
		if m.mode == homeNew && m.nv != nil && msg.gen == m.nv.gen {
			v := *m.nv
			v.all, v.allMore, v.walking = msg.all, msg.more, false
			v.refilter()
			m.nv = &v
		}
		return m, nil
	case bgDone:
		return m.bgEnded(msg)
	case agentDone:
		return m.agentEnded(msg)
	case rmUnpushed:
		if m.mode == homeRemove && m.rv != nil && m.rv.name == msg.name {
			v := *m.rv
			v.loading, v.unpushed = false, msg.text
			if msg.err != nil {
				v.unpushed = "unknown (" + msg.err.Error() + ")"
			}
			m.rv = &v
		}
		return m, nil
	case doctorDone:
		return m.doctorEnded(msg)
	case tea.KeyPressMsg:
		k := msg.String()
		switch {
		case m.mode == homeStart:
			return m.startKey(k)
		case k == "ctrl+c":
			return m, tea.Quit
		case m.mode == homeFilter || m.mode == homeCommand || m.mode == homeRename:
			return m.typed(k, msg.Text)
		case m.mode == homeFirst && m.fr != nil:
			return m.firstKey(k)
		case m.mode == homeKind && m.kv != nil:
			return m.kindKey(k)
		case m.mode == homeOpen && m.op != nil:
			return m.openKey(k)
		case m.mode == homeNew && m.nv != nil:
			return m.newKey(k, msg.Text)
		case m.mode == homeRemove && m.rv != nil:
			return m.removeKey(k)
		case m.mode == homeDirRm && m.dv != nil:
			return m.dirKey(k)
		case m.mode == homeStop && m.sv != nil:
			return m.stopKey(k)
		case m.mode == homeRenamed:
			return m.renamedKey(k)
		case m.mode == homeDoctor:
			return m.doctorKey(msg)
		case m.mode == homeHelp:
			switch k {
			case "up", "k":
				m.helpTop = max(m.helpTop-1, 0)
			case "down", "j":
				m.helpTop++
			case "esc", "q", "enter", "?":
				m.mode, m.helpTop = m.base(), 0
			}
			return m, nil
		case m.mode == homeDetail:
			return m.detailKey(msg)
		}
		return m.key(k)
	}
	return m, nil
}

// typed handles a key while a filter or a command is being typed.
func (m home) typed(k, text string) (tea.Model, tea.Cmd) {
	switch k {
	case "esc":
		if m.mode == homeFilter {
			m.filter = ""
		}
		m.mode, m.input = homeList, ""
	case "backspace":
		if r := []rune(m.input); len(r) > 0 {
			m.input = string(r[:len(r)-1])
		}
	case "enter":
		c := m.input
		mode := m.mode
		m.mode, m.input = homeList, ""
		if mode == homeCommand {
			return m.run(strings.TrimSpace(c))
		}
		if to := strings.TrimSpace(c); mode == homeRename && to != "" && to != m.renameFrom {
			m.pick = to
			return m.bgRename(m.renameFrom, to)
		}
		return m, nil
	default:
		m.input += text
	}
	if m.mode == homeFilter {
		m.filter = m.input
	}
	if !m.selectName(m.want) {
		m.clamp()
	}
	return m, nil
}

// run does a command typed after the colon.
func (m home) run(c string) (tea.Model, tea.Cmd) {
	switch c {
	case "":
	case "q", "quit":
		return m, tea.Quit
	case "help":
		m.mode = homeHelp
	case "all":
		m.filter, m.sel = "", 0
	case "new":
		return m.openNew()
	case "doctor":
		return m.openDoctor()
	default:
		f := m.filter
		m.filter = ""
		if !m.selectName(c) {
			m.filter = f
			m.msg = "no command or workspace: " + c
		}
	}
	return m, nil
}

// key handles a key on the list.
func (m home) key(k string) (tea.Model, tea.Cmd) {
	m.msg = ""
	m.want = ""
	if c := m.cur(); c != nil {
		m.want = c.Name
	}
	n := len(m.shown())
	lk := newListKeys()
	switch {
	case is(k, lk.Quit):
		return m, tea.Quit
	case k == "esc":
		m.filter = ""
		if !m.selectName(m.want) {
			m.clamp()
		}
	case is(k, lk.Down):
		m.sel = min(m.sel+1, max(n-1, 0))
	case is(k, lk.Up):
		m.sel = max(m.sel-1, 0)
	case is(k, lk.Top):
		m.sel = 0
	case is(k, lk.Bottom):
		m.sel = max(n-1, 0)
	case is(k, lk.Filter):
		m.mode, m.input = homeFilter, m.filter
	case is(k, lk.Command):
		m.mode, m.input = homeCommand, ""
	case is(k, lk.Help):
		m.mode = homeHelp
	case is(k, lk.Reload):
		m.msg = "refreshing"
		c := m.load()
		return m, c
	case is(k, lk.New):
		return m.openNew()
	case is(k, lk.Doctor):
		return m.openDoctor()
	}
	c := m.cur()
	if c == nil {
		return m, nil
	}
	switch {
	case is(k, lk.Detail):
		return m.openDetail(c.Name)
	case is(k, lk.Rename):
		m.mode, m.input, m.renameFrom = homeRename, c.Name, c.Name
		return m, nil
	}
	return m.action(k, c)
}

// action runs a workspace action of the list and of the detail view. The
// screen does none itself: it runs zero in the background, watches zero up in
// its start view, or hands the terminal to the agent.
func (m home) action(k string, c *wsRow) (tea.Model, tea.Cmd) {
	a := newActionKeys()
	switch {
	case is(k, a.Open):
		m.mode, m.op = homeOpen, &openView{name: c.Name}
		return m, nil
	case is(k, a.Start):
		m.startFlag = ""
		if q := m.renamedQuestion(c.Name); q != nil {
			return q, nil
		}
		if q := m.kindQuestion(c); q != nil {
			m.mode, m.kv = homeKind, q
			return m, nil
		}
		if f := m.first(c, "up"); f != nil {
			m.mode, m.fr = homeFirst, f
			return m, nil
		}
		return m, (&m).beginStart(c.Name, nil)
	case is(k, a.Stop):
		return m.openStop(c.Name)
	case is(k, a.Remove):
		return m.openRemove(c.Name)
	}
	return m, nil
}

// open runs the agent with the terminal, or VS Code in the background. A
// sandbox that is not up is started through the API first, as zero opencode
// and zero vscode do (apiUpFirst), and the action runs when that start succeeds.
func (m home) open(name, action string, env []string) (tea.Model, tea.Cmd) {
	if r := m.rowNamed(name); r != nil && r.Status != "running" && r.Status != "none" {
		m.openNext, m.openAction = name, action
		cmd := (&m).beginStart(name, nil)
		return m, cmd
	}
	return m.openNow(name, action, env)
}

// openNow runs the action of an open once the sandbox is up: the agent, or
// VS Code in the background.
func (m home) openNow(name, action string, env []string) (tea.Model, tea.Cmd) {
	if action == "opencode" {
		return m.runAgent(name, env)
	}
	return m.bg(name, "opening VS Code for "+name+" ...", "vscode "+name, func(w io.Writer) error {
		return workFn("vscode "+name, nil, w)
	})
}

func pad(s string, w int) string {
	if n := w - lipgloss.Width(s); n > 0 {
		return s + strings.Repeat(" ", n)
	}
	return s
}

func visibleWidth(s string) int { return lipgloss.Width(s) }

// clipTo shortens s to w cells, so one header value stays on one line.
func clipTo(s string, w int) string {
	r := []rune(s)
	for len(r) > 0 && lipgloss.Width(string(r)) > w {
		r = r[:len(r)-1]
	}
	return string(r)
}

func partStyle(p partState) lipgloss.Style {
	switch p.State {
	case partOK:
		return cOK
	case partBad:
		return cBad
	}
	return cFaint
}

// partText is one part of the info block: name, value and the reason when
// it is not ok, cut to w cells.
func partText(p partState, w int) string {
	l := p.Name + ": "
	v := p.Value
	if p.Reason != "" {
		v += " (" + p.Reason + ")"
	}
	v = clipTo(v, max(w-lipgloss.Width(l), 0))
	return cLabel.Render(l) + partStyle(p).Render(v)
}

// partLine is one labelled, coloured state in the help.
func partLine(p partState) string {
	return pad(pad(cLabel.Render(clipTo(p.Name+":", 14)), 15)+partStyle(p).Render(p.Value), 28)
}

func (m home) shownParts() []partState {
	parts := append([]partState{}, m.parts...)
	if len(m.signIns) > 0 {
		return append(parts, m.signIns...)
	}
	return append(parts, unknownSignIns()...)
}

// keyMap is the key map of the view on top of the stack.
func (m home) keyMap() interface{ ShortHelp() []key.Binding } {
	switch {
	case m.mode == homeNew && m.nv != nil:
		return newNewKeys(m.nv.tree, m.nv.add != "")
	case m.mode == homeRemove:
		return newRemoveKeys()
	case m.mode == homeStop:
		return newStopKeys()
	case m.mode == homeDirRm && m.dv != nil:
		return newDirKeys(m.dv.picked)
	case m.mode == homeDoctor:
		return newDoctorKeys()
	}
	if m.dname != "" {
		return newDetailKeys(m.tab)
	}
	return newListKeys()
}

const headRows = 4

// header is the small logo on the left, the info block and the key hints in
// as many columns as fit. Narrow windows drop the hints, then the logo; below
// that a single summary line takes the place of the whole block.
func (m home) header() []string {
	version := strings.Fields(Version() + " -")[0]
	parts := append(m.shownParts(), partState{Name: "Zero", State: partOff, Value: version})
	ok, bad := 0, 0
	for _, p := range parts {
		switch p.State {
		case partOK:
			ok++
		case partBad:
			bad++
		}
	}
	const logoW, colMax, colMin, rowsMax = 12, 70, 26, 6
	hints := hintTexts(m.keyMap().ShortHelp())
	hintW := 0
	for _, h := range hints {
		hintW = max(hintW, lipgloss.Width(keysOf(h))+1+lipgloss.Width(h[1]))
	}
	infoW := func(ws []int) int {
		n := 0
		for _, w := range ws {
			n += w + 2
		}
		return n
	}
	// natural is the width of each column of parts at rows per column, each
	// cut to most cells.
	natural := func(rows, most int) []int {
		nat := make([]int, (len(parts)+rows-1)/rows)
		for i, p := range parts {
			nat[i/rows] = min(max(nat[i/rows], lipgloss.Width(partText(p, most))), most)
		}
		return nat
	}
	// The fewest rows that fit next to the logo, the reasons cut as little
	// as they must; the hints take what is left. Else no logo, the columns
	// shrunk evenly; else the summary line.
	rows, showLogo := 0, false
	var widths []int
	for r := headRows; r <= rowsMax && rows == 0; r++ {
		for most := colMax; most >= colMin && rows == 0; most -= 4 {
			if nat := natural(r, most); m.w >= logoW+infoW(nat) {
				rows, showLogo, widths = r, true, nat
			}
		}
	}
	if rows == 0 {
		cols := max(m.w/(colMin+2), 1)
		rows = (len(parts) + cols - 1) / cols
		if rows > rowsMax {
			return []string{clipTo(fmt.Sprintf("Zero: %s parts: %d ok, %d problem", version, ok, bad), m.w)}
		}
		rows = max(rows, headRows)
		widths = natural(rows, colMax)
		for i := range widths {
			widths[i] = min(widths[i], m.w/len(widths)-2)
		}
	}
	cols := len(widths)
	left := infoW(widths)
	if showLogo {
		left += logoW
	}
	hintCols := min((m.w-left)/(hintW+2), (len(hints)+rows-1)/rows)
	if !showLogo {
		hintCols = 0
	}

	lines := make([]string, rows)
	for i := range lines {
		l := ""
		if showLogo {
			mark := ""
			if i < len(smallLogo) {
				mark = cLogo.Render(smallLogo[i])
			}
			if i == 1 {
				mark += " " + cHead.Render("Z3R0")
			}
			l = pad(mark, logoW)
		}
		for c := range cols {
			cell := ""
			if j := c*rows + i; j < len(parts) {
				cell = partText(parts[j], widths[c])
			}
			l += pad(cell, widths[c]+2)
		}
		for c := range hintCols {
			if j := c*rows + i; j < len(hints) {
				l += pad(cKey.Render(keysOf(hints[j]))+" "+hints[j][1], hintW+2)
			}
		}
		lines[i] = strings.TrimRight(l, " ")
	}
	return lines
}

// box frames the lines, with the title in the top edge, to w by h cells.
func box(title string, lines []string, w, h int) string {
	in := w - 2
	t := lipgloss.NewStyle().MaxWidth(max(in-2, 0)).Render(" " + title + " ")
	fill := max(in-lipgloss.Width(t), 0)
	out := []string{cFrame.Render("┌"+strings.Repeat("─", fill/2)) + cTitle.Render(t) + cFrame.Render(strings.Repeat("─", fill-fill/2)+"┐")}
	for i := 0; i < h-2; i++ {
		l := ""
		if i < len(lines) {
			l = lines[i]
		}
		l = lipgloss.NewStyle().MaxWidth(in).Render(l)
		out = append(out, cFrame.Render("│")+pad(l, in)+cFrame.Render("│"))
	}
	out = append(out, cFrame.Render("└"+strings.Repeat("─", in)+"┘"))
	return strings.Join(out, "\n")
}

// listColumns are the cells of a row of the table.
// listColumns are the cells of a row of the list, the MR cell as a link.
func (m home) listColumns(r wsRow) []string {
	if !m.wideList() {
		return []string{r.Name, m.sandboxCell(r), tuiStatus(r.Status), m.mrCell(r.Name)}
	}
	return []string{r.Name, m.sandboxCell(r), tuiStatus(r.Status), r.usage.Agent, r.usage.CPU, r.usage.Mem, m.mrCell(r.Name)}
}

// wideList: the AGENT, CPU and MEM columns need room; under 80 columns the
// list keeps its four columns (STATE stays readable).
func (m home) wideList() bool { return m.w >= 80 }

// sandboxCell is the container tool the sandbox runs on, "-" without one.
func (m home) sandboxCell(r wsRow) string {
	if k := m.info[r.Name].kind; k != "" {
		return k
	}
	return "-"
}

// mrCell is the newest saved merge request of a workspace, as a link; "-"
// when the gate has opened none. Whether it is still open is not known yet
// (#395), so the cell says only what was saved.
func (m home) mrCell(name string) string {
	mrs := m.info[name].mrs
	if len(mrs) == 0 {
		return cFaint.Render("-")
	}
	last := mrs[len(mrs)-1]
	return mrLink(last)
}

// mrLink is the label of a merge request, !iid, as a clickable link to its
// web URL (OSC 8 in terminals that support it).
func mrLink(r mrRecord) string {
	label := "!" + mrIID(r.URL)
	return lipgloss.NewStyle().Hyperlink(r.URL).Render(label)
}

// mrIID is the number after /merge_requests/ in a web URL, or "?" when the
// URL has none.
func mrIID(url string) string {
	_, iid, ok := strings.Cut(url, "/merge_requests/")
	if !ok {
		return "?"
	}
	if i := strings.IndexAny(iid, "/?#"); i >= 0 {
		iid = iid[:i]
	}
	return iid
}

// table is the list: the bubbles table with the selected row, its header and
// the rows that fit in h lines. It replaces the hand-drawn columns (#392).
func (m home) table(w, h int) []string {
	rs := m.shown()
	out := []string{}
	if !m.ready {
		return []string{" " + cFaint.Render("loading...")}
	}
	if len(rs) == 0 {
		return []string{" " + cFaint.Render("no workspaces yet; press n to add one"),
			" " + cFaint.Render("or start one in a Git repository: zero up")}
	}
	head := []string{"WORKSPACE", "SANDBOX", "STATE", "MRs"}
	if m.wideList() {
		head = []string{"WORKSPACE", "SANDBOX", "STATE", "AGENT", "CPU", "MEM", "MRs"}
	}
	rows := make([]table.Row, 0, len(rs))
	for _, r := range rs {
		rows = append(rows, m.listColumns(r))
	}
	t := newWorkspaceTable(head, rows, max(w, 10), max(h-1, 1))
	t.SetCursor(m.sel)
	out = append(out, strings.Split(t.View(), "\n")...)
	if len(out) > h {
		out = out[:h]
	}
	return out
}

// listLegend explains the columns of the list, in the help.
var listLegend = []string{
	"STATUS: running, paused, none (no sandbox), unknown (the sandbox service did not answer; check: zero doctor)",
	"SANDBOX: the container tool the sandbox runs on, or vm",
	"DIRS: how many directories the workspace holds",
	"ACCESS: GitLab sign-in and time left; id: granted to the sandbox's identity",
	"RULES: ok, or changed: zero up applies the change",
	"LAST: time since the last push, fetch or access request of the sandbox",
}

// helpLines is the whole help of the view under it: its keys, for the list
// the legend and the commands, then every part with its note.
func (m home) helpLines(w int) []string {
	var groups [][]key.Binding
	if m.dname != "" {
		groups = newDetailKeys(m.tab).FullHelp()
	} else {
		groups = newListKeys().FullHelp()
	}
	lines := []string{" " + cTitle.Render("keys:")}
	rows := helpRows(groups)
	perRow := min(max(w/26, 1), 4)
	for i := 0; i < len(rows); i += perRow {
		l := " "
		for _, h := range rows[i:min(i+perRow, len(rows))] {
			l += pad(pad(cKey.Render(keysOf(h)), 13)+h[1], 26)
		}
		lines = append(lines, l)
	}
	if m.dname == "" {
		lines = append(lines, " :NAME goes there, :all, :new, :q", " zero tutorial: the guided start again", "", " "+cTitle.Render("columns:"))
		for _, l := range listLegend {
			for _, wl := range wrapWords(l, max(w-3, 1)) {
				lines = append(lines, "   "+wl)
			}
		}
	}
	lines = append(lines, "", " "+cTitle.Render("parts:"))
	for _, p := range m.shownParts() {
		lines = append(lines, " "+partLine(p))
		for _, l := range wrapWords(p.Note, max(w-3, 1)) {
			lines = append(lines, "   "+l)
		}
	}
	return lines
}

// helpView is the help scrolled to helpTop, with the key line at the bottom.
func (m home) helpView(w, h int) []string {
	all := m.helpLines(w)
	body := max(h-1, 1)
	top := min(m.helpTop, max(len(all)-body, 0))
	end := min(top+body, len(all))
	out := append([]string{}, all[top:end]...)
	for len(out) < body {
		out = append(out, "")
	}
	return append(out, cFaint.Render(" ↑/↓ scroll · esc back"))
}

// wrapWords breaks s into lines of at most w cells, at spaces.
func wrapWords(s string, w int) []string {
	words := strings.Fields(s)
	if len(words) == 0 {
		return []string{""}
	}
	var out []string
	l := words[0]
	for _, word := range words[1:] {
		if lipgloss.Width(l)+1+lipgloss.Width(word) > w {
			out = append(out, l)
			l = word
			continue
		}
		l += " " + word
	}
	return append(out, l)
}

// headerLines is the top block when the view shows one: the first run and
// the help need the room.
func (m home) headerLines() []string {
	if m.h < 20 || m.mode == homeFirst || m.mode == homeHelp {
		return nil
	}
	return m.header()
}

// bodyHeight is the number of lines inside the box.
func (m home) bodyHeight() int {
	n := m.h - len(m.headerLines()) - 1 - 2
	if m.mode == homeFilter || m.mode == homeCommand || m.mode == homeRename {
		n--
	}
	return n
}

func (m home) crumbs(last string) string {
	c := "workspaces > " + m.dname + " > " + strings.ToLower(tabNames[m.tab])
	if last != "" {
		c += " > " + last
	}
	return c
}

// frame is the whole screen as text.
func (m home) frame() string {
	if m.w == 0 {
		return ""
	}
	if m.w < 20 || m.h < 8 {
		return "zero: the window is too small"
	}
	head := m.headerLines()
	out := append([]string{}, head...)
	switch m.mode {
	case homeFilter:
		out = append(out, cKey.Render("/")+m.input+"█")
	case homeCommand:
		out = append(out, cKey.Render(":")+m.input+"█")
	case homeRename:
		out = append(out, cKey.Render("new name: ")+m.input+"█"+cFaint.Render("  enter rename, esc cancel"))
	}
	bh := m.bodyHeight() + 2
	switch {
	case m.mode == homeStart && m.st != nil:
		out = append(out, box("start("+m.st.name+")", m.st.lines(m.w-2, bh-2), m.w, bh))
	case m.mode == homeKind && m.kv != nil:
		out = append(out, box("start("+m.kv.name+")", m.kindLines(), m.w, bh))
	case m.mode == homeOpen && m.op != nil:
		out = append(out, box("open("+m.op.name+")", m.openLines(), m.w, bh))
	case m.mode == homeNew && m.nv != nil && m.nv.add != "":
		out = append(out, box(m.crumbs("add directories"), m.newLines(m.w-2, bh-2), m.w, bh))
	case m.mode == homeNew && m.nv != nil:
		out = append(out, box("workspaces > new", m.newLines(m.w-2, bh-2), m.w, bh))
	case m.mode == homeRemove && m.rv != nil:
		out = append(out, box("remove("+m.rv.name+")", m.removeLines(m.w-2, bh-2), m.w, bh))
	case m.mode == homeDirRm && m.dv != nil:
		out = append(out, box(m.crumbs("remove directory"), m.dirLines(m.w-2, bh-2), m.w, bh))
	case m.mode == homeRenamed:
		out = append(out, box("rename("+m.renameTo+")", m.renamedLines(m.w-2, bh-2), m.w, bh))
	case m.mode == homeStop && m.sv != nil:
		out = append(out, m.stopModal(bh))
	case m.mode == homeDoctor:
		out = append(out, box("doctor", m.doctorLines(m.w-2, bh-2), m.w, bh))
	case m.mode == homeFirst && m.fr != nil:
		out = append(out, box("first run("+m.fr.name+")", m.firstLines(m.w-2, bh-2), m.w, bh))
	case m.mode == homeHelp && m.dname != "":
		out = append(out, box(m.crumbs("help"), m.helpView(m.w-2, bh-2), m.w, bh))
	case m.mode == homeHelp:
		out = append(out, box("help", m.helpView(m.w-2, bh-2), m.w, bh))
	case m.dname != "":
		out = append(out, box(m.crumbs(""), m.detailLines(m.w-2, bh-2), m.w, bh))
	default:
		scope := "all"
		if m.filter != "" {
			scope = "/" + m.filter
		}
		out = append(out, box(fmt.Sprintf("workspaces(%s)[%d]", scope, len(m.shown())), m.table(m.w-2, bh-2), m.w, bh))
	}
	status := m.msg
	if status == "" {
		status = m.busyNote()
	}
	if status == "" && len(m.warn) > 0 {
		status = m.warn[0]
	}
	if status == "" && m.mode == homeNew {
		status = "esc back · ctrl+c quit"
	}
	if status == "" && !strings.Contains(strings.Join(head, ""), "<?>") && m.mode != homeHelp {
		status = "? help · q quit"
	}
	out = append(out, cFaint.Render(lipgloss.NewStyle().MaxWidth(m.w).Render(" "+status)))
	return strings.Join(out, "\n")
}

// stopModal draws the stop question as a box centred over the screen, on top
// of the workspace list, so it reads as a dialog and not a new page.
func (m home) stopModal(bh int) string {
	w := min(max(m.w*2/3, 40), m.w-4)
	h := min(10, bh)
	x := max((m.w-w)/2, 0)
	y := max((bh-h)/2, 0)
	base := strings.Split(box("workspaces", m.table(m.w-2, bh-2), m.w, bh), "\n")
	dlg := strings.Split(box("stop("+m.sv.name+")", m.stopLines(w-2, h-2), w, h), "\n")
	for i, l := range dlg {
		if y+i < len(base) {
			base[y+i] = ansi.Truncate(base[y+i], x, "") + l + ansi.TruncateLeft(base[y+i], x+w, "")
		}
	}
	return strings.Join(base, "\n")
}

func (m home) View() tea.View {
	v := tea.NewView(m.frame())
	v.AltScreen = true
	v.WindowTitle = "zero"
	return v
}

// Interactive reports whether zero talks to a person at a terminal.
func Interactive() bool { return core.IsTerminal(os.Stdin) && core.IsTerminal(os.Stdout) }

// Home shows the workspace screen until the person leaves it. Nothing is
// handed over: it returns nil arguments, kept for the shape screenArgs takes.
func Home(exe string) ([]string, error) {
	eff := newTailRunner()
	m := home{exe: exe, loading: true, probes: defaultPartProbes(), eff: eff}
	res, err := tea.NewProgram(m).Run()
	eff.StopAll() // the screen is gone: no child may outlive it
	if err != nil {
		return nil, err
	}
	m = res.(home)
	m.closeStart()
	return nil, nil
}
