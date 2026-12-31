package zero

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Breee/z3r0/internal/agent/opencode"
	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/guidance/hostfiles"
	"github.com/Breee/z3r0/internal/model/litellm"
)

// Instructions and skills of a workspace (ADR 0049): plain files on the host,
// copied read-only into the sandbox next to the input directories and named in
// the opencode user config of the sandbox.

// builtinRel is zero's own instruction file in the sandbox, relative to the
// home directory. It is written by zero for every sandbox, outside the staging
// directory, so no user file can have its name.
const builtinRel = ".config/zero/zero.md"

// guidanceConfig is the opencode config that names zero's instruction file
// first, then the copied instructions and skills of the workspace.
func guidanceConfig(instr, skills []string, models []core.Model, model, baseURL string, relay []core.ToolServer) string {
	root := inputMount + "/" + hostfiles.Dir
	c := map[string]any{"$schema": "https://opencode.ai/config.json"}
	l := []string{"~/" + builtinRel}
	for _, f := range instr {
		l = append(l, root+"/instructions/"+filepath.Base(f))
	}
	c["instructions"] = l
	if len(skills) > 0 {
		c["skills"] = []string{root + "/skills"}
	}
	if len(models) > 0 {
		c["providers"] = map[string]any{litellm.OpencodeID: litellm.OpencodeProvider(models, baseURL)}
		if model != "" {
			c["model"] = litellm.OpencodeID + "/" + model
		}
	}
	// The MCP servers the approved policy grants, through zero's relay (ADR
	// 0098): a name and a URL only; the sandbox never holds a token.
	if len(relay) > 0 {
		servers := map[string]any{}
		for _, t := range relay {
			servers[t.Name] = map[string]any{"type": "remote", "url": t.URL, "oauth": false}
		}
		c["mcp"] = map[string]any{"servers": servers}
	}
	b, _ := json.MarshalIndent(c, "", "  ")
	return string(b) + "\n"
}

// builtinScript writes zero's instruction file into the sandbox.
func builtinScript(caps []string, repos bool) string {
	f := "\"$HOME/" + builtinRel + "\""
	// rm first: the file is 0444 from the last run, and the mode is not a
	// security boundary, only a mark that the agent should not edit it.
	return "mkdir -p \"$(dirname " + f + ")\" && rm -f " + f + " && printf %s " + core.ShellQuote(builtinText(caps, repos)) + " > " + f + " && chmod 0444 " + f
}

