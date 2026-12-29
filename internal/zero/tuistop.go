package zero

import (
	tea "charm.land/bubbletea/v2"
)

// The stop asks first. "s" in the list or the detail view opens this screen;
// y runs the teardown (zero down) in the start view, where each step shows
// as it runs. Nothing is stopped until y.

// stopView is the question about one workspace.
type stopView struct {
	name string
	err  string
}

func (m home) openStop(name string) (tea.Model, tea.Cmd) {
	if b := m.busy[name]; b != "" {
		m.msg = name + ": wait, " + b
		return m, nil
	}
	for _, r := range m.rows {
		if r.Name == name && r.Status != "running" {
			m.msg = name + " is " + tuiStatus(r.Status) + ": nothing to stop"
			return m, nil
		}
	}
	m.mode, m.sv = homeStop, &stopView{name: name}
	return m, nil
}

func (m home) stopKey(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "y", "Y":
		name := m.sv.name
		m.mode, m.sv = homeStart, nil
		m.startFlag, m.startKind, m.startApprove = "", nil, false
		return m.beginPause(name)
	case "n", "N", "esc", "enter", "q":
		m.mode, m.sv = m.base(), nil
		m.msg = "stop cancelled"
	}
	return m, nil
}

// beginPause stops the sandbox through the API; the screen asked already.
func (m home) beginPause(name string) (tea.Model, tea.Cmd) {
	m.startFlag, m.startKind, m.startApprove = "", nil, false
	mm, c := m.bgAPI(name, "stopping "+name+" ...", "down "+name, "down", nil)
	return mm, c
}

func (m home) stopLines(w, h int) []string {
	v := m.sv
	tw := max(w-2, 10)
	var lines []string
	lines = append(lines, " "+cHead.Render("Stop "+v.name+"?"))
	lines = append(lines, "")
	for _, l := range wrap("The sandbox stops, its tool token and model key are revoked, and the forge is paused. Files stay; zero up starts it again.", tw) {
		lines = append(lines, " "+l)
	}
	if v.err != "" {
		lines = append(lines, "", " "+cBad.Render(v.err))
	}
	return fill(lines, h, footer(newStopKeys()), tw)
}
