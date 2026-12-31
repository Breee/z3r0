package zero

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/sandbox/openshell"
	"github.com/Breee/z3r0/internal/workspace"
)

// The read answers of the API (ADR 0096): the overview the CLI's ls and the
// TUI's list show, the status and details of one workspace, and the activity
// and agent logs as pages with a cursor. The client does no reads of its own:
// it decodes these types and renders them.

// Overview answers GET /v1/overview.
type Overview struct {
	Workspaces []WorkspaceRow `json:"workspaces"`
	Leftovers  []string       `json:"leftovers"`
	Warnings   []string       `json:"warnings"`
	Parts      []Part         `json:"parts"`
	// VMAvailable: the MicroVM gateway answered, so a new workspace may ask for
	// a VM; the screen offers the kind only then (ADR 0061)
	VMAvailable bool `json:"vm_available"`
}

// WorkspaceRow is one workspace of the overview (schema Row). Its fields are
// the table's cells; the screen reads its extras from Details.
type WorkspaceRow struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Owner       string   `json:"owner"`
	Status      string   `json:"status"`
	Tool        string   `json:"tool"`
	Directories int      `json:"directories"`
	Access      string   `json:"access"`
	Rules       string   `json:"rules"`
	Dirs        []string `json:"dirs"`
	Policy      PolicyOf `json:"policy"`
	MRs         []MR     `json:"mrs"`
	// the detail facts, computed by the server from the state (ADR 0096): the
	// client formats them and reads no state itself
	GitLabHost  string   `json:"gitlab_host"`
	Projects    []string `json:"projects"`
	Permissions []string `json:"sandbox_permissions"`
	Identity    string   `json:"identity"`
	Grant       bool     `json:"grant"`
	// RenamedFrom are the old names this workspace may have been renamed from
	// by hand (ADR 0077 rule 6); the screen asks before it starts (#238)
	RenamedFrom []string `json:"renamed_from"`
	// the rest of the workspace config the screen shows (the server reads it)
	Model   string   `json:"model"`
	Models  []string `json:"models"`
	Tools   []string `json:"tools"`
	Backend string   `json:"sandbox_backend"`
	Agent   string   `json:"agent"`
	CPU     string   `json:"cpu"`
	Mem     string   `json:"mem"`
	Usage   string   `json:"usage"`
}

// PolicyOf is the policy of a workspace config as the screens read it (schema
// Policy).
type PolicyOf struct {
	Capabilities []string `json:"capabilities"`
	Allow        []string `json:"allow"`
}

// MR is a merge request the gate saved (schema MR).
type MR struct {
	URL     string `json:"url"`
	Title   string `json:"title"`
	Project string `json:"project"`
	Time    string `json:"time"`
	// Need is why the merge request needs the user: open, and one of
	// conflicts, pipeline failed, unresolved comments, ready to merge
	Need string `json:"need"`
}

// Part is one line of the top block (schema Part).
type Part struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	Value  string `json:"value"`
	Note   string `json:"note"`
	Reason string `json:"reason,omitempty"`
}

// Status answers GET /v1/workspaces/{id}/status (schema Status).
type Status struct {
	Sandbox string   `json:"sandbox"`
	Forward string   `json:"forward"`
	Access  string   `json:"access"`
	Lines   []string `json:"lines"`
}

// Details answers GET /v1/workspaces/{id}/details (schema Details): the two
// tabs of the detail view that are not logs, one line each.
type Details struct {
	Overview []string `json:"overview"`
	Access   []string `json:"access"`
}

// ActivityPage answers GET /v1/workspaces/{id}/activity: gate.log records as
// lines, with the cursor for the next call (schema LogPage).
type ActivityPage = LogPage

// serveOverview answers the overview of every workspace.
func serveOverview(w http.ResponseWriter, _ *http.Request, _ []string) {
	o, err := loadOverview()
	if err != nil {
		apiError(w, http.StatusInternalServerError, codeFailed, err.Error())
		return
	}
	leftovers, warnings := o.report()
	writeJSON(w, http.StatusOK, Overview{
		Workspaces:  o.workspaceRows(),
		Leftovers:   leftovers,
		Warnings:    warnings,
		Parts:       o.parts(),
		VMAvailable: o.reachable[openshell.VMGateway],
	})
}

