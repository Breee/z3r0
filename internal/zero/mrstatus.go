package zero

import (
	"fmt"
	"strconv"

	"github.com/Breee/z3r0/internal/forge/gitlab"
)

// needsYou keeps the merge requests a workspace's gate saved that are open and
// need the user (ADR 0103). The read is a GET on the host, through the host's
// glab session; the sandbox never sees it and nothing is written. A merge
// request whose state cannot be read is left out, and the warning says why.
func needsYou(dir string, mrs []mrRecord) (keep []mrRecord, warn []string) {
	f, ok := forgeOf(dir).(gitlab.Forge)
	if !ok {
		return nil, nil
	}
	for _, m := range mrs {
		iid := mrIID(m.URL)
		if _, err := strconv.Atoi(iid); err != nil {
			continue
		}
		st, err := f.MergeRequest(m.Project, iid)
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
