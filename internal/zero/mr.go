package zero

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/Breee/z3r0/internal/core"
)

// SkipCITag is the title prefix that tells GitLab not to start the pipeline of
// a merge request (verified on gitlab.com: the title skipped the pipeline, the
// description did not). zero adds it when the workspace has no ci.run (#189).
const SkipCITag = "[skip ci] "

// MRTitle is the title zero opens a merge request with. Without ci.run the
// merge request's pipeline must not start, so the title carries SkipCITag
// (#189). A title that already has it is not changed twice.
func MRTitle(title string, ciRun bool) string {
	if ciRun || strings.HasPrefix(title, SkipCITag) {
		return title
	}
	return SkipCITag + title
}

// MR opens a merge request from the workspace's session branch and prints its
// URL. Only the host runs it: the token that creates the merge request is
// minted for this call, never given to the agent, and revoked after (#189).
func (s *Sandbox) MR(out io.Writer, title, target string) error {
	if !slices.Contains(s.Caps, core.CapMRCreate) {
		return fmt.Errorf("the workspace has no %s: add it to policy.capabilities to open merge requests", core.CapMRCreate)
	}
	if !s.exists() {
		return s.errNoSandbox()
	}
	f, paths, err := s.dirForge()
	if err != nil {
		return err
	}
	if f == nil {
		return fmt.Errorf("no directory of the workspace is on a forge: zero mr needs a GitLab project")
	}
	if len(s.Directories) == 0 || paths[s.Directories[0]] == "" {
		return fmt.Errorf("the first directory of the workspace is not a forge project: zero mr opens merge requests of the first one")
	}
	project := paths[s.Directories[0]]
	if err := f.LoggedIn(); err != nil {
		return err
	}
	// the agent's permissions never include merge request creation: the host
	// token adds it for this one call (#189)
	var caps []string
	for _, c := range s.Caps {
		if c != core.CapMRCreate {
			caps = append(caps, c)
		}
	}
	perms, err := f.Permissions(caps, s.tokenTools())
	if err != nil {
		return err
	}
	perms = append(perms, "create_merge_request")
	tok, id, name, err := s.mint(f, s.orderedPaths(paths), perms)
	if err != nil {
		return fmt.Errorf("%s: %w", f.Name(), err)
	}
	defer f.Revoke(id, name)
	web, err := createMR("https://"+f.Host()+"/api/v4", tok, project, "zero/"+strings.TrimPrefix(s.Name, "zero-"), target, MRTitle(title, slices.Contains(s.Caps, core.CapCIRun)))
	if err != nil {
		return err
	}
	fmt.Fprintln(out, web)
	return nil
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
