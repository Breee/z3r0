# zero API (draft)

Status: **draft design**. `openapi.yaml` describes the API a web UI and other
local services could use. No server implements it yet.

## Purpose

One machine-readable contract for workspaces, policy, sandboxes and health, so
that a web UI (and later other services) can be built without reading the Go
code. The names follow the CLI in `docs/content/docs/commands.md`.

## What is draft

Operations and schema fields without `x-draft` map to code that exists today.
Anything marked `x-draft: true` does not: `sandboxPause`, `sandboxResume`,
the `approve` flag on policy PUT, `Workspace.model`, `Sandbox.portForward`,
and the `tools` policy field (in the code, but its validation is still
being settled). Server URLs and the socket path are placeholders.

## Validate

```sh
pip install openapi-spec-validator
python3 -c "import yaml; from openapi_spec_validator import validate; validate(yaml.safe_load(open('docs/api/openapi.yaml'))); print('valid')"
```

Or, with Redocly CLI: `npx @redocly/cli lint docs/api/openapi.yaml`.

## How a web UI consumes it

1. Generate a typed client from `openapi.yaml` (for example `openapi-typescript`
   for types, or `openapi-generator-cli` for a full client).
2. Call the local API only from the host user's own browser session, on the
   local socket or `127.0.0.1` (see the trust boundary in `openapi.yaml`).
3. Show errors from the `Error` schema: branch on `code`, show `message`.
4. Treat `sandbox.status` `unknown` as "cannot tell", not as off.

Trust boundary and why there is no auth yet: ADR 0084.
