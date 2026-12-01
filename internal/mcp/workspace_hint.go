package mcp

// workspace_hint.go — let agents say which folder they are working in.
//
// A user-wide MCP connection has no project. When a call names no
// project_id, the cloud server links the call to the agent's folder
// (server/agent_mcp_workspace.go): the stdio proxy sends it as headers, and
// agents connected over HTTP can pass these optional arguments.

// WorkspaceHintArgs are the optional folder arguments on project tools.
var WorkspaceHintArgs = map[string]any{
	"workspace_path": map[string]any{
		"type":        "string",
		"description": "Absolute path of the folder you are working in. When project_id is not given, Nexus uses the project for this folder (and creates one for a new folder).",
	},
	"git_remote": map[string]any{
		"type":        "string",
		"description": "Optional: output of `git remote get-url origin` in that folder, so teammates' checkouts land in the same project.",
	},
	"root_commit": map[string]any{
		"type":        "string",
		"description": "Optional: output of `git rev-list --max-parents=0 HEAD` (first line) in that folder.",
	},
}

// withWorkspaceHints adds WorkspaceHintArgs to every tool that takes
// project_id.
func withWorkspaceHints(tools []Tool) []Tool {
	for _, t := range tools {
		props, _ := t.InputSchema["properties"].(map[string]any)
		if props == nil {
			continue
		}
		if _, ok := props["project_id"]; !ok {
			continue
		}
		for k, v := range WorkspaceHintArgs {
			if _, exists := props[k]; !exists {
				props[k] = v
			}
		}
	}
	return tools
}
