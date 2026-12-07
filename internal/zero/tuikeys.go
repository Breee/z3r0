package zero

import (
	"strings"

	"charm.land/bubbles/v2/key"
)

// One key map per view: Update matches on these bindings, and the header
// hints and the ? help are drawn from the same values, so they cannot drift.

type keyName string

func (k keyName) String() string { return string(k) }

// is reports whether the pressed key k is one of b.
func is(k string, b ...key.Binding) bool { return key.Matches(keyName(k), b...) }

func bind(keys []string, hk, desc string) key.Binding {
	return key.NewBinding(key.WithKeys(keys...), key.WithHelp(hk, desc))
}

// The actions a workspace has, on the list and in its detail view.
type actionKeys struct{ Open, Code, Start, Stop, Pause, Remove key.Binding }

func newActionKeys() actionKeys {
	return actionKeys{
		Open:   bind([]string{"o"}, "o", "open agent"),
		Code:   bind([]string{"v"}, "v", "VS Code"),
		Start:  bind([]string{"u"}, "u", "start"),
		Stop:   bind([]string{"s"}, "s", "stop"),
		Pause:  bind([]string{"p"}, "p", "pause"),
		Remove: bind([]string{"r"}, "r", "remove"),
	}
}

func (a actionKeys) all() []key.Binding {
	return []key.Binding{a.Open, a.Code, a.Start, a.Stop, a.Pause, a.Remove}
}

type listKeys struct {
	actionKeys
	Up, Down, Top, Bottom, Detail, New, Switch, Doctor, Filter, Command, Help, Reload, Quit key.Binding
}

func newListKeys() listKeys {
	return listKeys{
		actionKeys: newActionKeys(),
		Up:         bind([]string{"up", "k"}, "↑/k", "up"),
		Down:       bind([]string{"down", "j"}, "↓/j", "down"),
		Top:        bind([]string{"g"}, "g", "first"),
		Bottom:     bind([]string{"G"}, "G", "last"),
		Detail:     bind([]string{"enter", "d"}, "enter", "details"),
		New:        bind([]string{"n"}, "n", "new"),
		Switch:     bind([]string{"w"}, "w", "switch to"),
		Doctor:     bind([]string{"c"}, "c", "doctor"),
		Filter:     bind([]string{"/"}, "/", "filter"),
		Command:    bind([]string{":"}, ":", "command"),
		Help:       bind([]string{"?"}, "?", "help"),
		Reload:     bind([]string{"ctrl+r"}, "ctrl+r", "reload now"),
		Quit:       bind([]string{"q"}, "q", "quit"),
	}
}

func (k listKeys) ShortHelp() []key.Binding {
	return append([]key.Binding{k.Detail}, append(k.all(), k.New, k.Switch, k.Doctor, k.Filter, k.Command, k.Help, k.Quit)...)
}

func (k listKeys) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.Up, k.Down, k.Top, k.Bottom, k.Detail},
		k.all(),
		{k.New, k.Switch, k.Doctor, k.Filter, k.Command, k.Reload, k.Help, k.Quit},
	}
}

type detailKeys struct {
	actionKeys
	Back, Prev, Next, Tab, Up, Down, Follow, Wrap, AddDir, RmDir, Help, Quit key.Binding
	// Tabs is the one hint for Prev, Next and Tab; its keys are theirs.
	Tabs key.Binding
}

// newDetailKeys enables the scroll keys on the followed tabs and wrap on the
// agent log only, so hints and help show what works on the open tab.
func newDetailKeys(tab int) detailKeys {
	k := detailKeys{
		actionKeys: newActionKeys(),
		Back:       bind([]string{"esc"}, "esc", "back"),
		Prev:       bind([]string{"left", "shift+tab"}, "←/shift+tab", "previous tab"),
		Next:       bind([]string{"right", "tab"}, "→/tab", "next tab"),
		Tab:        bind([]string{"1", "2", "3", "4"}, "1-4", "tab"),
		Up:         bind([]string{"up", "k", "pgup"}, "↑/k", "scroll up"),
		Down:       bind([]string{"down", "j", "pgdown"}, "↓/j", "scroll down"),
		Follow:     bind([]string{"G", "end"}, "G", "follow"),
		Wrap:       bind([]string{"w"}, "w", "wrap"),
		AddDir:     bind([]string{"a"}, "a", "add directories"),
		RmDir:      bind([]string{"x"}, "x", "remove directory"),
		Help:       bind([]string{"?"}, "?", "help"),
		Quit:       bind([]string{"q"}, "q", "quit"),
	}
	var all []string
	for _, x := range []key.Binding{k.Prev, k.Next, k.Tab} {
		all = append(all, x.Keys()...)
	}
	k.Tabs = bind(all, "←/→ 1-4", "tab")
	followed := tab == tabActivity || tab == tabAgent
	k.Up.SetEnabled(followed)
	k.Down.SetEnabled(followed)
	k.Follow.SetEnabled(followed)
	k.Wrap.SetEnabled(tab == tabAgent)
	k.AddDir.SetEnabled(tab == tabOverview)
	k.RmDir.SetEnabled(tab == tabOverview)
	return k
}

func (k detailKeys) ShortHelp() []key.Binding {
	return append([]key.Binding{k.Back, k.Tabs}, append(k.all(), k.AddDir, k.RmDir, k.Follow, k.Wrap, k.Help, k.Quit)...)
}

