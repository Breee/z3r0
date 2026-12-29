package zero

import ()

// The team-sourced keys that the policy did not gate before: a new provider
// sends its key to that provider's host, a backend change changes isolation,
// and a directory is read from the host. Each is a question (default No) or a
// refusal, before it takes effect (ADR 0096).
