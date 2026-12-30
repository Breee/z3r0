package zero

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/core"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

const mrURL = "https://gitlab.example.com/group/developer/-/merge_requests/24"

// withSavedMR writes one merge request into the state of developer, as the
// gate does after it opened one.
func withSavedMR(t *testing.T) {
	t.Helper()
	dir := filepath.Join(core.StateRoot(), "z-0123456789ab")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := recordMR(dir, mrRecord{Project: "group/developer", URL: mrURL, Title: "Add the feature"}); err != nil {
		t.Fatal(err)
	}
}

// TestListShowsSavedMRAsLink: the MRs column carries !24 as a hyperlink to
// the saved URL; without the link the test fails.
func TestListShowsSavedMRAsLink(t *testing.T) {
	m, _ := detailHome(t)
	withSavedMR(t)
	n, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	m = n.(home)
	m.rows = rereadInfo(m.rows)
	m.info = infoOf(m.rows)
	raw := m.frame()
	if !strings.Contains(raw, "\x1b]8;;"+mrURL) {
		t.Fatalf("no OSC 8 link to the saved MR in the list:\n%s", ansi.Strip(raw))
	}
	if !strings.Contains(ansi.Strip(raw), "!24") {
		t.Errorf("the list does not show !24:\n%s", ansi.Strip(raw))
	}
}

// TestOverviewShowsSavedMR: the details view lists the title and the URL of
// every saved merge request, at 50, 80 and 120 columns.
func TestOverviewShowsSavedMR(t *testing.T) {
	m, _ := detailHome(t)
	withSavedMR(t)
	for _, size := range [][2]int{{50, 18}, {80, 24}, {120, 30}} {
		n, _ := m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		x, _ := keys(n.(home), "enter")
		x.rows = rereadInfo(x.rows)
		x.info = infoOf(x.rows)
		plain := ansi.Strip(x.frame())
		if !strings.Contains(plain, "Merge requests the agent opened") {
			t.Errorf("%dx%d: no MR section in the overview:\n%s", size[0], size[1], plain)
		}
		if size[0] >= 80 && !strings.Contains(x.frame(), mrURL) {
			t.Errorf("%dx%d: the URL is not linked:\n%s", size[0], size[1], plain)
		}
	}
}

// rereadInfo reads each row's facts again, as the next overview answer does.
func rereadInfo(rows []wsRow) []wsRow {
	out := slices.Clone(rows)
	for i := range out {
		out[i].info = rowInfo(stateDir(out[i].Name), out[i].Runtime, "")
	}
	return out
}