// workspaceRows is the table: one row per workspace, sorted by name.
func (o *overview) workspaceRows() []WorkspaceRow {
	out := make([]WorkspaceRow, 0, len(o.rows))
	use := usageOf(o)
	for _, r := range o.rows {
		w := o.c.Workspaces[r.Name]
		u := use[r.Name]
		out = append(out, WorkspaceRow{ID: r.ID, Name: r.Name, Owner: "local", Status: r.Status, Tool: r.Runtime,
			Directories: r.Directories, Access: r.Token, Rules: r.Policy, Dirs: w.Directories,
			Policy: PolicyOf{Capabilities: w.Policy.Capabilities, Allow: w.Policy.Network.Allow}, MRs: mrsOf(r.info.mrs),
			GitLabHost: r.info.host, Projects: r.info.paths, Permissions: r.info.caps,
			Identity: r.info.identity, Grant: r.info.grant,
			RenamedFrom: renamedFrom(r.Name, o),
			Model:       w.Model, Models: w.Models, Tools: w.Policy.Tools, Backend: w.SandboxBackend,
			Agent: u.Agent, CPU: u.CPU, Mem: u.Mem, Usage: u.Note})
	}
	return out
}

// parts is the top block: the cheap checks the overview already holds.
func (o *overview) parts() []Part {
	var out []Part
	for _, p := range cheapParts(o, defaultPartProbes()) {
		out = append(out, Part{Name: p.Name, State: p.State, Value: p.Value, Note: p.Note, Reason: p.Reason})
	}
	return out
}

func mrsOf(mrs []mrRecord) []MR {
	out := []MR{}
	for _, m := range mrs {
		out = append(out, MR{URL: m.URL, Title: m.Title, Project: m.Project, Time: m.Time.Format(time.RFC3339), Need: m.Need})
	}
	return out
}

// serveStatus answers zero workspace inspect for one workspace.
func serveStatus(w http.ResponseWriter, _ *http.Request, p []string) {
	ws, ok := apiWorkspace(w, p[1])
	if !ok {
		return
	}
	s, err := apiSandbox(ws.Name)
	if err != nil {
		apiError(w, http.StatusNotFound, codeNotFound, err.Error())
		return
	}
	lines := s.Status()
	st := Status{Sandbox: "none", Forward: "off", Access: "none", Lines: lines}
	st.Sandbox, st.Forward, st.Access = statusHead(lines)
	writeJSON(w, http.StatusOK, st)
}

// statusHead reads the three words of the header from the status lines.
func statusHead(lines []string) (sandbox, forward, access string) {
	sandbox, forward, access = "none", "off", "none"
	for _, l := range lines {
		switch {
		case strings.HasPrefix(l, "sandbox ") && strings.HasSuffix(l, ": up"):
			sandbox = "up"
		case strings.HasPrefix(l, "sandbox ") && strings.HasSuffix(l, ": paused (zero up continues)"):
			sandbox = "paused"
		case strings.HasPrefix(l, "forward: ") && l != "forward: off":
			forward = strings.TrimPrefix(l, "forward: ")
		case strings.Contains(l, " access: ") && !strings.Contains(l, "access: none"):
			access = l[strings.Index(l, " access: ")+len(" access: "):]
		}
	}
	return sandbox, forward, access
}

// serveDetails answers the Overview and Access tabs of one workspace.
func serveDetails(w http.ResponseWriter, _ *http.Request, p []string) {
	ws, ok := apiWorkspace(w, p[1])
	if !ok {
		return
	}
	o, err := loadOverview()
	if err != nil {
		apiError(w, http.StatusInternalServerError, codeFailed, err.Error())
		return
	}
	row := o.rowOf(ws.Name)
	if row == nil {
		apiError(w, http.StatusNotFound, codeNotFound, "no workspace "+p[1])
		return
	}
	writeJSON(w, http.StatusOK, Details{
		Overview: row.overviewLines(o.c.Workspaces[ws.Name]),
		Access:   row.accessLines(o.c.Workspaces[ws.Name]),
	})
}

// rowOf is the overview row of the workspace name.
func (o *overview) rowOf(name string) *wsRow {
	for i := range o.rows {
		if o.rows[i].Name == name {
			return &o.rows[i]
		}
	}
	return nil
}

