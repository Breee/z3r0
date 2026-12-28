package core

// ForgeHost is the forge interface in use until the parts move to Forge.
// It is a git hosting strategy (D20). zero owns the lifecycle — profile
// import, OpenShell provider, sandbox remote, state — and a Forge only knows
// its host and how to mint and revoke a project-scoped token. Add a forge by
// implementing this interface and registering it in forges.
type ForgeHost interface {
	// Name is the short id used for the profile (zero-<name>), provider
	// (<sandbox>-<name>) and state.
	Name() string
	// Host is the https host the token is valid for, e.g. gitlab.com.
	Host() string
	// ToolURL is the forge's tool server the model proxy reaches.
	ToolURL() string
	// CredentialType describes the sandbox credential that carries the token.
	CredentialType() CredentialType
	// Egress is what the sandbox may reach on the forge host for the
	// projects at paths; anything not allowed is refused.
	Egress(paths []string) (allow, deny []EgressRule, err error)
	// LoggedIn is nil when the host session can mint tokens; the error says
	// how to log in.
	LoggedIn() error
	// TokenEnv is the env var the sandbox sees the placeholder in.
	TokenEnv() string
	// GitUser is the https username git sends with the token.
	GitUser() string
	// Permissions maps policy capabilities and MCP tools to token
	// permissions; an unknown capability or tool is an error.
	Permissions(caps, tools []string) ([]string, error)
	// Mint creates a short-lived token scoped to paths; id is used to revoke.
	Mint(label string, paths []string, perms []string) (token, id string, err error)
	// Revoke revokes token id only if it is the signed-in user's own and is
	// named exactly name; an expired, revoked or invisible token is not an
	// error, another owner or name is (ADR 0075).
	Revoke(id, name string) error
	// Tokens lists the signed-in user's own active tokens, never another
	// user's, even when the user is an administrator (#231).
	Tokens() ([]Token, error)
	// AdminRights reports whether the host login could reach other users'
	// tokens right now; zero then warns with AdminWarning (ADR 0076).
	AdminRights() (bool, error)
	AdminWarning() string
	// Env is extra non-secret sandbox env the forge's tools need.
	Env() []string
	// DefinitionChanged names a pipeline definition file that commit sha
	// changes against the default branch of the project at path, or "".
	// token is the sandbox's token. An error means: not known.
	DefinitionChanged(token, path, sha string) (file string, err error)
	// Guardrails lists missing DevOps protections on the project (ADR 0024):
	// default branch push-protected, merge only with green pipeline.
	Guardrails(path string) (missing []string, err error)
}

// CapMRCreate is not in the default set. It lets a push open a merge request of
// the workspace: the agent asks with a push option, the gate opens it with its
// own token; no token of the agent can create one (#189). Without CapCIRun the
// title gets [skip ci].
const CapMRCreate = "gitlab.mr.create"

// CapCIRun lets pipelines start on the agent's pushes. Without it (default)
// the push gate adds ci.skip and a human starts the pipeline (ADR 0035).
const CapCIRun = "ci.run"
