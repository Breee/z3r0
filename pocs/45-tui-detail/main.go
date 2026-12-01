// PoC 45 (#203): a detail view for the k9s-style workspace screen. A view
// stack (list -> detail -> back), four tabs, a small-logo header, a live
// tail of gate.log, a followed child (agent log), a typed-name confirm and
// one key map per view that feeds handlers, hints and help.
//
//	poc45 mkstate DIR           make a fake state dir with three workspaces
//	poc45 run DIR               the screen (needs a terminal, else exit 2)
//	poc45 frame W H SCRIPT      print a canned frame, no terminal
package main

import (
	"bufio"
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/term"
)

//go:embed child.sh
var childScript string

// maxLines caps each followed buffer.
const maxLines = 500

// ---------------------------------------------------------------- styles

type styles struct {
	good, bad, key, frame, title, faint, logo, sel lipgloss.Style
	color                                          bool
}

func newStyles(color bool) styles {
	p := lipgloss.NewStyle()
	if !color {
		return styles{p, p, p, p, p, p, p, p, false}
	}
	c := func(n string) lipgloss.Style { return p.Foreground(lipgloss.Color(n)) }
	return styles{
		good: c("10"), bad: c("9"), key: c("12").Bold(true), frame: c("6"),
		title: c("14").Bold(true), faint: p.Faint(true), logo: c("13"),
		sel: p.Reverse(true), color: true,
	}
}

func (s styles) help() help.Model {
	h := help.New()
	if !s.color {
		p := lipgloss.NewStyle()
		h.Styles = help.Styles{Ellipsis: p, ShortKey: p, ShortDesc: p, ShortSeparator: p, FullKey: p, FullDesc: p, FullSeparator: p}
	}
	return h
}

// ---------------------------------------------------------------- keys

// One key map per view. Update matches on these bindings, and the hint
// line, the header hints and the ? help are drawn from the same values.

type listKeys struct{ Up, Down, Open, Remove, Help, Quit key.Binding }

func (k listKeys) ShortHelp() []key.Binding { return []key.Binding{k.Open, k.Remove, k.Help, k.Quit} }
func (k listKeys) FullHelp() [][]key.Binding {
	return [][]key.Binding{{k.Up, k.Down, k.Open}, {k.Remove, k.Help, k.Quit}}
}

type detailKeys struct {
	Back, Prev, Next, Tab, Bottom, Wrap, Up, Down, Help, Quit key.Binding
	// Tabs is the one hint for Prev, Next and Tab; its keys are theirs.
	Tabs key.Binding
}

func (k detailKeys) ShortHelp() []key.Binding {
	return []key.Binding{k.Back, k.Tabs, k.Bottom, k.Wrap, k.Help}
}
func (k detailKeys) FullHelp() [][]key.Binding {
	return [][]key.Binding{{k.Back, k.Prev, k.Next, k.Tab}, {k.Up, k.Down, k.Bottom, k.Wrap}, {k.Help, k.Quit}}
}

type confirmKeys struct{ Switch, Confirm, Cancel key.Binding }

func (k confirmKeys) ShortHelp() []key.Binding { return []key.Binding{k.Switch, k.Confirm, k.Cancel} }
func (k confirmKeys) FullHelp() [][]key.Binding {
	return [][]key.Binding{k.ShortHelp()}
}

func b(keys []string, hk, desc string) key.Binding {
	return key.NewBinding(key.WithKeys(keys...), key.WithHelp(hk, desc))
}

func newListKeys() listKeys {
	return listKeys{
		Up:     b([]string{"up", "k"}, "↑/k", "up"),
		Down:   b([]string{"down", "j"}, "↓/j", "down"),
		Open:   b([]string{"enter"}, "enter", "open"),
		Remove: b([]string{"x"}, "x", "remove"),
		Help:   b([]string{"?"}, "?", "help"),
		Quit:   b([]string{"q", "ctrl+c"}, "q", "quit"),
	}
}

func newDetailKeys() detailKeys {
	k := detailKeys{
		Back:   b([]string{"esc"}, "esc", "back"),
		Prev:   b([]string{"left", "shift+tab"}, "←/shift+tab", "prev tab"),
		Next:   b([]string{"right", "tab"}, "→/tab", "next tab"),
		Tab:    b([]string{"1", "2", "3", "4"}, "1-4", "tab"),
		Bottom: b([]string{"G", "end"}, "G", "follow"),
		Wrap:   b([]string{"w"}, "w", "wrap"),
		Up:     b([]string{"up", "k", "pgup"}, "↑/k", "scroll up"),
		Down:   b([]string{"down", "j", "pgdown"}, "↓/j", "scroll down"),
		Help:   b([]string{"?"}, "?", "help"),
		Quit:   b([]string{"q", "ctrl+c"}, "q", "quit"),
	}
	var all []string
	for _, x := range []key.Binding{k.Prev, k.Next, k.Tab} {
		all = append(all, x.Keys()...)
	}
	k.Tabs = b(all, "←/→ 1-4", "tab")
	return k
}

