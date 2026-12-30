package core

// The host ports zero-cp binds for sandboxes, one listener each. This file is
// the one source of truth: zero (serve, gate, doctor), install (preflight) and
// uninstall read these; nothing else writes a port number.
//
//   - GatePort: the push gate and the forge paths (ADR 0030).
//   - MCPPort: the MCP relay, MCP paths only (ADR 0098, #468).
//   - LLMPort: the model relay, model paths only (ADR 0105). Its own port so the
//     model rule's credential binding never shares a host:port with the MCP rule,
//     which has none (OpenShell rejects the pair).
const (
	GatePort = 18095
	MCPPort  = 18097
	LLMPort  = 18098
)

// RelayPorts lists every port above, in the order preflight checks them.
var RelayPorts = []int{GatePort, MCPPort, LLMPort}
