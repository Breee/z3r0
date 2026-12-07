package zero

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/forge/gitlab"
	"github.com/Breee/z3r0/internal/workspace"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// The guided start remembers one answer per login, under zero's state root.
// A missing file means: not answered yet.
func tutorialAnswer(dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, "tutorial"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func rememberTutorial(dir, answer string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "tutorial"), []byte(answer+"\n"), 0o600)
}

// TutorialOfferable reports whether a bare `zero` should offer the guide.
func TutorialOfferable() bool { return tutorialAnswer(core.StateRoot()) == "" }

type tutorialChoice struct {
	name string // empty: the current directory, which `zero up` adopts
	note string
	dirs []string
}

// tutorialSources are the lookups of the guide. Tests replace them.
type tutorialSources struct {
	repo  func() (top, host string) // host: GitLab origin, empty when there is none
	list  func() []tutorialChoice
	parts partProbes
}

func defaultTutorialSources() tutorialSources {
	return tutorialSources{
		repo: func() (string, string) {
			top := gitTop()
			if top == "" {
				return "", ""
			}
			remote, err := core.Sh("git", "-C", top, "remote", "get-url", "origin")
			if err != nil {
				return top, ""
			}
			host, _, ok := gitlab.ParseRemote(remote)
			if !ok {
				return top, ""
			}
			return top, host
		},
		list: func() []tutorialChoice {
			c, err := loadConfig()
			if err != nil {
				return nil
			}
			names := make([]string, 0, len(c.Workspaces))
			for n := range c.Workspaces {
				names = append(names, n)
			}
			sort.Strings(names)
			var out []tutorialChoice
			for _, n := range names {
				w := c.Workspaces[n]
				if w == nil {
					continue
				}
				out = append(out, tutorialChoice{n, strings.Join(w.Directories, ", "), w.Directories})
			}
			return out
		},
		parts: defaultPartProbes(),
	}
}

var offerChoices = []string{"yes", "no (never ask again)", "not now"}

type tutorialPartsMsg struct{ parts []partState }

// tutorial is the offer and the six steps, as views in the workspace look.
type tutorial struct {
	w, h      int
	offer     bool // the offer is still shown
	wasOffer  bool // the guide was opened from an offer
	step      int  // 0..5, valid once the offer is gone
	choice    int  // offer choice, or the picked workspace
	top, host string
	choices   []tutorialChoice
	parts     []partState
	dir       string
	args      []string // hand-over to the normal flow
	err       string
	src       tutorialSources
}

func newTutorial(offer bool) tutorial { return newTutorialWith(defaultTutorialSources(), offer) }

func newTutorialWith(src tutorialSources, offer bool) tutorial {
	m := tutorial{offer: offer, wasOffer: offer, dir: core.StateRoot(), src: src}
	m.top, m.host = src.repo()
	for _, c := range src.list() {
		m.choices = append(m.choices, c)
	}
	if m.top != "" {
		known := false
		for _, c := range m.choices {
			for _, d := range c.dirs {
				if d == m.top {
					known = true
				}
			}
		}
		if !known {
			m.choices = append([]tutorialChoice{{note: m.top, dirs: []string{m.top}}}, m.choices...)
		}
	}
	return m
}

func (m tutorial) checkParts() tea.Cmd {
	p := m.src.parts
	return func() tea.Msg {
		var cfg *workspace.Config
		if p.config != nil {
			cfg = p.config()
		}
		return tutorialPartsMsg{append(cheapParts(nil, p), slowParts(cfg, p)...)}
	}
}

// tutorialOfferBlocked reports whether a remembered "no" suppresses the
// offer. "done" and a missing answer do not.
func tutorialOfferBlocked(dir string) bool { return tutorialAnswer(dir) == "no" }

// Tutorial runs the guide; offer shows the three answers first. A non-nil
// result is the normal zero command to run after the guide.
func Tutorial(offer bool) ([]string, error) {
	if !core.IsTerminal(os.Stdin) || !core.IsTerminal(os.Stdout) {
		return nil, errors.New("zero tutorial needs a terminal; without one: zero tutorial --plain")
	}
	if offer && tutorialOfferBlocked(core.StateRoot()) {
		return nil, nil
	}
	res, err := tea.NewProgram(newTutorial(offer)).Run()
	if err != nil {
		return nil, err
	}
	return res.(tutorial).args, nil
}

func (m tutorial) Init() tea.Cmd {
	if m.offer {
		return nil
	}
	return m.checkParts()
}