func newConfirmKeys() confirmKeys {
	return confirmKeys{
		Switch:  b([]string{"tab", "left", "right"}, "tab", "switch"),
		Confirm: b([]string{"enter"}, "enter", "choose"),
		Cancel:  b([]string{"esc"}, "esc", "cancel"),
	}
}

// ---------------------------------------------------------------- state

type workspace struct {
	name, status, identity, forgePath, grant string
	caps                                     []string
}

func readFile(dir, name string) string {
	b, _ := os.ReadFile(filepath.Join(dir, name))
	return strings.TrimSpace(string(b))
}

func loadState(dir string) []workspace {
	ents, _ := os.ReadDir(dir)
	var out []workspace
	for _, e := range ents {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		d := filepath.Join(dir, e.Name())
		w := workspace{
			name: e.Name(), status: readFile(d, "poc.status"), identity: readFile(d, "identity.id"),
			forgePath: readFile(d, "forge.path"), grant: readFile(d, "forge.grant"),
		}
		if c := readFile(d, "caps"); c != "" {
			w.caps = strings.Fields(c)
		}
		if w.status == "" {
			w.status = "none"
		}
		out = append(out, w)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
}

func gateRecord(t time.Time, sandbox, decision, ref, reason string) string {
	rec := map[string]string{
		"time": t.UTC().Format(time.RFC3339), "sandbox": sandbox, "ref": ref,
		"old": "1111111", "new": "2222222", "decision": decision, "reason": reason,
	}
	bs, _ := json.Marshal(rec)
	return string(bs)
}

// mkstate writes the files zero keeps per workspace. poc.status stands in
// for the status zero gets from the gateway.
func mkstate(dir string) error {
	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	files := map[string]map[string]string{
		"developer": {"poc.status": "running", "caps": "git-push mr-create", "forge.path": "group/developer",
			"forge.grant": "push to refs/heads/zero/*", "identity.id": "spiffe://zero/ws/developer"},
		"cve":  {"poc.status": "paused", "caps": "git-push", "forge.path": "group/cve"},
		"apps": {},
	}
	var log strings.Builder
	decisions := []string{"allow", "deny", "granted", "refused"}
	for i := 0; i < 40; i++ {
		log.WriteString(gateRecord(base.Add(time.Duration(i)*time.Second), "developer", decisions[i%4],
			"refs/heads/zero/f"+strconv.Itoa(i), "rule "+strconv.Itoa(i)) + "\n")
	}
	files["developer"]["gate.log"] = log.String()
	files["cve"]["gate.log"] = gateRecord(base, "cve", "deny", "refs/heads/main", "protected branch") + "\n"
	for ws, fs := range files {
		d := filepath.Join(dir, ws)
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
		for n, c := range fs {
			if err := os.WriteFile(filepath.Join(d, n), []byte(c), 0o600); err != nil {
				return err
			}
		}
	}
	return nil
}

// ---------------------------------------------------------------- effects

// effects is what the model asks for; it never runs them itself. Each is
// called from a tea.Cmd, so Update stays pure. Tail and Agent return a
// channel that is closed when the source ends or is stopped.
type effects interface {
	Tail(name string) <-chan string
	Agent(name string) <-chan string
	Stop(why string)
}

type noEffects struct{}

func (noEffects) Tail(string) <-chan string  { return nil }
func (noEffects) Agent(string) <-chan string { return nil }
func (noEffects) Stop(string)                {}

// ---------------------------------------------------------------- messages

type tailOpened struct {
	gen int
	ch  <-chan string
}
type agentOpened struct {
	gen int
	ch  <-chan string
}
type gateLine struct {
	gen  int
	line string
	ch   <-chan string
}
type agentLine struct {
	gen  int
	line string
	ch   <-chan string
}
type sourceEnded struct{ gen int }

// waitGate waits for one line and is issued again for every message.
func waitGate(gen int, ch <-chan string) tea.Cmd {
	return func() tea.Msg {
		l, ok := <-ch
		if !ok {
			return sourceEnded{gen}
		}
		return gateLine{gen, l, ch}
	}
}

func waitAgent(gen int, ch <-chan string) tea.Cmd {
	return func() tea.Msg {
		l, ok := <-ch
		if !ok {
			return sourceEnded{gen}
		}
		return agentLine{gen, l, ch}
	}
}

// ---------------------------------------------------------------- panes

// pane is a followed buffer in a viewport. follow is true while the view is
// at the bottom; new lines then keep it there.
type pane struct {
	vp     viewport.Model
	lines  []string
	follow bool
}

func newPane() pane {
	vp := viewport.New()
	return pane{vp: vp, follow: true}
}

func (p pane) add(line string) pane {
	p.lines = append(p.lines, line)
	if len(p.lines) > maxLines {
		p.lines = append([]string(nil), p.lines[len(p.lines)-maxLines:]...)
	}
	p.vp.SetContentLines(append([]string(nil), p.lines...))
	if p.follow {
		p.vp.GotoBottom()
	}
	return p
}

func (p pane) size(w, h int) pane {
	p.vp.SetWidth(w)
	p.vp.SetHeight(h)
	if p.follow {
		p.vp.GotoBottom()
	}
	return p
}

func (p pane) key(msg tea.KeyPressMsg) pane {
	p.vp, _ = p.vp.Update(msg)
	p.follow = p.vp.AtBottom()
	return p
}

func (p pane) bottom() pane {
	p.vp.GotoBottom()
	p.follow = true
	return p
}

// ---------------------------------------------------------------- model

var tabNames = []string{"Overview", "Activity", "Agent log", "Access"}

const (
	tabOverview = iota
	tabActivity
	tabAgent
	tabAccess
)

type confirm struct {
	name, typed string
	onRemove    bool
	note        string
}

type header struct{ gitlab, identity, helper, context string }

type model struct {
	w, h    int
	st      styles
	eff     effects
	wss     []workspace
	sel     int
	hdr     header
	detail  bool
	tab     int
	gen     int // bumped on every detail open; stale messages are dropped
	agentOn bool
	act     pane
	agent   pane
	help    bool
	confirm *confirm
	removed string
	lk      listKeys
	dk      detailKeys
	ck      confirmKeys
}

func newModel(wss []workspace, eff effects, color bool) model {
	return model{
		st: newStyles(color), eff: eff, wss: wss,
		hdr: header{
			gitlab:   "not signed in (token in GITLAB_TOKEN is refused)",
			identity: "on", helper: "running", context: "zero-demo",
		},
		act: newPane(), agent: newPane(),
		lk: newListKeys(), dk: newDetailKeys(), ck: newConfirmKeys(),
	}
}

func (m model) Init() tea.Cmd { return nil }

func (m model) current() workspace {
	if m.sel < len(m.wss) {
		return m.wss[m.sel]
	}
	return workspace{}
}

// keyMap is the map of the view on top of the stack.
func (m model) keyMap() help.KeyMap {
	switch {
	case m.confirm != nil:
		return m.ck
	case m.detail:
		k := m.dk
		k.Wrap.SetEnabled(m.tab == tabAgent)
		k.Bottom.SetEnabled(m.tab == tabActivity || m.tab == tabAgent)
		k.Up.SetEnabled(m.tab == tabActivity || m.tab == tabAgent)
		k.Down.SetEnabled(m.tab == tabActivity || m.tab == tabAgent)
		return k
	}
	return m.lk
}

func (m model) crumbs() []string {
	c := []string{"workspaces"}
	if m.detail {
		c = append(c, m.current().name, strings.ToLower(tabNames[m.tab]))
	}
	if m.confirm != nil {
		c = append(c, m.confirm.name, "remove")
	}
	if m.help {
		c = append(c, "help")
	}
	return c
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		return m.layout(), nil
	case tailOpened:
		if msg.gen != m.gen || msg.ch == nil {
			return m, nil
		}
		return m, waitGate(msg.gen, msg.ch)
	case agentOpened:
		if msg.gen != m.gen || msg.ch == nil {
			return m, nil
		}
		return m, waitAgent(msg.gen, msg.ch)
	case gateLine:
		if msg.gen != m.gen {
			return m, nil
		}
		m.act = m.act.add(m.gateText(msg.line))
		return m, waitGate(msg.gen, msg.ch)
	case agentLine:
		if msg.gen != m.gen {
			return m, nil
		}
		m.agent = m.agent.add(msg.line)
		return m, waitAgent(msg.gen, msg.ch)
	case tea.KeyPressMsg:
		return m.keyPress(msg)
	}
	return m, nil
}

