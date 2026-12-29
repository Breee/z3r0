package zero

import (
	"charm.land/bubbles/v2/table"
	"charm.land/lipgloss/v2"
)

// Every colour and text style of the screen is defined here, once. Colours
// are ANSI names, so a terminal with a palette shows its own; lipgloss drops
// them where the terminal has none (#392).
var (
	cTitle  = lipgloss.NewStyle().Foreground(lipgloss.Color("14")).Bold(true)
	cKey    = lipgloss.NewStyle().Foreground(lipgloss.Color("12")).Bold(true)
	cLabel  = lipgloss.NewStyle().Foreground(lipgloss.Color("11"))
	cFrame  = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))
	cFaint  = lipgloss.NewStyle().Faint(true)
	cHead   = lipgloss.NewStyle().Bold(true)
	cSel    = lipgloss.NewStyle().Reverse(true)
	cLogo   = lipgloss.NewStyle().Foreground(lipgloss.Color("14"))
	cOK     = lipgloss.NewStyle().Foreground(lipgloss.Color("10"))
	cBad    = lipgloss.NewStyle().Foreground(lipgloss.Color("9"))
	cStatus = map[string]lipgloss.Style{
		"off":     cFaint,
		"running": lipgloss.NewStyle().Foreground(lipgloss.Color("10")),
		"paused":  lipgloss.NewStyle().Foreground(lipgloss.Color("11")),
		"stopped": lipgloss.NewStyle().Foreground(lipgloss.Color("11")),
		"none":    cFaint,
	}
)

// tableStyles are the list's: a bold header, the selected row reversed.
func tableStyles() table.Styles {
	s := table.DefaultStyles()
	s.Header = cHead.Padding(0, 1)
	s.Cell = lipgloss.NewStyle().Padding(0, 1)
	s.Selected = cSel
	return s
}

// newWorkspaceTable is the list: columns share the width w; the rows are the
// workspaces, h lines high.
func newWorkspaceTable(head []string, rows []table.Row, w, h int) table.Model {
	cols := make([]table.Column, len(head))
	per := w / len(head)
	for i, t := range head {
		width := per
		if i == len(head)-1 {
			width = w - per*(len(head)-1)
		}
		cols[i] = table.Column{Title: t, Width: width}
	}
	t := table.New(table.WithColumns(cols), table.WithRows(rows), table.WithWidth(w), table.WithHeight(h),
		table.WithStyles(tableStyles()), table.WithFocused(true))
	return t
}
