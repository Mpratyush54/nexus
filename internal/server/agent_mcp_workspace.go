// agent_mcp_workspace.go — pick the project for an agent's MCP call from
// the folder the agent is working in.
//
// Agents (Codex, Claude Code, OpenCode, …) are connected once, user-wide,
// to POST /v1/agent/mcp with no project. In a folder Nexus had never seen,
// a tool call carried no project_id: with several projects the write failed
// (or the agent invented a project id and got an HTTP error), and with
// exactly one project the write silently landed in that unrelated project.
//
// The folder now travels with the call — from the stdio proxy as headers
// (X-Nexus-Workspace, X-Nexus-Git-Remote, X-Nexus-Root-Commit,
// X-Nexus-Machine), or from the agent as tool arguments (workspace_path,
// git_remote, root_commit) — and is resolved with the same scoped, sticky
// resolver as the desktop: the caller's own checkout of that folder, else
// an accessible project with the same remote/root commit, else a new
// personal project owned by the caller. Only tools/call resolves, so merely
// connecting from a folder never creates anything.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"central-memory/internal/store"
)

// mcpWorkspaceHint is the folder an MCP call came from.
type mcpWorkspaceHint struct {
	Path       string
	Remote     string
	RootCommit string
	Machine    string
}

func (h mcpWorkspaceHint) empty() bool {
	return h.Path == "" && h.Remote == "" && h.RootCommit == ""
}

// mcpWorkspaceHintFrom reads the proxy headers, then fills gaps from the
// tool arguments.
func mcpWorkspaceHintFrom(r *http.Request, args map[string]json.RawMessage) mcpWorkspaceHint {
	h := mcpWorkspaceHint{
		Path:       strings.TrimSpace(r.Header.Get("X-Nexus-Workspace")),
		Remote:     strings.TrimSpace(r.Header.Get("X-Nexus-Git-Remote")),
		RootCommit: strings.TrimSpace(r.Header.Get("X-Nexus-Root-Commit")),
		Machine:    strings.TrimSpace(r.Header.Get("X-Nexus-Machine")),
	}
	arg := func(key string) string {
		var v string
		if raw, ok := args[key]; ok {
			_ = json.Unmarshal(raw, &v)
		}
		return strings.TrimSpace(v)
	}
	if h.Path == "" {
		h.Path = arg("workspace_path")
	}
	if h.Remote == "" {
		h.Remote = arg("git_remote")
	}
	if h.RootCommit == "" {
		h.RootCommit = arg("root_commit")
	}
	return h
}

// homeLike matches drive roots and home folders, which are never projects.
var homeLike = regexp.MustCompile(`^(/|[a-z]:|/root|([a-z]:)?/(users|home)(/[^/]+)?)$`)

// errMCPWorkspace is a resolution failure worth showing the agent verbatim.
type errMCPWorkspace struct{ msg string }

func (e errMCPWorkspace) Error() string { return e.msg }

