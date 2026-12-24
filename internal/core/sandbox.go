package core

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
)

// RuntimeProvider adapts a Runtime to SandboxProvider. The existing runtimes
// (OpenShell gateways) keep their behaviour; only the calling shape changes.
type RuntimeProvider struct{ RT Runtime }

var _ SandboxProvider = RuntimeProvider{}

func (p RuntimeProvider) Name() string { return p.RT.Name() }

func (p RuntimeProvider) Check() []Check {
	if !p.RT.Reachable() {
		return []Check{{Name: "sandbox " + p.Name(), Problem: "not reachable"}}
	}
	return []Check{{Name: "sandbox " + p.Name()}}
}

func (p RuntimeProvider) List() ([]Sandbox, error) {
	names, err := p.RT.List()
	if err != nil {
		return nil, err
	}
	out := make([]Sandbox, 0, len(names))
	for _, n := range names {
		state := "running"
		if p.RT.Stopped(n) {
			state = "stopped"
		}
		out = append(out, Sandbox{Name: n, State: state})
	}
	return out, nil
}

// Create writes the policy to a temporary file, since a Runtime takes a path.
// Only the first mount is supported; more is an error, not a silent drop.
func (p RuntimeProvider) Create(spec SandboxSpec) error {
	if len(spec.Mounts) > 1 {
		return fmt.Errorf("%s: %d mounts; one is supported", p.Name(), len(spec.Mounts))
	}
	f, err := os.CreateTemp("", spec.Name+"-policy-*.yaml")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(spec.Policy); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	var src, dst string
	if len(spec.Mounts) == 1 {
		src, dst = spec.Mounts[0].Source, spec.Mounts[0].Target
	}
	return p.RT.Create(spec.Name, spec.Image, f.Name(), spec.Credentials, spec.Env, src, dst)
}

func (p RuntimeProvider) Start(name string) error  { return p.RT.Start(name) }
func (p RuntimeProvider) Stop(name string) error   { return p.RT.Stop(name) }
func (p RuntimeProvider) Delete(name string) error { return p.RT.Delete(name) }

// Exec runs cmd in the sandbox over the runtime's ssh config, with in as stdin.
func (p RuntimeProvider) Exec(name, cmd string, in io.Reader) ([]byte, error) {
	conf, err := p.RT.SSHConfig(name)
	if err != nil {
		return nil, err
	}
	f, err := os.CreateTemp("", name+"-ssh-*.conf")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	if _, err := f.WriteString(conf); err != nil {
		f.Close()
		return nil, err
	}
	f.Close()
	var out bytes.Buffer
	c := exec.Command("ssh", "-F", f.Name(), p.RT.HostAlias(name), cmd)
	c.Stdin, c.Stdout, c.Stderr = in, &out, &out
	err = c.Run()
	return out.Bytes(), err
}

func (p RuntimeProvider) Upload(name, src, dst string) error {
	return p.RT.Upload(name, src, dst)
}

// SetEgress replaces the rule named rule; nil removes it. The Runtime cannot
// enforce a path limit, so an egress with paths is refused rather than
// widened to every path.
func (p RuntimeProvider) SetEgress(name, rule string, e []Egress) error {
	if e == nil {
		return p.RT.SetRule(name, rule, nil)
	}
	for _, x := range e {
		if len(x.Paths) > 0 {
			return fmt.Errorf("%s: egress %s: paths are not supported", p.Name(), x.Host)
		}
		if x.Binary == "" {
			return fmt.Errorf("%s: egress %s: a binary is required", p.Name(), x.Host)
		}
		access := "read-only"
		if x.Write {
			access = "read-write"
		}
		if err := p.RT.AllowEgress(name, rule, x.Binary, access, []string{x.Host}); err != nil {
			return err
		}
	}
	return nil
}

// Bind registers c as credential type id, stores its secret and attaches it
// to the sandbox name. The type is named after the binding id.
func (p RuntimeProvider) Bind(name, id string, c Credential) error {
	t := CredentialType{ID: id, Name: id, Env: []string{c.Env}, Header: c.Header, Hosts: c.Hosts}
	if err := p.RT.ImportCredentialType(t); err != nil {
		return err
	}
	if err := p.RT.BindCredential(id, id, c.Env, c.Secret); err != nil {
		return err
	}
	return p.RT.AttachCredential(name, id)
}

func (p RuntimeProvider) Unbind(name, id string) error {
	p.RT.DetachCredential(name, id)
	p.RT.UnbindCredential(id)
	return nil
}
