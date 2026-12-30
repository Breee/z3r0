package policy

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"

	"github.com/Breee/z3r0/internal/core"
	"go.yaml.in/yaml/v3"
)

// Policy is the project policy (docs/architecture/07a-policy-sources-and-lifecycle.md).
type Policy struct {
	Network struct {
		Allow []string `yaml:"allow"`
	} `yaml:"network"`
	Capabilities []string `yaml:"capabilities"`
	// Tools are the forge MCP tools the workspace may call (expanded names).
	Tools []string `yaml:"tools,omitempty"`
	// Image is the sandbox base image reference; empty is the dev image. Its
	// change is a widening (the image is code that runs in the sandbox).
	Image string `yaml:"image,omitempty"`
	// Providers are the model providers whose keys the user approved; a new
	// one sends its key to its own host and is a question (ADR 0096).
	Providers []string `yaml:"providers,omitempty"`
	// Directories are host directories copied into the sandbox; a new one is a
	// question (ADR 0039, ADR 0096).
	Directories []string `yaml:"directories,omitempty"`
	// Instructions and Skills are host files copied into the sandbox; a new one
	// is a question (ADR 0049, ADR 0096).
	Instructions []string `yaml:"instructions,omitempty"`
	Skills       []string `yaml:"skills,omitempty"`
	// MCPServers are remote MCP servers the sandbox may call through zero's
	// host-side relay (ADR 0098). The sandbox never gets the URL or the token.
	MCPServers []core.MCPServer `yaml:"mcp_servers,omitempty"`
	// SandboxBackend is the isolation the sandbox was made with; a change is a
	// question. Empty is the default backend.
	SandboxBackend string `yaml:"sandbox_backend,omitempty"`
}

var DefaultCaps = []string{
	"git.read", "git.commit", "git.push",
	"gitlab.issue.read", "gitlab.mr.read", "gitlab.pipeline.read",
}

var HostRe = regexp.MustCompile(`^(\*\.)?[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)

// Union: every host and every capability of ps, each once, in order.
func Union(ps ...*Policy) *Policy {
	u := &Policy{}
	for _, p := range ps {
		for _, h := range p.Network.Allow {
			if !slices.Contains(u.Network.Allow, h) {
				u.Network.Allow = append(u.Network.Allow, h)
			}
		}
		for _, c := range p.Capabilities {
			if !slices.Contains(u.Capabilities, c) {
				u.Capabilities = append(u.Capabilities, c)
			}
		}
	}
	return u
}

// CheckForgeHost refuses a network.allow entry for the forge host: it would
// add up with the forge rule and open every project on the host again
// (ADR 0046).
func CheckForgeHost(host string, allow []string) error {
	for _, h := range allow {
		if h == host || strings.HasPrefix(h, "*.") && strings.HasSuffix(host, h[1:]) {
			return fmt.Errorf("policy.network.allow: %s covers the forge host; zero limits that host to the workspace's projects; take the entry out", h)
		}
	}
	return nil
}

func Parse(b []byte) (*Policy, error) {
	var p Policy
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(&p); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	for _, h := range p.Network.Allow {
		if !HostRe.MatchString(h) {
			return nil, fmt.Errorf("network.allow: invalid host %q", h)
		}
	}
	if err := core.CheckMCPServers(p.MCPServers); err != nil {
		return nil, err
	}
	return &p, nil
}

// Widened returns the entries of p that old does not grant, as "kind value".
// A new tool widens; a changed image widens (shown as old -> new, the empty
// image is the dev image). Removing a tool or a capability does not.
func Widened(old, p *Policy) []string {
	var w []string
	for _, h := range p.Network.Allow {
		if !slices.Contains(old.Network.Allow, h) {
			w = append(w, "network "+h)
		}
	}
	for _, c := range p.Capabilities {
		if !slices.Contains(old.Capabilities, c) {
			w = append(w, "capability "+c)
		}
	}
	for _, t := range p.Tools {
		if !slices.Contains(old.Tools, t) {
			w = append(w, "tool "+t)
		}
	}
	for _, pr := range p.Providers {
		if !slices.Contains(old.Providers, pr) {
			w = append(w, "provider "+pr)
		}
	}
	for _, d := range p.Directories {
		if !slices.Contains(old.Directories, d) {
			w = append(w, "directory "+d)
		}
	}
	for _, f := range p.Instructions {
		if !slices.Contains(old.Instructions, f) {
			w = append(w, "instructions "+f)
		}
	}
	for _, d := range p.Skills {
		if !slices.Contains(old.Skills, d) {
			w = append(w, "skill "+d)
		}
	}
	for _, m := range p.MCPServers {
		prev := core.MCPServer{}
		for _, o := range old.MCPServers {
			if o.Name == m.Name {
				prev = o
			}
		}
		if prev.URL != m.URL || prev.TokenEnv != m.TokenEnv {
			w = append(w, "mcp "+m.Name+" "+m.URL)
		}
		for _, t := range m.Tools {
			if !slices.Contains(prev.Tools, t) && (prev.URL == m.URL && prev.TokenEnv == m.TokenEnv) {
				w = append(w, "mcp "+m.Name+" tool "+t)
			}
		}
	}
	if backend(p) != backend(old) {
		w = append(w, "sandbox_backend "+backend(old)+" -> "+backend(p))
	}
	if p.Image != old.Image {
		w = append(w, "image "+imageOrDev(old.Image)+" -> "+imageOrDev(p.Image))
	}
	return w
}

// backend is the sandbox backend of a policy. Empty is the default backend,
// so a policy that does not name one and one that names the default are the same.
func backend(p *Policy) string {
	if p.SandboxBackend == "" {
		return core.DefaultRuntime
	}
	return p.SandboxBackend
}

// imageOrDev names an image for the prompt: empty is the dev image.
func imageOrDev(ref string) string {
	if ref == "" {
		return "(dev image)"
	}
	return ref
}

// FromWorkspace builds the policy from a workspace's policy block. The
// lists are checked by Parse-style validation when the config is loaded.
func FromWorkspace(caps, allow []string) *Policy {
	p := &Policy{Capabilities: caps}
	p.Network.Allow = allow
	return p
}