func (m model) keyPress(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.confirm != nil {
		return m.confirmKey(msg)
	}
	if m.help {
		if key.Matches(msg, m.lk.Quit) && msg.String() == "ctrl+c" {
			return m, m.quit()
		}
		m.help = false // any key closes help
		return m, nil
	}
	if m.detail {
		return m.detailKey(msg)
	}
	k := m.lk
	switch {
	case key.Matches(msg, k.Quit):
		return m, m.quit()
	case key.Matches(msg, k.Help):
		m.help = true
	case key.Matches(msg, k.Up):
		m.sel = max(m.sel-1, 0)
	case key.Matches(msg, k.Down):
		m.sel = min(m.sel+1, len(m.wss)-1)
	case key.Matches(msg, k.Remove):
		if len(m.wss) > 0 {
			m.confirm = &confirm{name: m.current().name}
		}
	case key.Matches(msg, k.Open):
		if len(m.wss) == 0 {
			return m, nil
		}
		m.detail, m.tab, m.agentOn = true, tabOverview, false
		m.gen++
		m.act, m.agent = newPane(), newPane()
		m = m.layout()
		eff, name, gen := m.eff, m.current().name, m.gen
		return m, func() tea.Msg { return tailOpened{gen, eff.Tail(name)} }
	}
	return m, nil
}