// overviewLines is the Overview tab of a workspace as text, one line each.
func (r *wsRow) overviewLines(w *workspace.Workspace) []string {
	in := r.info
	kind := in.kind
	if kind == "" {
		kind = "- (no sandbox yet)"
	}
	agent := "- (no forward running)"
	if in.port != "" {
		agent = "http://127.0.0.1:" + in.port
	}
	rules := r.Policy
	if rules == "changed" {
		rules += " (u applies the change)"
	}
	out := []string{"Status: " + r.Status, "Sandbox: " + kind, "Agent: " + agent, "Access: " + r.Token, "Rules: " + rules}
	for _, m := range in.mrs {
		out = append(out, "Merge request: "+m.URL+" "+m.Title+" "+m.Project)
	}
	if w == nil {
		return out
	}
	if w.Model != "" {
		out = append(out, "Model: "+w.Model)
	}
	out = listLines(out, "Directories", w.Directories)
	out = listLines(out, "Permissions (policy of the workspace config)", w.Policy.Capabilities)
	out = listLines(out, "Other hosts the sandbox may reach besides GitLab", w.Policy.Network.Allow)
	out = listLines(out, "Tools", w.Policy.Tools)
	return listLines(out, "Models", w.Models)
}

// accessLines is the Access tab of a workspace as text, one line each.
func (r *wsRow) accessLines(w *workspace.Workspace) []string {
	in := r.info
	host := in.host
	if host == "" {
		host = "- (no GitLab access)"
	}
	where := "-"
	switch {
	case in.grant:
		where = "granted to the sandbox's identity"
	case in.host != "":
		where = "stored in the sandbox service"
	}
	id := "-"
	if in.identity != "" {
		id = in.identity
	}
	out := []string{"GitLab: " + host, "Time left: " + r.Token, "Kept: " + where, "Identity: " + id}
	out = listLines(out, "Projects", in.paths)
	out = listLines(out, "Permissions (the sandbox runs with)", in.caps)
	if w != nil {
		out = listLines(out, "Other hosts the sandbox may reach besides GitLab", w.Policy.Network.Allow)
		out = listLines(out, "Tools", w.Policy.Tools)
	}
	return out
}

// listLines appends a titled list, nothing when the list is empty.
func listLines(out []string, title string, items []string) []string {
	if len(items) == 0 {
		return out
	}
	out = append(out, "", title+":")
	for _, i := range items {
		out = append(out, "   "+i)
	}
	return out
}

// serveActivity pages the gate.log records of a workspace after the cursor.
// Records are kept as they were written; the client renders them.
func serveActivity(w http.ResponseWriter, r *http.Request, p []string) {
	ws, ok := apiWorkspace(w, p[1])
	if !ok {
		return
	}
	servePage(w, r, readLines(filepath.Join(stateDir(ws.Name), "gate.log")))
}

// servePage writes the lines after the cursor, at most logPage of them, and
// the cursor for the next call (the count of lines seen).
func servePage(w http.ResponseWriter, r *http.Request, lines []string) {
	after := 0
	if a := r.URL.Query().Get("after"); a != "" {
		n, err := strconv.Atoi(a)
		if err != nil || n < 0 {
			apiError(w, http.StatusBadRequest, codeBadRequest, "after must be a cursor from a previous answer")
			return
		}
		after = n
	}
	if after > len(lines) {
		after = len(lines)
	}
	items := lines[after:]
	if len(items) > logPage {
		items = items[len(items)-logPage:]
	}
	writeJSON(w, http.StatusOK, LogPage{Items: items, Next: strconv.Itoa(len(lines))})
}

// readLines is the lines of a file, empty when it has none.
func readLines(path string) []string {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	s := strings.TrimRight(core.Clean(string(b)), "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// renamedFrom is what the start of workspace name asks about: the names that
// left the config with their state, when name is new (ADR 0077 rule 6).
func renamedFrom(name string, o *overview) []string {
	names := make([]string, 0, len(o.c.Workspaces))
	for n := range o.c.Workspaces {
		names = append(names, n)
	}
	return workspace.RenamedFrom(name, names)
}
