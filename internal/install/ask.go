package install

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// The mark of zero, drawn in half blocks.
const askLogo = ` ▄█████▄
▄██   ██▀
██  ▄█▀██
██▄█▀  ██
▄█▀   ▄██
 ▀█████▀`

var (
	askTitle     = lipgloss.NewStyle().Foreground(lipgloss.Color("14")).Bold(true)
	askKey       = lipgloss.NewStyle().Foreground(lipgloss.Color("12")).Bold(true)
	askLabel     = lipgloss.NewStyle().Foreground(lipgloss.Color("11"))
	askFrame     = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))
	askFaint     = lipgloss.NewStyle().Faint(true)
	askHead      = lipgloss.NewStyle().Bold(true)
	askSel       = lipgloss.NewStyle().Reverse(true)
	askLogoStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("14"))
	askDanger    = lipgloss.NewStyle().Foreground(lipgloss.Color("9"))
	askGood      = lipgloss.NewStyle().Foreground(lipgloss.Color("10"))
)

var askExplain = map[string]string{
	"podman":          "Recommended: Podman runs under a service user, without administrator rights. Not sure? Keep this one.",
	"docker-rootless": "Docker without administrator rights, for people who prefer Docker.",
	"docker":          "DANGER: the normal system Docker. Whoever controls it controls this whole computer. Tick it only if you need it; esc cancels and changes nothing.",
	"vm":              "MicroVMs with their own Linux kernel. Needs KVM. Opt-in; use a MicroVM with: zero up --sandbox-backend vm",
}

// Candidate is one sandbox service zero offers, and why this host cannot run it.
type Candidate struct {
	Name    string
	Found   bool
	Missing string
}

// askModel is the sandbox-service question, drawn like the workspace screen.
type askModel struct {
	list      []Candidate
	on        []bool
	cur, w, h int
	version   string
	msg       string
	canceled  bool
}

// newAsk makes the screen from the sandbox drivers found. An explicit selection
// comes from flags or the recorded setup. On a first install only safe container
// runtimes are ticked; rootful Docker and MicroVM are always opt-in.
func newAsk(list []Candidate, w, h int, selected []string) askModel {
	m := askModel{list: list, w: w, h: h, on: make([]bool, len(list))}
	for i, c := range list {
		m.on[i] = c.Found && (slices.Contains(selected, c.Name) || len(selected) == 0 && c.Name != "docker" && c.Name != "vm")
	}
	return m
}

func (m askModel) Init() tea.Cmd { return nil }

func (m askModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case tea.KeyPressMsg:
		switch k := msg.String(); k {
		case "ctrl+c", "\x03", "esc", "q":
			m.canceled = true
			return m, tea.Quit
		case "up", "k":
			m.cur = max(m.cur-1, 0)
		case "down", "j":
			m.cur = min(m.cur+1, len(m.list)-1)
		case "space", " ", "x":
			if m.cur >= 0 && m.cur < len(m.list) && m.list[m.cur].Found {
				on := append([]bool(nil), m.on...)
				on[m.cur] = !on[m.cur]
				m.on = on
				m.msg = ""
			}
		case "enter":
			if m.Selected() == nil {
				m.msg = "tick at least one"
				return m, nil
			}
			return m, tea.Quit
		}
	}
	return m, nil
}

// Selected lists the ticked sandbox services in install order.
func (m askModel) Selected() []string {
	var out []string
	for i, c := range m.list {
		if c.Found && m.on[i] {
			out = append(out, c.Name)
		}
	}
	return out
}

// Canceled reports whether the question was left without setting up.
func (m askModel) Canceled() bool { return m.canceled }

func askPad(s string, w int) string {
	if n := w - lipgloss.Width(s); n > 0 {
		return s + strings.Repeat(" ", n)
	}
	return s
}

func askClip(s string, w int) string {
	r := []rune(s)
	for len(r) > 0 && lipgloss.Width(string(r)) > w {
		r = r[:len(r)-1]
	}
	return string(r)
}

func askWrap(s string, w int) []string {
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
	out = append(out, l)
	// A word wider than w is broken, so no line is wider than the frame.
	var lines []string
	for _, l := range out {
		r := []rune(l)
		for w > 0 && lipgloss.Width(string(r)) > w {
			n := len([]rune(askClip(string(r), w)))
			if n == 0 {
				n = 1 // one wide character is wider than w on its own
			}
			lines = append(lines, string(r[:n]))
			r = r[n:]
		}
		lines = append(lines, string(r))
	}
	return lines
}

// askHeader draws the info block and the logo in six lines of w cells.
func askHeader(info [][2]string, w int) []string {
	lines := make([]string, 6)
	for i := range lines {
		if i < len(info) {
			lines[i] = askLabel.Render(info[i][0]+":") + " " + askClip(info[i][1], 16)
		}
		lines[i] = askPad(lines[i], 28)
	}
	if w >= 48 {
		gap := strings.Repeat(" ", max(w-28-14, 0))
		for i, l := range strings.Split(askLogo, "\n") {
			word := "    "
			if i == 2 {
				word = askHead.Render("Z3R0")
			}
			lines[i] += gap + word + " " + askLogoStyle.Render(l)
		}
	}
	return lines
}