func (m model) quit() tea.Cmd {
	eff := m.eff
	return tea.Sequence(func() tea.Msg { eff.Stop("quit"); return nil }, tea.Quit)
}

func (m model) setTab(t int) (model, tea.Cmd) {
	m.tab = (t + len(tabNames)) % len(tabNames)
	m = m.layout()
	if m.tab == tabAgent && !m.agentOn {
		m.agentOn = true
		eff, name, gen := m.eff, m.current().name, m.gen
		return m, func() tea.Msg { return agentOpened{gen, eff.Agent(name)} }
	}
	return m, nil
}

func (m model) detailKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := m.keyMap().(detailKeys)
	switch {
	case key.Matches(msg, k.Quit):
		return m, m.quit()
	case key.Matches(msg, k.Help):
		m.help = true
	case key.Matches(msg, k.Back):
		m.detail, m.agentOn = false, false
		m.gen++
		eff := m.eff
		return m, func() tea.Msg { eff.Stop("back"); return nil }
	case key.Matches(msg, k.Prev):
		return m.setTab(m.tab - 1)
	case key.Matches(msg, k.Next):
		return m.setTab(m.tab + 1)
	case key.Matches(msg, k.Tab):
		return m.setTab(int(msg.String()[0] - '1'))
	case key.Matches(msg, k.Wrap):
		m.agent.vp.SoftWrap = !m.agent.vp.SoftWrap
		if m.agent.follow {
			m.agent = m.agent.bottom()
		}
	case key.Matches(msg, k.Bottom):
		if m.tab == tabActivity {
			m.act = m.act.bottom()
		} else {
			m.agent = m.agent.bottom()
		}
	case key.Matches(msg, k.Up, k.Down):
		if m.tab == tabActivity {
			m.act = m.act.key(msg)
		} else {
			m.agent = m.agent.key(msg)
		}
	}
	return m, nil
}

func (m model) confirmKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	c := *m.confirm
	k := m.ck
	switch {
	case key.Matches(msg, k.Cancel):
		m.confirm = nil
	case key.Matches(msg, k.Switch):
		c.onRemove = !c.onRemove
		m.confirm = &c
	case key.Matches(msg, k.Confirm):
		if !c.onRemove {
			m.confirm = nil // Cancel: nothing happens
			return m, nil
		}
		if c.typed != c.name {
			c.note = "type the name to remove"
			m.confirm = &c
			return m, nil
		}
		m.removed = c.name
		m.confirm = nil
		return m, m.quit()
	case msg.String() == "backspace":
		if r := []rune(c.typed); len(r) > 0 {
			c.typed = string(r[:len(r)-1])
		}
		m.confirm = &c
	default:
		if t := msg.Text; t != "" {
			c.typed += t
			c.note = ""
			m.confirm = &c
		}
	}
	return m, nil
}

// ---------------------------------------------------------------- view

var smallLogo = []string{"▄▀▀▀▄", "█ ▄▀█", "▀▄▄▄▀"}

func clip(s string, w int) string {
	if w <= 0 {
		return ""
	}
	r := []rune(s)
	for len(r) > 0 && lipgloss.Width(string(r)) > w {
		r = r[:len(r)-1]
	}
	return string(r)
}

func pad(s string, w int) string {
	if d := w - lipgloss.Width(s); d > 0 {
		return s + strings.Repeat(" ", d)
	}
	return s
}

func (m model) gateText(line string) string {
	var r map[string]string
	if json.Unmarshal([]byte(line), &r) != nil {
		return line
	}
	t := r["time"]
	if pt, err := time.Parse(time.RFC3339, t); err == nil {
		t = pt.Format("15:04:05")
	}
	d := r["decision"]
	ds := m.st.good
	if d == "deny" || d == "refused" {
		ds = m.st.bad
	}
	what := r["ref"]
	if r["path"] != "" {
		what = strings.TrimSpace(r["method"] + " " + r["path"])
	}
	s := t + " " + ds.Render(pad(d, 7)) + " " + what + "  " + m.st.faint.Render(r["reason"])
	if r["identity"] != "" {
		s += m.st.faint.Render(" id=" + r["identity"])
	}
	return s
}

