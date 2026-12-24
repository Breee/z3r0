package zero

import (
	tea "charm.land/bubbletea/v2"

	"github.com/Breee/z3r0/internal/workspace"
)

// renamedQuestion asks before a start whether name is an old workspace
// renamed by hand in the config (ADR 0077 rule 6, #238); nil when not.
func (m home) renamedQuestion(name string) *home {
	names := make([]string, 0, len(m.ws))
	for n := range m.ws {
		names = append(names, n)
	}
	gone := workspace.RenamedFrom(name, names)
	switch {
	case len(gone) == 0:
		return nil
	case len(gone) > 1:
		m.msg = name + " is new; renamed? zero workspace rename OLD " + name
		return &m
	}
	m.mode, m.renameFrom, m.renameTo = homeRenamed, gone[0], name
	return &m
}

func (m home) renamedKey(k string) (home, tea.Cmd) {
	switch k {
	case "y", "Y":
		m.mode, m.pick = m.base(), m.renameTo
		return m.bg(m.renameTo, "renaming "+m.renameFrom+" ...", "rename "+m.renameFrom, nil, "workspace", "rename", m.renameFrom, m.renameTo)
	case "n", "N", "esc", "enter", "q":
		m.mode = m.base()
		m.msg = "nothing changed; remove the old one: zero workspace rm " + m.renameFrom
	}
	return m, nil
}

func (m home) renamedLines(w, h int) []string {
	tw := max(w-2, 10)
	lines := []string{" " + cHead.Render("Was "+m.renameFrom+" renamed to "+m.renameTo+"?"), ""}
	for _, l := range wrap(m.renameTo+" is new in the config and "+m.renameFrom+" left it with its sandbox. Yes: "+m.renameTo+" keeps that sandbox and its access. No: nothing changes.", tw) {
		lines = append(lines, " "+l)
	}
	return fill(lines, h, footer(newStopKeys()), tw)
}
