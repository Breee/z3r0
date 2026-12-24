package zero

// The argv of every command the workspace screen runs in the background. The
// screen builds no argv itself: it asks these functions, so the way a command is
// spelled lives in one place (#190). Each returns the arguments after the binary.

// cmdWorkspaceNew creates workspace name with the given directories.
func cmdWorkspaceNew(name string, dirs []string) []string {
	return append([]string{"workspace", "new", name}, dirs...)
}

// cmdWorkspaceAdd adds directories to the existing workspace name.
func cmdWorkspaceAdd(name string, dirs []string) []string {
	return append([]string{"-w", name, "workspace", "add"}, dirs...)
}

// cmdWorkspaceDrop drops dir from workspace name; the files stay.
func cmdWorkspaceDrop(name, dir string) []string {
	return []string{"-w", name, "workspace", "drop", dir}
}

// cmdWorkspaceRename renames workspace from to to.
func cmdWorkspaceRename(from, to string) []string {
	return []string{"workspace", "rename", from, to}
}

// cmdWorkspaceRm removes workspace name, sandbox and files; the caller has asked.
func cmdWorkspaceRm(name string) []string {
	return []string{"-w", name, "rm", "-y"}
}

// cmdVSCode opens VS Code on the sandbox of workspace name.
func cmdVSCode(name string) []string {
	return []string{"-w", name, "vscode"}
}