// headerLines is the k9s-like top block: small logo left, then the info
// parts, then the key hints. Narrow windows drop the hints, then the logo,
// then the whole block.
func (m model) headerLines() []string {
	info := [][2]string{{"Context", m.hdr.context}, {"GitLab", m.hdr.gitlab}, {"Identity", m.hdr.identity}, {"Helper", m.hdr.helper}}
	var infoL []string
	infoW := 0
	for _, p := range info {
		l := m.st.title.Render(p[0]+":") + " " + p[1]
		infoL = append(infoL, l)
		infoW = max(infoW, lipgloss.Width(l))
	}
	logoL := []string{m.st.logo.Render(smallLogo[0]), m.st.logo.Render(smallLogo[1]) + " " + m.st.title.Render("Z3R0"), m.st.logo.Render(smallLogo[2])}
	logoW := 5 + 1 + 4 + 2
	var hints []string
	hintW := 0
	for _, bd := range m.keyMap().ShortHelp() {
		if !bd.Enabled() {
			continue
		}
		h := m.st.key.Render("<"+bd.Help().Key+">") + " " + m.st.faint.Render(bd.Help().Desc)
		hints = append(hints, h)
		hintW = max(hintW, lipgloss.Width(h))
	}
	hintCols := (len(hints) + len(info) - 1) / len(info)
	hintsW := hintCols * (hintW + 2)
	showLogo := logoW+infoW+1 <= m.w
	showHints := showLogo && logoW+infoW+2+hintsW <= m.w
	if infoW > m.w || m.h < 20 {
		return nil
	}
	out := make([]string, len(info))
	for i := range info {
		l := ""
		if showLogo {
			ll := ""
			if i < len(logoL) {
				ll = logoL[i]
			}
			l = pad(ll, logoW)
		}
		l += pad(infoL[i], infoW)
		if showHints {
			l += "  "
			for c := 0; c < hintCols; c++ {
				if j := c*len(info) + i; j < len(hints) {
					l += pad(hints[j], hintW+2)
				}
			}
		}
		out[i] = strings.TrimRight(l, " ")
	}
	return out
}

func (m model) box(title string, lines []string, w, h int) []string {
	in := w - 2
	t := clip(" "+title+" ", max(in-2, 0))
	fill := max(in-lipgloss.Width(t), 0)
	f := m.st.frame
	out := []string{f.Render("┌"+strings.Repeat("─", fill/2)) + m.st.title.Render(t) + f.Render(strings.Repeat("─", fill-fill/2)+"┐")}
	for i := 0; i < h-2; i++ {
		l := ""
		if i < len(lines) {
			l = lines[i]
		}
		out = append(out, f.Render("│")+pad(l, in)+f.Render("│"))
	}
	return append(out, f.Render("└"+strings.Repeat("─", in)+"┘"))
}

// bodyHeight is the number of lines inside the box for the current size.
func (m model) bodyHeight() int {
	return m.h - len(m.headerLines()) - 2 /* crumbs, hints */ - 2 /* box edges */
}

// layout sizes the viewports: the box inner width, minus the tab bar and
// the follow status line.
func (m model) layout() model {
	w, h := max(m.w-2, 1), max(m.bodyHeight()-2, 1)
	m.act = m.act.size(w, h)
	m.agent = m.agent.size(w, h)
	return m
}

func (m model) listBody(w int) []string {
	head := fmt.Sprintf(" %-12s %-8s %-9s %s", "NAME", "STATUS", "IDENTITY", "GITLAB")
	out := []string{m.st.faint.Render(clip(head, w))}
	for i, ws := range m.wss {
		id := "off"
		if ws.identity != "" {
			id = "on"
		}
		mark := " "
		if i == m.sel {
			mark = ">"
		}
		row := clip(fmt.Sprintf("%s%-12s %-8s %-9s %s", mark, ws.name, ws.status, id, ws.forgePath), w)
		if i == m.sel {
			row = m.st.sel.Render(pad(row, w))
		}
		out = append(out, row)
	}
	return out
}

func (m model) tabBar(w int) string {
	var parts []string
	for i, n := range tabNames {
		s := strconv.Itoa(i+1) + " " + n
		if i == m.tab {
			s = m.st.sel.Render("[" + s + "]")
		} else {
			s = " " + s + " "
		}
		parts = append(parts, s)
	}
	l := strings.Join(parts, "")
	if lipgloss.Width(l) > w { // short form
		l = ""
		for i := range tabNames {
			s := " " + strconv.Itoa(i+1) + " "
			if i == m.tab {
				s = m.st.sel.Render("[" + strconv.Itoa(i+1) + " " + tabNames[i] + "]")
			}
			l += s
		}
	}
	return l
}

func (m model) followLine(p pane, extra string) string {
	s := m.st.good.Render("following")
	if !p.follow {
		s = m.st.bad.Render("paused") + m.st.faint.Render(" (G to follow)")
	}
	return s + m.st.faint.Render(fmt.Sprintf(" %d lines", len(p.lines))+extra)
}