// builtinText is zero's instruction file for a workspace with the
// capabilities caps and repos (repositories pushed through the gate). It states
// what the gate and the policy enforce (ADR 0085, #102, #134, #189).
func builtinText(caps []string, repos bool) string {
	has := func(c string) bool { return slices.Contains(caps, c) }
	var b strings.Builder
	p := func(s ...string) {
		for _, x := range s {
			b.WriteString(x)
		}
		b.WriteString("\n")
	}
	p("# You are in a zero sandbox")
	p()
	p("You run inside a zero sandbox, on behalf of the user who started it. The sandbox has its own file system: it cannot read the user's home directory, SSH keys or other repositories.")
	p()
	p("The policy of this workspace limits the sandbox, and zero enforces it outside the sandbox:")
	if repos {
		p("- Files: the repositories are copies in ", repoRoot, "/<name>. Input directories under ", inputMount, " are read-only.")
	} else {
		p("- Files: input directories under ", inputMount, " are read-only.")
	}
	p("- Network: only the hosts the policy allows are reachable. Other hosts are blocked.")
	p("- Access: the sandbox holds no real forge token. zero adds the access to requests outside the sandbox.")
	p()
	if !repos {
		p("This workspace has no repository that zero pushes. Nothing is pushed through zero's push gate.")
		return b.String()
	}
	p("Pushes go through zero's push gate. A direct push to the forge is blocked.")
	p("- Push only to refs/heads/zero/<topic>, where <topic> is one path segment: lowercase letters, digits and hyphens. Other branches, tags and branch deletes are refused.")
	p("- One branch per change: create a new zero/<topic> for each merge request. You may update only the zero/ branches this workspace created. For a zero/ branch created by someone else, push a new zero/<topic> instead.")
	if has(core.CapCIRun) {
		p("- Pipelines start on your pushes. While your branch changes a pipeline definition (.gitlab-ci.yml, files under .gitlab/, any .yml or .yaml file), the pipeline is skipped until a person starts it.")
	} else {
		p("- Pipelines do not start on your pushes: the gate adds ci.skip. A person starts them.")
	}
	if has(core.CapMRCreate) {
		p("- To open a merge request, add git push options: -o merge_request.create, and optionally -o merge_request.title=<title> and -o merge_request.target=<branch>. The title defaults to the branch name, the target to main. After the push zero opens the merge request and prints its URL.")
		p("  No other push option is accepted. With ci.run, a push that changes a pipeline definition is refused if it carries any push option.")
		if !has(core.CapCIRun) {
			p("  Without ci.run, zero puts \"[skip ci] \" in front of the title, so its pipeline does not start.")
		}
	} else {
		p("- This workspace may not open merge requests, and push options are refused. Push the branch and ask the user to open the merge request.")
	}
	p("- Do not call the GitLab API to open merge requests.")
	p()
	p("When zero refuses something, tell the user what zero said (the line starting with \"zero:\" or \"push denied:\"). Do not work around a refusal: do not use another remote, another branch name, changed options or another tool to get past it.")
	return b.String()
}

// syncGuidance writes zero's instruction file and the opencode user config
// that names it, the copied instructions and skills and the models. It only
// replaces a config zero wrote itself (state opencode.sha).
func (s *Sandbox) syncGuidance(out io.Writer, models []core.Model) error {
	if _, err := s.ssh(builtinScript(s.Caps, len(s.repos()) > 0 && s.read("forge") != "")); err != nil {
		return err
	}
	relay, err := s.relayServers()
	if err != nil {
		return err
	}
	base, err := s.modelBaseURL(models)
	if err != nil {
		return err
	}
	want := guidanceConfig(s.Instructions, s.allSkills(), models, s.Model, base, relay)
	mine := s.read("opencode.sha")
	cur, err := s.ssh("f=" + opencode.ConfigPath + "; test -e \"$f\" && sha256sum \"$f\" | cut -d' ' -f1 || true")
	if err != nil {
		return err
	}
	cur = strings.TrimSpace(cur)
	if cur != "" && cur != mine {
		fmt.Fprintf(out, "instructions, skills and models: not announced to opencode, the sandbox has an opencode config zero did not write (~/.config/opencode/opencode.json); remove it there and run zero up\n")
		return nil
	}
	sum := sha256.Sum256([]byte(want))
	sha := hex.EncodeToString(sum[:])
	if sha == cur {
		return nil
	}
	// With a kept model key nothing else restarts opencode's service, and
	// it reads its config at start.
	restart := ""
	if s.keptKey {
		restart = " && opencode service restart >/dev/null"
	}
	if _, err := s.ssh("f=" + opencode.ConfigPath + "; mkdir -p \"$(dirname \"$f\")\" && printf %s " + core.ShellQuote(want) + " > \"$f\"" + restart); err != nil {
		return err
	}
	return s.write("opencode.sha", sha, 0o600)
}

// modelBaseURL is the model URL the sandbox's opencode config names: the host
// relay (ADR 0105), never the endpoint. No models, no URL.
func (s *Sandbox) modelBaseURL(models []core.Model) (string, error) {
	if len(models) == 0 {
		return "", nil
	}
	prefix, err := modelPrefix(s)
	if err != nil {
		return "", err
	}
	return llmRelayRoot(prefix) + "/v1", nil
}