func (m askModel) header() []string {
	info := [][2]string{{"zero", "setup"}, {"Stage", "choose tools"}}
	if m.version != "" {
		info = append(info, [2]string{"OpenShell", m.version})
	}
	return askHeader(info, m.w)
}

// askFrameBox frames the lines, with the title in the top edge, to w by h cells.
func askFrameBox(title string, lines []string, w, h int) string {
	in := w - 2
	t := lipgloss.NewStyle().MaxWidth(max(in-2, 0)).Render(" " + title + " ")
	fill := max(in-lipgloss.Width(t), 0)
	out := []string{askFrame.Render("┌"+strings.Repeat("─", fill/2)) + askTitle.Render(t) + askFrame.Render(strings.Repeat("─", fill-fill/2)+"┐")}
	for i := 0; i < h-2; i++ {
		l := ""
		if i < len(lines) {
			l = lines[i]
		}
		l = lipgloss.NewStyle().MaxWidth(in).Render(l)
		out = append(out, askFrame.Render("│")+askPad(l, in)+askFrame.Render("│"))
	}
	out = append(out, askFrame.Render("└"+strings.Repeat("─", in)+"┘"))
	return strings.Join(out, "\n")
}

// askLines draws the question into h lines of w cells: the current tick box
// is always among them, the key line is always the last.
func (m askModel) askLines(w, h int) []string {
	tw := max(w-1, 10)
	var lines []string
	at := 0
	lines = append(lines, " "+askTitle.Render("Where may zero run its sandboxes?"))
	for _, l := range askWrap("zero runs each agent in a sandbox: a locked box it cannot leave. Tick the sandbox services zero may use. Enter sets them up (about a minute). This question appears on every interactive install; the current selection is ticked.", tw-1) {
		lines = append(lines, " "+askFaint.Render(l))
	}
	lines = append(lines, "")
	nameW := 0
	for _, c := range m.list {
		nameW = max(nameW, len(c.Name))
	}
	nameW = min(nameW+3, max(tw-8, 4))
	for i, c := range m.list {
		box := "[ ] "
		if !c.Found {
			box = "[-] "
		} else if m.on[i] {
			box = "[x] "
		}
		body := askExplain[c.Name]
		if !c.Found {
			body = "not found: " + c.Missing
		}
		pre := box + askPad(c.Name, nameW)
		if !c.Found {
			pre = box + c.Name + "   "
		}
		wPre := lipgloss.Width(pre)
		for j, l := range askWrap(body, max(tw-1-wPre, 4)) {
			part := l
			if c.Name == "docker" && c.Found {
				part = askDanger.Render(l)
			}
			plain := " " + strings.Repeat(" ", wPre) + l
			styled := " " + strings.Repeat(" ", wPre) + part
			if j == 0 {
				plain = " " + pre + l
				name := askPad(c.Name, nameW)
				if c.Found {
					name = askTitle.Render(name)
				}
				styled = " " + box + name + part
			}
			if !c.Found {
				styled = askFaint.Render(plain)
			}
			if i == m.cur {
				if j == 0 {
					at = len(lines)
				}
				lines = append(lines, askSel.Render(askPad(plain, tw)))
				continue
			}
			lines = append(lines, styled)
		}
	}
	bodyH := max(h-1, 1)
	if m.msg != "" {
		bodyH = max(bodyH-1, 1)
	}
	if len(lines) > bodyH {
		top := min(max(at-bodyH/2, 0), len(lines)-bodyH)
		lines = lines[top : top+bodyH]
	}
	for len(lines) < bodyH {
		lines = append(lines, "")
	}
	if m.msg != "" {
		lines = append(lines, " "+askDanger.Render(m.msg))
	}
	foot := askKey.Render("space") + askFaint.Render(" toggle · ") + askKey.Render("enter") +
		askFaint.Render(" set up · ") + askKey.Render("esc") + askFaint.Render(" cancel")
	return append(lines, " "+foot)
}

func (m askModel) frame() string {
	if m.w == 0 {
		return ""
	}
	if m.w < 20 || m.h < 8 {
		return "zero: the window is too small"
	}
	var out []string
	headH := 0
	if m.h >= 16 {
		out = append(out, m.header()...)
		headH = 6
	}
	bh := m.h - headH - 1
	out = append(out, askFrameBox("install", m.askLines(m.w-2, bh-2), m.w, bh))
	out = append(out, askFaint.Render(lipgloss.NewStyle().MaxWidth(m.w).Render(" ")))
	return strings.Join(out, "\n")
}

func (m askModel) View() tea.View {
	v := tea.NewView(m.frame())
	v.AltScreen = true
	v.WindowTitle = "zero install"
	return v
}