func (m model) detailBody(w, h int) []string {
	ws := m.current()
	out := []string{m.tabBar(w)}
	switch m.tab {
	case tabOverview:
		id := "off"
		if ws.identity != "" {
			id = ws.identity
		}
		for _, kv := range [][2]string{{"Name", ws.name}, {"Status", ws.status}, {"Identity", id}, {"GitLab", ws.forgePath}} {
			out = append(out, clip(" "+m.st.title.Render(kv[0]+":")+" "+kv[1], w))
		}
	case tabAccess:
		grant := ws.grant
		if grant == "" {
			grant = "none"
		}
		for _, kv := range [][2]string{{"Caps", strings.Join(ws.caps, ", ")}, {"Forge path", ws.forgePath}, {"Grant", grant}} {
			out = append(out, clip(" "+m.st.title.Render(kv[0]+":")+" "+kv[1], w))
		}
	case tabActivity:
		out = append(out, m.followLine(m.act, ""))
		out = append(out, strings.Split(m.act.vp.View(), "\n")...)
	case tabAgent:
		wrap := " nowrap"
		if m.agent.vp.SoftWrap {
			wrap = " wrap"
		}
		out = append(out, m.followLine(m.agent, wrap))
		out = append(out, strings.Split(m.agent.vp.View(), "\n")...)
	}
	for i := range out {
		if lipgloss.Width(out[i]) > w {
			out[i] = clip(out[i], w) // only plain lines get here
		}
	}
	if len(out) > h {
		out = out[:h]
	}
	return out
}

func (m model) confirmBody(w int) []string {
	c := m.confirm
	btn := func(s string, on bool) string {
		if on {
			return m.st.sel.Render("[" + s + "]")
		}
		return " " + s + " "
	}
	out := []string{
		clip(" Remove workspace "+c.name+"?", w),
		clip(" This deletes its sandbox and state.", w),
		"",
		clip(" Type the name to confirm:", w),
		" > " + clip(c.typed, w-4) + "█",
		"",
		" " + btn("Cancel", !c.onRemove) + "  " + btn("Remove", c.onRemove),
	}
	if c.note != "" {
		out = append(out, " "+m.st.bad.Render(clip(c.note, w-1)))
	}
	return out
}

func (m model) frame() string {
	if m.w == 0 {
		return ""
	}
	if m.w < 30 || m.h < 10 {
		return clip("zero: the window is too small", m.w)
	}
	hdr := m.headerLines()
	crumb := strings.Join(m.crumbs(), " > ")
	lines := append([]string(nil), hdr...)
	lines = append(lines, " "+m.st.title.Render(clip(crumb, m.w-1)))
	bh := m.bodyHeight()
	in := m.w - 2
	title := "workspaces(" + strconv.Itoa(len(m.wss)) + ")"
	var body []string
	switch {
	case m.help:
		hm := m.st.help()
		hm.SetWidth(in - 1)
		title = "help"
		var under help.KeyMap = m.lk
		if m.detail {
			under = m.keyMap()
		}
		for _, l := range strings.Split(hm.FullHelpView(under.FullHelp()), "\n") {
			body = append(body, " "+l)
		}
	case m.confirm != nil:
		title = "remove(" + m.confirm.name + ")"
		body = m.confirmBody(in)
	case m.detail:
		title = m.current().name
		body = m.detailBody(in, bh)
	default:
		body = m.listBody(in)
	}
	lines = append(lines, m.box(title, body, m.w, bh+2)...)
	hm := m.st.help()
	hm.SetWidth(m.w - 1)
	lines = append(lines, " "+hm.ShortHelpView(m.keyMap().ShortHelp()))
	return strings.Join(lines, "\n")
}

func (m model) View() tea.View {
	v := tea.NewView(m.frame())
	v.AltScreen = true
	v.WindowTitle = "zero"
	return v
}

// ---------------------------------------------------------------- follow

// follow sends every complete line appended to path. It survives the file
// not existing yet and truncation (size below the offset: start over).
// It stops and closes out when stop is closed.
func follow(path string, every time.Duration, out chan<- string, stop <-chan struct{}) {
	defer close(out)
	var off int64
	var part []byte
	for {
		if f, err := os.Open(path); err == nil {
			if fi, err := f.Stat(); err == nil {
				if fi.Size() < off {
					off, part = 0, nil
				}
				if fi.Size() > off {
					if _, err := f.Seek(off, io.SeekStart); err == nil {
						b, _ := io.ReadAll(io.LimitReader(f, fi.Size()-off))
						off += int64(len(b))
						part = append(part, b...)
					}
				}
			}
			_ = f.Close()
		}
		for {
			i := bytes.IndexByte(part, '\n')
			if i < 0 {
				break
			}
			l := string(part[:i])
			part = part[i+1:]
			if strings.TrimSpace(l) == "" {
				continue
			}
			select {
			case out <- l:
			case <-stop:
				return
			}
		}
		select {
		case <-stop:
			return
		case <-time.After(every):
		}
	}
}