func (k detailKeys) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.Back, k.Prev, k.Next, k.Tab},
		k.all(),
		{k.AddDir, k.RmDir, k.Up, k.Down, k.Follow, k.Wrap, k.Help, k.Quit},
	}
}

// hintText is "<key> what" for the header; disabled bindings are skipped.
func hintTexts(bs []key.Binding) [][2]string {
	var out [][2]string
	for _, b := range bs {
		if b.Enabled() {
			out = append(out, [2]string{b.Help().Key, b.Help().Desc})
		}
	}
	return out
}

// helpRows lists every enabled binding of a full help, one per line.
func helpRows(groups [][]key.Binding) [][2]string {
	var out [][2]string
	for _, g := range groups {
		out = append(out, hintTexts(g)...)
	}
	return out
}

// keysOf is the hint key in the form the header shows it.
func keysOf(h [2]string) string { return "<" + h[0] + ">" }

// newKeys are the keys of the directory tree of a new workspace, or of the
// directories added to one; tree false is the name being typed.
type newKeys struct{ Up, Down, Open, Close, Tick, Search, Hidden, Create, Back key.Binding }

func newNewKeys(tree, add bool) newKeys {
	k := newKeys{
		Up:     bind([]string{"up", "k"}, "↑/k", "up"),
		Down:   bind([]string{"down", "j"}, "↓/j", "down"),
		Open:   bind([]string{"right", "l", "enter"}, "→/l", "open"),
		Close:  bind([]string{"left", "h"}, "←/h", "close"),
		Tick:   bind([]string{"space"}, "space", "tick"),
		Search: bind([]string{"/"}, "/", "search"),
		Hidden: bind([]string{"."}, ".", "hidden"),
		Create: bind([]string{"ctrl+s"}, "ctrl+s", "create"),
		Back:   bind([]string{"esc"}, "esc", "back"),
	}
	if add {
		k.Create.SetHelp("ctrl+s", "add")
	}
	for _, b := range []*key.Binding{&k.Up, &k.Down, &k.Open, &k.Close, &k.Tick, &k.Search, &k.Hidden, &k.Create} {
		b.SetEnabled(tree)
	}
	return k
}

func (k newKeys) ShortHelp() []key.Binding {
	return []key.Binding{k.Create, k.Tick, k.Open, k.Close, k.Search, k.Hidden, k.Back}
}

// removeKeys are the keys of the remove dialog: the workspace name is typed.
// stopKeys answer the stop question: y stops, n or esc cancels.
type stopKeys struct{ Yes, No key.Binding }

func newStopKeys() stopKeys {
	return stopKeys{
		Yes: bind([]string{"y"}, "y", "stop"),
		No:  bind([]string{"n", "esc"}, "n", "cancel"),
	}
}

func (k stopKeys) ShortHelp() []key.Binding { return []key.Binding{k.Yes, k.No} }

type removeKeys struct{ Confirm, Back key.Binding }

func newRemoveKeys() removeKeys {
	return removeKeys{
		Confirm: bind([]string{"enter"}, "enter", "remove"),
		Back:    bind([]string{"esc"}, "esc", "cancel"),
	}
}

func (k removeKeys) ShortHelp() []key.Binding { return []key.Binding{k.Confirm, k.Back} }

// dirKeys pick the directory to remove, then Cancel or Remove; Cancel first.
type dirKeys struct{ Up, Down, Choose, Switch, Back key.Binding }

func newDirKeys(picked bool) dirKeys {
	k := dirKeys{
		Up:     bind([]string{"up", "k"}, "↑/k", "up"),
		Down:   bind([]string{"down", "j"}, "↓/j", "down"),
		Choose: bind([]string{"enter"}, "enter", "choose"),
		Switch: bind([]string{"left", "right", "tab", "h", "l"}, "←/→", "cancel/remove"),
		Back:   bind([]string{"esc"}, "esc", "cancel"),
	}
	k.Up.SetEnabled(!picked)
	k.Down.SetEnabled(!picked)
	k.Switch.SetEnabled(picked)
	return k
}

func (k dirKeys) ShortHelp() []key.Binding {
	return []key.Binding{k.Up, k.Down, k.Switch, k.Choose, k.Back}
}

// doctorKeys scroll the doctor's lines and run it again.
type doctorKeys struct{ Up, Down, Again, Back key.Binding }

func newDoctorKeys() doctorKeys {
	return doctorKeys{
		Up:    bind([]string{"up", "k", "pgup"}, "↑/k", "up"),
		Down:  bind([]string{"down", "j", "pgdown"}, "↓/j", "down"),
		Again: bind([]string{"ctrl+r"}, "ctrl+r", "again"),
		Back:  bind([]string{"esc", "q"}, "esc", "back"),
	}
}

func (k doctorKeys) ShortHelp() []key.Binding { return []key.Binding{k.Up, k.Down, k.Again, k.Back} }

// footer is the key line of a dialog, from its key map.
func footer(km interface{ ShortHelp() []key.Binding }) string {
	var ps []string
	for _, h := range hintTexts(km.ShortHelp()) {
		ps = append(ps, h[0]+" "+h[1])
	}
	return strings.Join(ps, " · ")
}
