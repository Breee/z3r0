package core

import "io"

// SandboxProvider is the system the sandboxes run on.
type SandboxProvider interface {
	Name() string
	Check() []Check
	List() ([]Sandbox, error)
	Create(spec SandboxSpec) error
	Start(name string) error
	Stop(name string) error
	Delete(name string) error
	Exec(name string, cmd string, in io.Reader) ([]byte, error)
	Upload(name, src, dst string) error
	SetEgress(name, rule string, e []Egress) error // replaces the rule; nil removes it
	Bind(name string, id string, c Credential) error
	Unbind(name, id string) error
}

// ModelProvider gives a workspace its models.
type ModelProvider interface {
	Name() string
	Check() []Check
	Ensure(out io.Writer) error // start or reach it; idempotent
	Grant(ws string, models []string) (ModelAccess, error)
	Revoke(ws string) error
}

// ModelAccess is what a workspace got from its ModelProvider.
type ModelAccess struct {
	Credential Credential
	BaseURL    string // what the agent is pointed at
	API        string // "openai" | "anthropic"
	Models     []Model
	Egress     []Egress
	Warnings   []string // e.g. a provider that is not connected
}

// ToolProvider gives a workspace its tools. Grant makes the tool access of
// the workspace ready and returns the servers to write into the agent's
// config; Revoke takes it away. The tool credential never enters the sandbox.
type ToolProvider interface {
	Name() string
	Grant(ws string) (ToolAccess, error)
	Revoke(ws string) error
}

// ToolAccess is what a workspace got from its ToolProvider.
type ToolAccess struct {
	Servers []ToolServer
}

// InstructionsProvider resolves instruction references to files on the host.
type InstructionsProvider interface {
	Name() string
	Instructions(refs []string) ([]File, error)
}

// SkillProvider resolves skill references to directories with a SKILL.md.
type SkillProvider interface {
	Name() string
	Skills(refs []string) ([]Dir, error)
}