// ---------------------------------------------------------------- runner

// runner owns the gate.log follower and the agent child. The model only
// asks for them through effects.
type runner struct {
	dir, child string
	mu         sync.Mutex
	stop       chan struct{}
	cmd        *exec.Cmd
	waited     chan struct{}
	done       chan struct{} // closed by Stop: the reader stops sending
}

func (r *runner) logf(format string, a ...any) {
	f, err := os.OpenFile(filepath.Join(r.dir, ".poc45.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err == nil {
		fmt.Fprintf(f, format+"\n", a...)
		_ = f.Close()
	}
}

func (r *runner) Tail(name string) <-chan string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stop == nil {
		r.stop = make(chan struct{})
	}
	ch := make(chan string, 64)
	go follow(filepath.Join(r.dir, name, "gate.log"), 100*time.Millisecond, ch, r.stop)
	return ch
}

func (r *runner) Agent(name string) <-chan string {
	r.mu.Lock()
	defer r.mu.Unlock()
	ch := make(chan string, 64)
	cmd := exec.Command("sh", r.child, name)
	cmd.Stdin = nil // /dev/null
	pr, pw, err := os.Pipe()
	if err != nil {
		close(ch)
		return ch
	}
	cmd.Stdout, cmd.Stderr = pw, pw
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		_ = pr.Close()
		_ = pw.Close()
		close(ch)
		return ch
	}
	_ = pw.Close()
	r.cmd, r.waited = cmd, make(chan struct{})
	r.logf("agent started pid %d", cmd.Process.Pid)
	waited, done := r.waited, make(chan struct{})
	r.done = done
	go func() {
		defer close(ch)
		sc := bufio.NewScanner(pr)
		for sc.Scan() {
			select {
			case ch <- sc.Text():
			case <-done:
				return
			}
		}
	}()
	go func() { _ = cmd.Wait(); _ = pr.Close(); close(waited) }()
	return ch
}

// Stop ends the follower and the child's process group: SIGTERM, then
// SIGKILL after 2 s.
func (r *runner) Stop(why string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stop != nil {
		close(r.stop)
		r.stop = nil
	}
	if r.cmd == nil {
		r.logf("stop (%s): no agent", why)
		return
	}
	close(r.done)
	pid := r.cmd.Process.Pid
	how := "SIGTERM"
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	select {
	case <-r.waited:
	case <-time.After(2 * time.Second):
		how = "SIGKILL"
		_ = syscall.Kill(-pid, syscall.SIGKILL)
		<-r.waited
	}
	r.logf("stop (%s): agent group %d ended by %s", why, pid, how)
	r.cmd = nil
}

func run(dir string) int {
	child := filepath.Join(dir, ".child.sh")
	if err := os.WriteFile(child, []byte(childScript), 0o700); err != nil {
		fmt.Fprintln(os.Stderr, "poc45:", err)
		return 1
	}
	r := &runner{dir: dir, child: child}
	_, color := os.LookupEnv("NO_COLOR")
	p := tea.NewProgram(newModel(loadState(dir), r, !color))
	res, err := p.Run()
	r.Stop("exit") // also when the program failed
	if err != nil {
		fmt.Fprintln(os.Stderr, "poc45:", err)
		return 1
	}
	if n := res.(model).removed; n != "" {
		fmt.Printf("would run: zero -c %s rm\n", n)
	}
	return 0
}

// ---------------------------------------------------------------- frames

func press(m model, keys ...string) model {
	for _, k := range keys {
		var msg tea.KeyPressMsg
		switch k {
		case "enter":
			msg = tea.KeyPressMsg{Code: tea.KeyEnter}
		case "esc":
			msg = tea.KeyPressMsg{Code: tea.KeyEscape}
		case "tab":
			msg = tea.KeyPressMsg{Code: tea.KeyTab}
		case "up":
			msg = tea.KeyPressMsg{Code: tea.KeyUp}
		case "left":
			msg = tea.KeyPressMsg{Code: tea.KeyLeft}
		case "right":
			msg = tea.KeyPressMsg{Code: tea.KeyRight}
		case "shift+tab":
			msg = tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
		case "backspace":
			msg = tea.KeyPressMsg{Code: tea.KeyBackspace}
		default:
			r := []rune(k)[0]
			msg = tea.KeyPressMsg{Code: r, Text: k}
		}
		nm, _ := m.Update(msg)
		m = nm.(model)
	}
	return m
}

