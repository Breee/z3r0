package zero

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/workspace"
)

// The read side of the client (ADR 0096): the CLI's ls, status and logs and
// the screen's list, details and tails are answers of zero-cp. These functions
// call the API and turn its answers into the values the screens show.

// overviewRead asks the overview and turns it into the screen's model: the
// rows, the warnings and the leftovers. Nothing is read from state here.
func overviewRead() (*overview, []string, []Part, error) {
	var ov Overview
	if _, err := apiDo("GET", "/v1/overview", nil, &ov); err != nil {
		return nil, nil, nil, err
	}
	o := &overview{c: &workspace.Config{Workspaces: map[string]*workspace.Workspace{}}, warn: ov.Warnings}
	for _, r := range ov.Workspaces {
		o.rows = append(o.rows, wsRow{ID: r.ID, Name: r.Name, Status: r.Status, Runtime: r.Tool, Token: r.Access,
			Policy: r.Rules, Directories: r.Directories,
			info: wsInfo{kind: r.Tool, mrs: mrsFrom(r.MRs)}})
		w := &workspace.Workspace{Directories: r.Dirs, Policy: workspace.Policy{Capabilities: r.Policy.Capabilities}}
		w.Policy.Network.Allow = r.Policy.Allow
		o.c.Workspaces[r.Name] = w
		o.c.IDs = mergeID(o.c.IDs, r.Name, r.ID)
	}
	return o, ov.Leftovers, ov.Parts, nil
}

func mergeID(ids map[string]string, name, id string) map[string]string {
	if ids == nil {
		ids = map[string]string{}
	}
	ids[name] = id
	return ids
}

// mrsFrom turns the saved merge requests of the API into the screen's records.
func mrsFrom(in []MR) []mrRecord {
	var out []mrRecord
	for _, m := range in {
		t, _ := time.Parse(time.RFC3339, m.Time)
		out = append(out, mrRecord{Time: t, Project: m.Project, URL: m.URL, Title: m.Title})
	}
	return out
}

// statusRead is zero status of one workspace, from the API.
func statusRead(name string) ([]string, error) {
	id, err := workspaceID(name)
	if err != nil {
		return nil, err
	}
	var st Status
	if _, err := apiDo("GET", "/v1/workspaces/"+id+"/status", nil, &st); err != nil {
		return nil, err
	}
	return st.Lines, nil
}

// detailsRead is the Overview and Access tabs of one workspace, from the API.
func detailsRead(name string) (Details, error) {
	id, err := workspaceID(name)
	if err != nil {
		return Details{}, err
	}
	var d Details
	_, err = apiDo("GET", "/v1/workspaces/"+id+"/details", nil, &d)
	return d, err
}

// logPageRead reads one page of a log after the cursor: the agent's web
// service log (activity false) or the gate's records (activity true).
func logPageRead(name string, activity bool, after string) (LogPage, error) {
	id, err := workspaceID(name)
	if err != nil {
		return LogPage{}, err
	}
	what := "logs"
	if activity {
		what = "activity"
	}
	path := "/v1/workspaces/" + id + "/" + what
	if after != "" {
		path += "?after=" + after
	}
	var p LogPage
	_, err = apiDo("GET", path, nil, &p)
	return p, err
}

// pageSecs is how often a follow asks the API for new lines.
var pageSecs = 1 * time.Second

// followLog streams the lines of a log to the channel until stop closes: the
// first page is the last lines, then each new line the cursor brings. It is
// the client side of `zero logs -f` (ADR 0096: no child process).
func followLog(name string, activity bool, out chan<- string, stop <-chan struct{}) {
	defer close(out)
	cursor := ""
	for {
		p, err := logPageRead(name, activity, cursor)
		if err != nil {
			select {
			case out <- core.Clean(err.Error()):
			case <-stop:
			}
			return
		}
		cursor = p.Next
		for _, l := range p.Items {
			select {
			case out <- core.Clean(l):
			case <-stop:
				return
			}
		}
		select {
		case <-stop:
			return
		case <-time.After(pageSecs):
		}
	}
}

// Ls prints every workspace with its live state, and what is left over
// without a workspace: the table of zero ls (ADR 0096: the answer of zero-cp).
func Ls(out io.Writer) error {
	o, leftovers, _, err := overviewRead()
	if err != nil {
		return err
	}
	var table bytes.Buffer
	if err := writeRows(&table, o.rows); err != nil {
		return err
	}
	t := table.String()
	if Fancy(out) {
		t = styleRows(t, o.rows)
	}
	if _, err := io.WriteString(out, t); err != nil {
		return err
	}
	for _, l := range leftovers {
		fmt.Fprintln(out, l)
	}
	for _, w := range o.warn {
		fmt.Fprintf(out, "warning: %s\n", w)
	}
	fmt.Fprintln(os.Stderr, lsLegend)
	return nil
}

// Status prints zero status of a workspace: the lines zero-cp answers.
func StatusCmd(out io.Writer, name string) error {
	lines, err := statusRead(name)
	if err != nil {
		return err
	}
	for _, l := range lines {
		if u, ok := strings.CutPrefix(l, "forward: http"); ok {
			l = "forward: " + link(out, "http"+u)
		}
		fmt.Fprintln(out, l)
	}
	return nil
}

// Logs prints the last page of the agent's web service log; with follow it
// keeps printing the new lines (the cursor of the API, no child process).
func Logs(out io.Writer, name string, follow bool) error {
	p, err := logPageRead(name, false, "")
	if err != nil {
		return err
	}
	for _, l := range p.Items {
		fmt.Fprintln(out, l)
	}
	if !follow {
		return nil
	}
	stop := make(chan struct{})
	defer close(stop)
	ch := make(chan string)
	go followLog(name, false, ch, stop)
	for l := range ch {
		fmt.Fprintln(out, l)
	}
	return nil
}
