package zero

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Breee/z3r0/internal/forge/gitlab"
)

// mrStateTTL is how long a merge request's read state is reused. The ps and
// TUI refresh often; one GET per saved merge request per refresh is too many.
const mrStateTTL = 30 * time.Second

// mrStates caches successful reads per host, project and iid. Errors are not
// cached, so a failed read is retried on the next refresh.
var mrStates = struct {
	sync.Mutex
	m   map[string]mrStateEntry
	now func() time.Time
}{m: map[string]mrStateEntry{}, now: time.Now}

type mrStateEntry struct {
	st gitlab.MRState
	at time.Time
}

// mrRef reads project and iid from a merge request URL of host. The URL must
// be on that host, name the project the record says, and end in a numeric iid;
// anything else is refused so the GET never reaches another project.
func mrRef(url, host, project string) (iid string, ok bool) {
	rest, found := strings.CutPrefix(url, "https://"+host+"/")
	if !found {
		return "", false
	}
	p, after, found := strings.Cut(rest, "/-/merge_requests/")
	if !found || p != project {
		return "", false
	}
	if i := strings.IndexAny(after, "/?#"); i >= 0 {
		after = after[:i]
	}
	if _, err := strconv.Atoi(after); err != nil || after == "" || strings.HasPrefix(after, "+") || strings.HasPrefix(after, "-") {
		return "", false
	}
	return after, true
}

// mrState returns the read state of one merge request, from the cache while
// it is fresh, otherwise from one GET on the host.
func mrState(f gitlab.Forge, project, iid string) (gitlab.MRState, error) {
	key := f.HostName + "\x00" + project + "\x00" + iid
	mrStates.Lock()
	defer mrStates.Unlock()
	now := mrStates.now()
	if e, ok := mrStates.m[key]; ok && now.Sub(e.at) < mrStateTTL {
		return e.st, nil
	}
	st, err := f.MergeRequest(project, iid)
	if err != nil {
		return st, err
	}
	mrStates.m[key] = mrStateEntry{st: st, at: now}
	return st, nil
}

// needsYou keeps the merge requests a workspace's gate saved that are open and
// need the user (ADR 0103). The read is a GET on the host, through the host's
// glab session; the sandbox never sees it and nothing is written. A merge
// request whose state cannot be read, or whose URL does not match its project
// on the forge host, is left out, and the warning says why.
func needsYou(dir string, mrs []mrRecord) (keep []mrRecord, warn []string) {
	f, ok := forgeOf(dir).(gitlab.Forge)
	if !ok {
		return nil, nil
	}
	for _, m := range mrs {
		iid, ok := mrRef(m.URL, f.HostName, m.Project)
		if !ok {
			warn = append(warn, fmt.Sprintf("merge request %q does not match project %s on %s; not checked", m.URL, m.Project, f.HostName))
			continue
		}
		st, err := mrState(f, m.Project, iid)
		if err != nil {
			warn = append(warn, fmt.Sprintf("merge request !%s state not checked: %v", iid, err))
			continue
		}
		if why := st.Needs(); why != "" {
			m.Need = why
			keep = append(keep, m)
		}
	}
	return keep, warn
}