// feed hands lines to the model as the follower would.
func feed(m model, gate bool, lines ...string) model {
	for _, l := range lines {
		var nm tea.Model
		if gate {
			nm, _ = m.Update(gateLine{m.gen, l, nil})
		} else {
			nm, _ = m.Update(agentLine{m.gen, l, nil})
		}
		m = nm.(model)
	}
	return m
}

func gateFile(dir, name string) []string {
	b, _ := os.ReadFile(filepath.Join(dir, name, "gate.log"))
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

func agentLines(n int) []string {
	out := []string{"agent developer: started",
		"agent developer: a long line that only fits when wrap is on: lorem ipsum dolor sit amet consectetur adipiscing elit sed do eiusmod tempor END-OF-LONG"}
	for i := 1; i <= n; i++ {
		out = append(out, "agent developer: step "+strconv.Itoa(i))
	}
	return out
}

// script builds the model for a canned frame.
func script(w, h int, name, dir string, color bool) (model, bool) {
	m := newModel(loadState(dir), noEffects{}, color)
	nm, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	m = nm.(model)
	for i, ws := range m.wss {
		if ws.name == "developer" {
			m.sel = i
		}
	}
	switch name {
	case "list":
	case "help-detail":
		m = press(m, "enter", "?")
	case "help":
		m = press(m, "?")
	case "overview":
		m = press(m, "enter")
	case "access":
		m = press(m, "enter", "4")
	case "activity":
		m = feed(press(m, "enter", "2"), true, gateFile(dir, "developer")...)
	case "activity-paused":
		m = feed(press(m, "enter", "2"), true, gateFile(dir, "developer")...)
		m = press(m, "k", "k")
		m = feed(m, true, gateRecord(time.Date(2026, 12, 1, 13, 0, 0, 0, time.UTC), "developer", "deny", "refs/heads/NEW", "while paused"))
	case "activity-back":
		m = feed(press(m, "enter", "2"), true, gateFile(dir, "developer")...)
		m = press(m, "k", "G")
	case "agent":
		m = feed(press(m, "enter", "3"), false, agentLines(30)...)
		m = press(m, "k", "k", "k", "k", "k", "k", "k", "k", "k", "k", "k", "k", "k", "k", "k", "k", "k", "k", "k", "k", "k", "k", "k", "k", "k", "k", "k", "k")
	case "agent-wrap":
		m = feed(press(m, "enter", "3"), false, agentLines(2)...)
		m = press(m, "w")
	case "tabs-next":
		m = press(m, "enter", "right", "tab")
	case "tabs-shift":
		m = press(m, "enter", "shift+tab", "shift+tab")
	case "agent-left":
		m = feed(press(m, "enter", "3"), false, agentLines(2)...)
		m = press(m, "left", "right")
	case "tabs-prev":
		m = press(m, "enter", "left")
	case "back":
		m = press(m, "enter", "2", "esc")
	case "confirm":
		m = press(m, "x")
	case "confirm-cancel":
		m = press(m, "x", "enter")
	case "confirm-wrong":
		m = press(m, "x", "tab", "d", "e", "v", "enter")
	case "confirm-typed":
		m = press(m, "x", "d", "e", "v", "e", "l", "o", "p", "e", "r", "tab", "enter")
	default:
		return m, false
	}
	return m, true
}

func frameMain(w, h int, name string) int {
	dir, err := os.MkdirTemp("", "poc45-frame-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "poc45:", err)
		return 1
	}
	defer os.RemoveAll(dir)
	if err := mkstate(dir); err != nil {
		fmt.Fprintln(os.Stderr, "poc45:", err)
		return 1
	}
	_, noColor := os.LookupEnv("NO_COLOR")
	m, ok := script(w, h, name, dir, !noColor)
	if !ok {
		fmt.Fprintln(os.Stderr, "poc45: unknown script:", name)
		return 1
	}
	fmt.Println(m.frame())
	if m.removed != "" {
		fmt.Printf("would run: zero -c %s rm\n", m.removed)
	}
	return 0
}

func main() {
	a := os.Args[1:]
	switch {
	case len(a) == 2 && a[0] == "mkstate":
		if err := mkstate(a[1]); err != nil {
			fmt.Fprintln(os.Stderr, "poc45:", err)
			os.Exit(1)
		}
		return
	case len(a) == 4 && a[0] == "frame":
		w, _ := strconv.Atoi(a[1])
		h, _ := strconv.Atoi(a[2])
		os.Exit(frameMain(w, h, a[3]))
	case len(a) == 2 && a[0] == "run":
		if !term.IsTerminal(os.Stdin.Fd()) || !term.IsTerminal(os.Stdout.Fd()) {
			fmt.Fprintln(os.Stderr, "poc45: no terminal")
			os.Exit(2)
		}
		os.Exit(run(a[1]))
	}
	fmt.Fprintln(os.Stderr, "usage: poc45 mkstate DIR | run DIR | frame W H SCRIPT")
	os.Exit(1)
}