func (m tutorial) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case tutorialPartsMsg:
		m.parts = msg.parts
	case tea.KeyPressMsg:
		k := msg.String()
		switch {
		case k == "ctrl+c":
			return m, tea.Quit
		case m.offer:
			return m.offerKey(k)
		case k == "q":
			return m, tea.Quit
		case k == "r" && m.step == 1:
			return m, m.checkParts()
		case k == "esc":
			if m.step == 0 && m.wasOffer {
				m.offer = true
			} else {
				m.step = max(m.step-1, 0)
			}
		case k == "enter":
			switch {
			case m.step == 4 && len(m.choices) > 0:
				c := m.choices[m.choice]
				if c.name == "" {
					m.args = []string{"up"}
				} else {
					m.args = []string{"-c", c.name, "up"}
				}
				return m, tea.Quit
			case m.step == 5:
				m.remember("done")
				return m, tea.Quit
			default:
				m.step++
			}
		case (k == "down" || k == "j") && m.step == 2:
			m.choice = min(m.choice+1, len(m.choices)-1)
		case (k == "up" || k == "k") && m.step == 2:
			m.choice = max(m.choice-1, 0)
		}
	}
	return m, nil
}

func (m *tutorial) remember(answer string) {
	if err := rememberTutorial(m.dir, answer); err != nil {
		m.err = err.Error()
	}
}

func (m tutorial) offerKey(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "down", "j":
		m.choice = min(m.choice+1, len(offerChoices)-1)
	case "up", "k":
		m.choice = max(m.choice-1, 0)
	case "enter":
		switch m.choice {
		case 0: // yes: seen once is enough, zero tutorial runs it again
			m.remember("done")
			m.offer, m.step, m.choice = false, 0, 0
			return m, m.checkParts()
		case 1: // no, never ask again
			m.remember("no")
		}
		return m, tea.Quit
	case "esc":
		return m, tea.Quit // not now
	}
	return m, nil
}

// partFix is the command that repairs a red line. The note of a part already
// carries it where the check knows it; the rest have the plain command.
func partFix(p partState) string {
	if p.State != partBad {
		return ""
	}
	if _, fix, ok := strings.Cut(p.Note, "fix: "); ok && fix != "" {
		return fix
	}
	switch p.Name {
	case "GitLab":
		return "glab auth login --hostname HOST --use-keyring"
	case "Model sign-in":
		return "opencode auth login"
	case "Helper":
		return "zero up"
	default:
		return "sudo zero install"
	}
}

// The mark of zero, drawn in half blocks.
const logo = ` ▄█████▄
▄██   ██▀
██  ▄█▀██
██▄█▀  ██
▄█▀   ▄██
 ▀█████▀`

func tutorialHeader(w int) []string {
	logoLines := strings.Split(logo, "\n")
	out := make([]string, len(logoLines))
	for i, l := range logoLines {
		word := " "
		if i == 0 {
			word = " zero: guided start "
		}
		if i == 2 {
			word = cHead.Render("Z3R0")
		}
		gap := max(w-lipgloss.Width(word)-lipgloss.Width(l), 1)
		out[i] = word + strings.Repeat(" ", gap) + cLogo.Render(l)
	}
	return out
}

func (m tutorial) offerLines(w int) []string {
	tw := max(w-1, 1)
	lines := []string{""}
	for _, l := range wrapWords("Do you want a short guided start?", tw) {
		lines = append(lines, " "+l)
	}
	lines = append(lines, "")
	for i, c := range offerChoices {
		l := "   " + c
		if i == m.choice {
			l = cSel.Render(pad(" > "+c, tw))
		} else {
			l = pad(l, tw)
		}
		lines = append(lines, l)
	}
	return append(lines, "", "")
}

func (m tutorial) partLines(w int) []string {
	tw := max(w-1, 1)
	nameW := min(14, max(tw-16, 4))
	var lines []string
	if len(m.parts) == 0 {
		lines = append(lines, " "+cFaint.Render("checking..."))
	}
	for _, p := range m.parts {
		style := cFaint
		if p.State == partOK {
			style = cOK
		}
		if p.State == partBad {
			style = cBad
		}
		l := " " + pad(cLabel.Render(clipTo(p.Name+":", nameW)), nameW+1) + style.Render(clipTo(p.Value, max(tw-nameW-2, 3)))
		lines = append(lines, l)
		if fix := partFix(p); fix != "" {
			for _, wrapped := range wrapWords("fix: "+fix, max(tw-2, 4)) {
				lines = append(lines, "   "+wrapped)
			}
		}
	}
	return lines
}

