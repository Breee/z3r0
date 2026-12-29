package zero

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/Breee/z3r0/internal/gate"
)

// SkipCITag is the title prefix that tells GitLab not to start the pipeline of
// a merge request (verified on gitlab.com: the title skipped the pipeline, the
// description did not). The gate adds it when the workspace has no ci.run (#189).
const SkipCITag = "[skip ci] "

// MRTitle is the title of a merge request the gate opens. Without ci.run the
// merge request's pipeline must not start, so the title carries SkipCITag.
// A title that already has it is not changed twice.
func MRTitle(title string, ciRun bool) string {
	if ciRun || strings.HasPrefix(title, SkipCITag) {
		return title
	}
	return SkipCITag + title
}

// openMR opens the merge request the agent asked for with push options
// (#189), from the branch just pushed to the project of repo. The gate holds
// no token that creates merge requests: a token with create_merge_request is
// minted for this one call and revoked after it. It returns the merge
// request's web URL.
func (gs *gateSession) openMR(repo, ref string, m gate.MROptions) (string, error) {
	f := forgeOf(gs.state)
	if f == nil {
		return "", fmt.Errorf("no forge")
	}
	project := strings.TrimSuffix(strings.TrimPrefix(repo, "/"), ".git")
	source := strings.TrimPrefix(ref, "refs/heads/")
	title, target := m.Title, m.Target
	if title == "" {
		title = source
	}
	if target == "" {
		target = "main"
	}
	// read_project and the merge request permission only: no push, no read of
	// the agent's other capabilities
	perms, err := f.Permissions(nil, nil)
	if err != nil {
		return "", err
	}
	perms = append(perms, "create_merge_request")
	s := &Sandbox{Name: gs.name, State: gs.state}
	tok, err := s.mint(f, []string{project}, perms)
	if err != nil {
		return "", fmt.Errorf("%s: %w", f.Name(), err)
	}
	defer f.Revoke(tok.ID, tok.Name)
	defer os.Remove(s.path("forge.minting"))
	return createMR("https://"+f.Host()+"/api/v4", tok.Secret, project, source, target, MRTitle(title, gs.ciRun))
}

// createMR posts a merge request and returns its web URL.
func createMR(api, token, project, source, target, title string) (string, error) {
	body, _ := json.Marshal(map[string]string{"source_branch": source, "target_branch": target, "title": title})
	req, err := http.NewRequest(http.MethodPost, api+"/projects/"+url.PathEscape(project)+"/merge_requests", strings.NewReader(string(body)))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("forge not reached")
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusCreated {
		return "", fmt.Errorf("forge answered %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	var mr struct {
		WebURL string `json:"web_url"`
	}
	if err := json.Unmarshal(b, &mr); err != nil || mr.WebURL == "" {
		return "", fmt.Errorf("bad response from the forge")
	}
	return mr.WebURL, nil
}
