package zero

import (
	"path/filepath"
	"strings"

	"github.com/Breee/z3r0/internal/core"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// firstItem is one tick box of the first run: a package source or a permission.
type firstItem struct {
	host  bool
	key   string
	label string
	on    bool
}

// firstView is the first run of a workspace, asked inside the screen. The plan
// and the preview come from the API (ADR 0096): the screen only draws them and
// sends the choice back.
type firstView struct {
	name, action string
	items        []firstItem
	cur          int
	preview      bool
	top          int
	more         bool     // the preview has lines below the window
	shown        []string // the policy lines of the choice (the preview)
	chosenCaps   []string // the permissions ticked, sent with the start
	chosenAllow  []string // the package sources ticked, as the hosts they allow
	titles       FirstTitles
	hosts        map[string][]string // the hosts each package source allows
	err          string
}

// firstSandbox is enough of a sandbox to know the repositories and the state
// directory of a workspace.
func (m home) firstSandbox(name string) *Sandbox {
	sb := idOf(name)
	state := ""
	if sb != "" {
		state = filepath.Join(core.StateRoot(), sb)
	}
	w := m.ws[name]
	return &Sandbox{Name: sb, Workspace: name, Directories: w.Directories, State: state,
		Caps: w.Policy.Capabilities, Allow: w.Policy.Network.Allow}
}

// first opens the first run when the workspace has no sandbox yet and a
// directory without a policy; nil means: go on with the action. The plan is the
// server's (GET .../first-run); if it cannot be read, nothing is asked and the
// action goes on, as the server would for a workspace with a policy.
func (m home) first(r *wsRow, action string) *firstView {
	if r.Status != "none" || m.ws[r.Name] == nil {
		return nil
	}
	plan, err := firstRunRead(r.Name)
	if err != nil || !plan.Needed {
		return nil
	}
	f := &firstView{name: r.Name, action: action, titles: plan.Titles, hosts: map[string][]string{}}
	for _, p := range plan.Presets {
		f.items = append(f.items, firstItem{true, p.Name, p.Label, p.Default})
		f.hosts[p.Name] = p.Hosts
	}
	for _, c := range plan.Caps {
		f.items = append(f.items, firstItem{false, c.Key, c.Label, c.Default})
	}
	return f
}

// chosen is what is ticked: the package sources and the permissions, by name.
func (f *firstView) chosen() (presets, caps []string) {
	for _, it := range f.items {
		switch {
		case !it.on:
		case it.host:
			presets = append(presets, it.key)
		default:
			caps = append(caps, it.key)
		}
	}
	return presets, caps
}

func (m home) firstKey(k string) (tea.Model, tea.Cmd) {
	f := *m.fr
	m.fr = &f
	f.err = ""
	if f.preview {
		switch k {
		case "esc":
			m.fr.preview = false
		case "up", "k":
			m.fr.top = max(f.top-1, 0)
		case "down", "j":
			m.fr.top = f.top + 1
		case "enter":
			if f.more {
				m.fr.top = f.top + 5
				return m, nil
			}
			// the choice is sent with the start: the server writes exactly the
			// policy that was shown (firstRunAsk), the client writes nothing
			c, err := loadConfig()
			if err == nil {
				err = ensureID(c, f.name, false)
			}
			if err != nil {
				m.fr.err = err.Error()
				return m, nil
			}
			m.mode, m.fr = m.base(), nil
			(&m).selectName(f.name)
			// every first run starts the sandbox with the choice, whatever the action
			// was: the server writes exactly the policy shown, and nothing runs on
			// the workspace before that. The action itself is asked again once it is up.
			m.firstPolicy = &PolicyOf{Capabilities: f.chosenCaps, Allow: f.chosenAllow}
			return m, (&m).beginStart(f.name, nil)
		}
		return m, nil
	}
	switch k {
	case "esc":
		m.mode, m.fr = m.base(), nil
	case "up", "k":
		m.fr.cur = max(f.cur-1, 0)
	case "down", "j":
		m.fr.cur = min(f.cur+1, len(f.items)-1)
	case "space", " ", "x":
		items := append([]firstItem(nil), f.items...)
		items[f.cur].on = !items[f.cur].on
		m.fr.items = items
	case "enter":
		presets, caps := m.fr.chosen()
		if len(caps) == 0 {
			m.fr.err = "choose at least one permission"
			return m, nil
		}
		lines, err := firstPreviewRead(f.name, FirstChoice{Presets: presets, Capabilities: caps})
		if err != nil {
			m.fr.err = err.Error()
			return m, nil
		}
		m.fr.shown, m.fr.preview, m.fr.top, m.fr.more = lines, true, 0, false
		m.fr.chosenCaps = caps
		m.fr.chosenAllow = nil
		for _, name := range presets {
			m.fr.chosenAllow = append(m.fr.chosenAllow, f.hosts[name]...)
		}
	}
	return m, nil
}

// wrap breaks s into lines of at most w cells, at spaces.
func wrap(s string, w int) []string {
	var out []string
	l := ""
	for _, word := range strings.Fields(s) {
		if l != "" && lipgloss.Width(l+" "+word) > w {
			out = append(out, l)
			l = word
			continue
		}
		if l != "" {
			l += " "
		}
		l += word
	}
	return append(out, l)
}

// firstLines draws the first run into h lines of w cells: the line of the
// current tick box is always among them, the key line is always the last.
func (m home) firstLines(w, h int) []string {
	f := m.fr
	tw := max(w-2, 10)
	var lines []string
	at := 0
	text := func(s string) {
		for _, l := range wrap(s, tw) {
			lines = append(lines, " "+cFaint.Render(l))
		}
	}
	foot := "space toggle · enter next · esc back"
	code := func(s string) {
		for _, l := range strings.Split(strings.TrimRight(s, "\n"), "\n") {
			for lipgloss.Width(l) > tw-3 {
				r := []rune(l)
				n := len(r)
				for lipgloss.Width(string(r[:n])) > tw-3 {
					n--
				}
				lines = append(lines, "   "+string(r[:n]))
				l = "  " + string(r[n:])
			}
			lines = append(lines, "   "+l)
		}
	}
	if f.preview {
		foot = "enter write and start · esc back"
		lines = append(lines, " "+cTitle.Render("workspace "+f.name+", policy:"))
		code(strings.Join(f.shown, "\n"))
	} else {
		head := func(host bool) {
			if len(lines) > 0 {
				lines = append(lines, "")
			}
			if host {
				lines = append(lines, " "+cTitle.Render(f.titles.HostsTitle))
				text(f.titles.HostsText)
			} else {
				lines = append(lines, " "+cTitle.Render(f.titles.CapsTitle))
				text(f.titles.CapsText)
			}
		}
		for i, it := range f.items {
			if i == 0 || it.host != f.items[i-1].host {
				head(it.host)
			}
			box := "[ ] "
			if it.on {
				box = "[x] "
			}
			for j, l := range wrap(it.label, tw-5) {
				if j > 0 {
					box = "    "
				}
				l = " " + box + l
				if i == f.cur {
					if j == 0 {
						at = len(lines)
					}
					l = cSel.Render(pad(l, tw))
				}
				lines = append(lines, l)
			}
		}
	}
	body := max(h-1, 1)
	if f.err != "" {
		body = max(body-1, 1)
	}
	if len(lines) > body {
		top := min(max(at-body/2, 0), len(lines)-body)
		if f.preview {
			top = min(f.top, len(lines)-body)
			f.top = top
			if f.more = top+body < len(lines); f.more {
				foot = "enter more · esc back"
			}
		}
		lines = lines[top : top+body]
	}
	for len(lines) < body {
		lines = append(lines, "")
	}
	if f.err != "" {
		lines = append(lines, " "+cStatus["stopped"].Render(f.err))
	}
	return append(lines, " "+cFaint.Render(foot))
}