func (m tutorial) stepLines(w int) []string {
	tw := max(w-1, 1)
	var lines []string
	text := func(s string) {
		for _, l := range wrapWords(s, tw) {
			lines = append(lines, " "+l)
		}
	}
	code := func(s string) {
		lines = append(lines, "   "+clipTo(s, max(tw-2, 4)))
	}
	blank := func() { lines = append(lines, "") }
	switch m.step {
	case 0:
		text("zero runs one coding agent per workspace inside a locked sandbox.")
		text("The agent can only reach what you allow and pushes only to its own branch zero/....")
	case 1:
		text("These parts tell you what works. Red does not stop you; it says what will not work.")
		blank()
		lines = append(lines, m.partLines(w)...)
		blank()
		text("Press r to check again.")
	case 2:
		if m.top == "" {
			text("No Git repository here. Go to a Git repository and run zero tutorial again, or press n in the workspace screen to add a directory.")
			break
		}
		text("This directory is a Git repository:")
		code(m.top)
		if m.host == "" {
			text("No GitLab origin: the agent can work here but cannot push.")
		} else {
			text("GitLab origin: " + m.host + ". The agent can push to its own branch.")
		}
		if len(m.choices) == 0 {
			blank()
			text("Press n in the workspace screen to add this directory as a workspace.")
			break
		}
		blank()
		text("Workspaces; j/k picks one, enter on the start step uses it:")
		for i, c := range m.choices {
			name := c.name
			if name == "" {
				name = "current directory (new workspace)"
			}
			l := "   " + name + "  " + clipTo(c.note, max(tw-lipgloss.Width(name)-5, 4))
			if i == m.choice {
				l = cSel.Render(pad(" > "+name+"  "+clipTo(c.note, max(tw-lipgloss.Width(name)-7, 4)), tw))
			}
			lines = append(lines, l)
		}
	case 3:
		text("The next start asks what the agent may do in this workspace.")
		text("It asks which package sites it may reach and which permissions it gets.")
		text("The first-run view asks this at the start of zero up; this guide does not ask it again.")
	case 4:
		text("Enter starts the workspace and hands over to the normal command.")
		if len(m.choices) == 0 {
			text("No workspace to start yet. Run zero up inside a Git repository, or press n in the workspace screen to add a directory.")
			break
		}
		c := m.choices[m.choice]
		if c.name == "" {
			code("zero up")
			text("This creates a workspace for the current directory and asks the first-run questions there.")
		} else {
			code("zero -c " + c.name + " up")
			text("The first-run questions are asked there, before the sandbox starts. This guide changes nothing else.")
		}
	case 5:
		text("Type this afterwards:")
		code("zero           the workspace screen")
		code("zero opencode  open the agent")
		blank()
		text("The agent's work lands on branch zero/...; you review and merge it.")
		blank()
		code("zero stop      end the port forward")
		code("zero rm        delete the sandbox")
		code("zero tutorial  this guide again")
	}
	return lines
}

func (m tutorial) tutorialLines(w, h int) []string {
	foot := " enter next · esc back · q leave"
	var lines []string
	if m.offer {
		lines = m.offerLines(w)
		foot = " j/k or arrows · enter · esc not now"
	} else {
		lines = m.stepLines(w)
	}
	body := max(h-1, 1)
	if len(lines) > body {
		lines = lines[:body]
	}
	for len(lines) < body {
		lines = append(lines, "")
	}
	if m.err != "" {
		lines[body-1] = " " + cStatus["stopped"].Render(clipTo(m.err, max(w-1, 1)))
	}
	return append(lines, " "+cFaint.Render(foot))
}

func (m tutorial) frame() string {
	if m.w == 0 {
		return ""
	}
	if m.w < 20 || m.h < 8 {
		return "zero: the window is too small"
	}
	var out []string
	headH := 0
	if m.w >= 40 && m.h >= 20 {
		out = append(out, tutorialHeader(m.w)...)
		headH = len(out)
	}
	bh := m.h - headH - 1
	title := "guided start"
	if !m.offer {
		title = fmt.Sprintf("guided start (%d of 6)", m.step+1)
	}
	out = append(out, box(title, m.tutorialLines(m.w-2, bh-2), m.w, bh))
	out = append(out, cFaint.Render(lipgloss.NewStyle().MaxWidth(m.w).Render(" ")))
	return strings.Join(out, "\n")
}

func (m tutorial) View() tea.View {
	v := tea.NewView(m.frame())
	v.AltScreen = true
	v.WindowTitle = "zero guided start"
	return v
}

// tutorialPlainText is the whole guide as plain lines, without a screen.
const tutorialPlainText = `zero: guided start (six steps)

1. What zero is
   zero runs one coding agent per workspace inside a locked sandbox. The agent
   can only reach what you allow and pushes only to its own branch zero/....
2. Checks
   zero doctor checks the sandbox service per container tool, zero's helper,
   the AI model service, GitLab sign-in and model sign-in.
   Fixes: sudo zero install; zero up; glab auth login --hostname HOST --use-keyring;
   opencode auth login. A red line does not stop you; it says what will not work.
3. First workspace
   Run zero up in a Git repository. Without a GitLab origin the agent can work
   but cannot push. The workspace screen's n adds a directory.
4. What the agent may do
   The first start asks which package sites and permissions the agent gets.
5. Start
   zero -c NAME up (or zero up here) hands over to the normal command, which
   asks the first-run questions before the sandbox starts.
6. Next
   zero (workspace screen), zero opencode (open the agent), zero stop,
   zero rm, zero tutorial (this guide again). The agent's branch is zero/...;
   you review and merge it.
`

// TutorialPlain prints the guide without asking anything.
func TutorialPlain(out io.Writer) { fmt.Fprint(out, tutorialPlainText) }