// resolveMCPWorkspace maps the hint to a project the caller can open,
// creating a personal project for a folder Nexus has not seen.
func (s *Server) resolveMCPWorkspace(ctx context.Context, userID string, h mcpWorkspaceHint) (*store.Project, error) {
	ts, ok := s.projectTeams()
	if !ok {
		return nil, errMCPWorkspace{"this Nexus server can't link folders to projects; pass project_id"}
	}
	norm := store.NormalizeWorkspacePath(h.Path)
	if h.Remote == "" && h.RootCommit == "" && (norm == "" || homeLike.MatchString(norm)) {
		return nil, errMCPWorkspace{"this looks like a home folder or drive root, not a project. Open your project folder, or pass project_id"}
	}
	folder := ""
	if norm != "" {
		folder = norm[strings.LastIndex(norm, "/")+1:]
		// Keep the folder's own spelling for the project name.
		raw := strings.TrimRight(strings.ReplaceAll(h.Path, `\`, "/"), "/")
		if i := strings.LastIndex(raw, "/"); i >= 0 && strings.EqualFold(raw[i+1:], folder) {
			folder = raw[i+1:]
		}
	}
	p, err := ts.ResolveProjectForUser(ctx, store.ProjectResolveInput{
		UserID: userID, CanonicalURL: h.Remote, RootCommit: h.RootCommit,
		FolderName: folder, MachineID: h.Machine, Path: h.Path,
	})
	if err != nil {
		if strings.Contains(err.Error(), "invalid folder_name") {
			return nil, errMCPWorkspace{"this folder can't be a project (" + folder + "). Open your project folder, or pass project_id"}
		}
		return nil, err
	}
	return p, nil
}

// writeMCPError answers a JSON-RPC request with an error result (HTTP 200),
// so agents show the message instead of a bare transport failure.
func writeMCPError(w http.ResponseWriter, id json.RawMessage, code int, msg string) {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"error":   map[string]any{"code": code, "message": msg},
	})
}

// rewriteMCPProjectArg replaces params.arguments.project_id in a tools/call
// frame (used when the agent passed an id it cannot use).
func rewriteMCPProjectArg(raw []byte, projectID string) []byte {
	var frame map[string]json.RawMessage
	if json.Unmarshal(raw, &frame) != nil {
		return raw
	}
	var params map[string]json.RawMessage
	if json.Unmarshal(frame["params"], &params) != nil {
		return raw
	}
	var args map[string]json.RawMessage
	if json.Unmarshal(params["arguments"], &args) != nil || args == nil {
		return raw
	}
	idJSON, _ := json.Marshal(projectID)
	args["project_id"] = idJSON
	params["arguments"], _ = json.Marshal(args)
	frame["params"], _ = json.Marshal(params)
	out, err := json.Marshal(frame)
	if err != nil {
		return raw
	}
	return out
}

// mcpProjectForCall decides the project for one MCP frame. It returns the
// (possibly rewritten) frame and false when it already answered.
func (s *Server) mcpProjectForCall(w http.ResponseWriter, r *http.Request, raw []byte) (string, []byte, bool) {
	var peek struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params struct {
			Arguments map[string]json.RawMessage `json:"arguments"`
		} `json:"params"`
	}
	_ = json.Unmarshal(raw, &peek)
	subject := authSubject(r)
	headerPID := strings.TrimSpace(r.Header.Get("X-Nexus-Project"))
	argPID := ""
	if v, ok := peek.Params.Arguments["project_id"]; ok {
		_ = json.Unmarshal(v, &argPID)
		argPID = strings.TrimSpace(argPID)
	}
	projectID := firstNonEmpty(headerPID, argPID)
	hint := mcpWorkspaceHintFrom(r, peek.Params.Arguments)
	isCall := peek.Method == "tools/call"

	// An id the agent made up (or one it may not use) is dropped in favour
	// of the folder it is working in, instead of failing the call.
	if isCall && headerPID == "" && argPID != "" && !hint.empty() {
		if ok, err := s.Store.IsProjectMember(r.Context(), subject, argPID); err != nil || !ok {
			projectID = ""
		}
	}
	if isCall && projectID == "" && !hint.empty() {
		p, err := s.resolveMCPWorkspace(r.Context(), subject, hint)
		if err != nil {
			var friendly errMCPWorkspace
			msg := "Nexus couldn't link this folder to a project right now. Try again, or pass project_id."
			if errors.As(err, &friendly) {
				msg = "Nexus couldn't link this folder to a project: " + friendly.msg + "."
			} else {
				s.Log.Printf("mcp workspace resolve: %v", err)
			}
			writeMCPError(w, peek.ID, -32603, msg)
			return "", nil, false
		}
		projectID = p.ID
		if argPID != "" {
			raw = rewriteMCPProjectArg(raw, projectID)
		}
	}
	return projectID, raw, true
}
