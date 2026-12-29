// Package fake is an in-memory core.SandboxProvider for tests.
package fake

import (
	"fmt"
	"io"

	"github.com/Breee/z3r0/internal/core"
)

// Provider keeps sandboxes in memory: name to state.
type Provider struct {
	boxes map[string]string
	bound map[string]map[string]bool // sandbox name -> credential IDs bound to it
}

func New() *Provider {
	return &Provider{boxes: map[string]string{}, bound: map[string]map[string]bool{}}
}

// Bound lists the credential IDs bound to a sandbox; the conformance suite
// checks the effect of Bind and Unbind through it.
func (p *Provider) Bound(name string) []string {
	var out []string
	for id := range p.bound[name] {
		out = append(out, id)
	}
	return out
}

func (p *Provider) Name() string        { return "fake" }
func (p *Provider) Check() []core.Check { return []core.Check{{Name: "sandbox fake"}} }

func (p *Provider) List() ([]core.Sandbox, error) {
	var out []core.Sandbox
	for n, s := range p.boxes {
		out = append(out, core.Sandbox{Name: n, State: s})
	}
	return out, nil
}

func (p *Provider) Create(spec core.SandboxSpec) error {
	if _, ok := p.boxes[spec.Name]; ok {
		return fmt.Errorf("sandbox %s exists", spec.Name)
	}
	p.boxes[spec.Name] = "running"
	return nil
}

func (p *Provider) set(name, state string) error {
	if _, ok := p.boxes[name]; !ok {
		return fmt.Errorf("no sandbox %s", name)
	}
	p.boxes[name] = state
	return nil
}

func (p *Provider) Start(name string) error { return p.set(name, "running") }
func (p *Provider) Stop(name string) error  { return p.set(name, "stopped") }

func (p *Provider) Delete(name string) error {
	if _, ok := p.boxes[name]; !ok {
		return fmt.Errorf("no sandbox %s", name)
	}
	delete(p.boxes, name)
	delete(p.bound, name)
	return nil
}

func (p *Provider) Exec(name, cmd string, in io.Reader) ([]byte, error) {
	return nil, fmt.Errorf("fake: exec not supported")
}

func (p *Provider) Upload(name, src, dst string) error { return nil }

func (p *Provider) SetEgress(name, rule string, e []core.Egress) error { return nil }

func (p *Provider) Bind(name, id string, c core.Credential) error {
	if _, ok := p.boxes[name]; !ok {
		return fmt.Errorf("no sandbox %s", name)
	}
	if p.bound[name] == nil {
		p.bound[name] = map[string]bool{}
	}
	p.bound[name][id] = true
	return nil
}

func (p *Provider) Unbind(name, id string) error {
	delete(p.bound[name], id)
	return nil
}
