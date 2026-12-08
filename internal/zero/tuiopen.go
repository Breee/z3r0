package zero

import (
	tea "charm.land/bubbletea/v2"
)

// openView is the picker opened by o: the agent or the IDE for a workspace.
type openView struct {
	name string
	cur  int
}

// openChoices are the things o can open, in the order they are shown.
var openChoices = []struct{ action, label string }{
	{"opencode", "agent (opencode)"},
	{"vscode", "IDE (VS Code)"},
}

// openKey handles the picker: up and down choose, enter opens, esc cancels.
func (m home) openKey(k string) (tea.Model, tea.Cmd) {
	op := *m.op
	switch k {
	case "esc":
		m.mode, m.op = m.base(), nil
		return m, nil
	case "up", "k":
		op.cur = max(op.cur-1, 0)
		m.op = &op
		return m, nil
	case "down", "j":
		op.cur = min(op.cur+1, len(openChoices)-1)
		m.op = &op
		return m, nil
	case "enter":
		name, action := op.name, openChoices[op.cur].action
		m.mode, m.op = m.base(), nil
		c := m.rowNamed(name)
		if c == nil {
			return m, nil
		}
		if f := m.first(c, action); f != nil {
			m.mode, m.fr = homeFirst, f
			return m, nil
		}
		return m.open(name, action, nil)
	}
	return m, nil
}

// openLines draws the picker: the choices, the current one marked.
func (m home) openLines() []string {
	op := m.op
	out := []string{"", " What do you want to open in " + op.name + "?", ""}
	for i, c := range openChoices {
		mark := "  "
		l := c.label
		if i == op.cur {
			mark = "> "
			l = cSel.Render(l)
		}
		out = append(out, " "+mark+l)
	}
	return append(out, "", cFaint.Render(" ↑/↓ choose · enter open · esc back"))
}
