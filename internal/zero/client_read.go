package zero

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"sort"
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
	o, leftovers, parts, err := overviewFrom(&ov)
	if o != nil {
		o.vmAvailable = ov.VMAvailable
	}
	return o, leftovers, parts, err
}

// overviewFrom turns an overview answer into the screen's model.
func overviewFrom(ov *Overview) (*overview, []string, []Part, error) {
	o := &overview{c: &workspace.Config{Workspaces: map[string]*workspace.Workspace{}}, warn: ov.Warnings, views: viewsOf(ov.Workspaces)}
	for _, r := range ov.Workspaces {
		o.rows = append(o.rows, wsRow{ID: r.ID, Name: r.Name, Status: r.Status, Runtime: r.Tool, Token: r.Access,
			Policy: r.Rules, Directories: r.Directories,
			usage: Usage{Agent: r.Agent, CPU: r.CPU, Mem: r.Mem, Note: r.Usage},
			info: wsInfo{kind: r.Tool, mrs: mrsFrom(r.MRs), host: r.GitLabHost, paths: r.Projects,
				caps: r.Permissions, identity: r.Identity, grant: r.Grant, renamedFrom: r.RenamedFrom}})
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
		out = append(out, mrRecord{Time: t, Project: m.Project, URL: m.URL, Title: m.Title, Need: m.Need})
	}
	return out
}

// statusRead is zero workspace inspect of one workspace, from the API.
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
// without a workspace: the table of zero ps (ADR 0096: the answer of zero-cp).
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
	// the open merge requests that need the user, from the API (ADR 0103)
	if n := mrsNeedingYou(o.rows); len(n) > 0 {
		fmt.Fprintln(out, "\nMerge requests that need you:")
		for _, l := range n {
			fmt.Fprintln(out, "  "+l)
		}
	}
	for _, w := range o.warn {
		fmt.Fprintf(out, "warning: %s\n", w)
	}
	fmt.Fprintln(os.Stderr, lsLegend)
	return nil
}

// mrsNeedingYou are the lines zero ps prints under the table: the workspace,
// the reason, the title and the web URL of each open merge request.
func mrsNeedingYou(rows []wsRow) []string {
	var out []string
	for _, r := range rows {
		for _, m := range r.info.mrs {
			out = append(out, fmt.Sprintf("%s  %s  %s  %s", r.Name, m.Need, m.Title, m.URL))
		}
	}
	return out
}

// StatusCmd prints zero workspace inspect of a workspace: the lines zero-cp answers.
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

// PsOut prints zero ps: the table, or with format json or yaml the overview as
// the API answers it (ADR 0097).
func PsOut(out io.Writer, format string) error {
	if format == "" {
		return Ls(out)
	}
	var ov Overview
	if _, err := apiDo("GET", "/v1/overview", nil, &ov); err != nil {
		return err
	}
	return Format(out, format, ov)
}

// WorkspaceList prints zero workspace ls: the workspaces and their directories
// from the config, plain or as json or yaml. It reads no sandbox, so it works
// without zero-cp (ADR 0097).
func WorkspaceList(out io.Writer, format string) error {
	c, err := loadConfig()
	if err != nil {
		return err
	}
	if format == "" {
		return Workspace(out, "", []string{"ls"})
	}
	type item struct {
		Name        string   `json:"name"`
		Directories []string `json:"directories"`
	}
	names := make([]string, 0, len(c.Workspaces))
	for n := range c.Workspaces {
		names = append(names, n)
	}
	sort.Strings(names)
	items := make([]item, 0, len(names))
	for _, n := range names {
		items = append(items, item{n, c.Workspaces[n].Directories})
	}
	return Format(out, format, struct {
		Workspaces []item `json:"workspaces"`
	}{items})
}

// InspectOut prints zero workspace inspect of one workspace: the status lines
// (plain), or with format json or yaml the status and the details the API
// answers (ADR 0097).
func InspectOut(out io.Writer, name, format string) error {
	if format == "" {
		return StatusCmd(out, name)
	}
	id, err := workspaceID(name)
	if err != nil {
		return err
	}
	var st Status
	if _, err := apiDo("GET", "/v1/workspaces/"+id+"/status", nil, &st); err != nil {
		return err
	}
	var d Details
	if _, err := apiDo("GET", "/v1/workspaces/"+id+"/details", nil, &d); err != nil {
		return err
	}
	return Format(out, format, struct {
		Name    string  `json:"name"`
		ID      string  `json:"id"`
		Status  Status  `json:"status"`
		Details Details `json:"details"`
	}{name, id, st, d})
}

// firstRunRead is the first run of one workspace, from the API: the plan the
// first-run screen draws (needed false when there is nothing to ask).
func firstRunRead(name string) (FirstRun, error) {
	id, err := workspaceID(name)
	if err != nil {
		return FirstRun{}, err
	}
	var fr FirstRun
	_, err = apiDo("GET", "/v1/workspaces/"+id+"/first-run", nil, &fr)
	return fr, err
}

// firstPreviewRead is the policy lines a choice would write, from the API.
func firstPreviewRead(name string, c FirstChoice) ([]string, error) {
	id, err := workspaceID(name)
	if err != nil {
		return nil, err
	}
	var p FirstPreview
	_, err = apiDo("POST", "/v1/workspaces/"+id+"/first-run/preview", c, &p)
	return p.Policy, err
}
