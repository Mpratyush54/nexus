package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// mcpCall posts one tools/call and returns the decoded JSON-RPC envelope.
func mcpToolCall(t *testing.T, s *Server, token string, headers map[string]string, tool string, args map[string]any) (map[string]any, map[string]any) {
	t.Helper()
	rec := doJSONWithHeaders(t, s, http.MethodPost, "/v1/agent/mcp", token, headers, map[string]any{
		"jsonrpc": "2.0", "id": 7, "method": "tools/call",
		"params": map[string]any{"name": tool, "arguments": args},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("%s: HTTP %d %s", tool, rec.Code, rec.Body.String())
	}
	var rpc struct {
		Error  map[string]any `json:"error"`
		Result map[string]any `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &rpc); err != nil {
		t.Fatal(err)
	}
	return rpc.Result, rpc.Error
}

// mcpWrite writes one memory and returns the project it landed in.
func mcpWrite(t *testing.T, s *Server, token string, headers map[string]string, args map[string]any) string {
	t.Helper()
	full := map[string]any{"key": "decision/x", "content": "a decision long enough to be stored"}
	for k, v := range args {
		full[k] = v
	}
	res, rpcErr := mcpToolCall(t, s, token, headers, "memory_write", full)
	if rpcErr != nil {
		t.Fatalf("memory_write error: %v", rpcErr)
	}
	id, _ := res["id"].(string)
	item, err := s.Store.GetMemoryItem(t.Context(), id)
	if err != nil {
		t.Fatalf("written memory %q: %v", id, err)
	}
	return item.ProjectID
}

// Two existing projects and an agent in a folder Nexus has never seen: the
// call used to carry no project (or one the agent made up) and fail.
func newMCPFixture(t *testing.T) (*teamFixture, string, []string) {
	f := newTeamFixture(t)
	a := f.resolve("alice", map[string]any{"folder_name": "one"})
	b := f.resolve("alice", map[string]any{"folder_name": "two"})
	return f, f.tok("alice"), []string{a, b}
}

func TestMCPUnknownFolderGitWithRemote(t *testing.T) {
	f, tok, existing := newMCPFixture(t)
	hdr := map[string]string{"X-Nexus-Workspace": `C:\src\newapp`, "X-Nexus-Git-Remote": "git@github.com:acme/newapp.git", "X-Nexus-Root-Commit": "NEWROOT"}
	pid := mcpWrite(t, f.s, tok, hdr, nil)
	if pid == "" || pid == existing[0] || pid == existing[1] {
		t.Fatalf("write landed in %q", pid)
	}
	p, err := f.s.Store.GetProject(t.Context(), pid)
	if err != nil || p.FolderName != "newapp" || p.CreatedBy != "alice" || p.CanonicalURL != "github.com/acme/newapp" {
		t.Fatalf("new project = %+v %v", p, err)
	}
	// Reads in the same folder use the same project.
	if again := mcpWrite(t, f.s, tok, hdr, nil); again != pid {
		t.Fatalf("second call resolved %s, want %s", again, pid)
	}
	res, rpcErr := mcpToolCall(t, f.s, tok, hdr, "workspace_info", map[string]any{})
	if rpcErr != nil || res["project_id"] != pid {
		t.Fatalf("workspace_info = %v %v", res, rpcErr)
	}
	// A teammate on the same repo shares it once it is a team project.
	org := f.newOrg("alice", "Acme")
	f.call(http.MethodPut, "/projects/"+pid+"/org", "alice", map[string]any{"org_id": org}, http.StatusOK)
	f.call(http.MethodPost, "/orgs/"+org+"/members", "alice", map[string]any{"user_id": "bob", "role": "MEMBER"}, http.StatusCreated)
	bobHdr := map[string]string{"X-Nexus-Workspace": "/home/bob/code/newapp", "X-Nexus-Git-Remote": "https://github.com/acme/newapp"}
	if got := mcpWrite(t, f.s, f.tok("bob"), bobHdr, nil); got != pid {
		t.Fatalf("teammate wrote to %s, want %s", got, pid)
	}
	// A stranger with the same remote never lands in it.
	if got := mcpWrite(t, f.s, f.tok("mallory"), bobHdr, nil); got == pid {
		t.Fatal("stranger wrote into another account's project")
	}
}

func TestMCPUnknownFolderGitWithoutRemote(t *testing.T) {
	f, tok, existing := newMCPFixture(t)
	// A repo with commits but no remote: identity is the root commit.
	pid := mcpWrite(t, f.s, tok, map[string]string{"X-Nexus-Workspace": "/work/local-only", "X-Nexus-Root-Commit": "LOCALROOT"}, nil)
	if pid == existing[0] || pid == existing[1] {
		t.Fatalf("write landed in an unrelated project")
	}
	// The same repo cloned elsewhere (same root commit) resolves to it.
	if got := mcpWrite(t, f.s, tok, map[string]string{"X-Nexus-Workspace": "/elsewhere/copy", "X-Nexus-Root-Commit": "LOCALROOT"}, nil); got != pid {
		t.Fatalf("root-commit match = %s, want %s", got, pid)
	}
}

func TestMCPUnknownFolderNotGit(t *testing.T) {
	f, tok, existing := newMCPFixture(t)
	// No proxy: the agent passes its folder as a tool argument, plus a
	// project id it made up.
	pid := mcpWrite(t, f.s, tok, nil, map[string]any{"workspace_path": `D:\Notes\Scratch`, "project_id": "scratch"})
	if pid == "scratch" || pid == existing[0] || pid == existing[1] {
		t.Fatalf("write landed in %q", pid)
	}
	p, _ := f.s.Store.GetProject(t.Context(), pid)
	if p == nil || p.FolderName != "Scratch" {
		t.Fatalf("project = %+v", p)
	}
	// The folder later becomes a git repo with a remote: same project.
	if got := mcpWrite(t, f.s, tok, map[string]string{"X-Nexus-Workspace": "d:/notes/scratch", "X-Nexus-Git-Remote": "github.com/me/scratch"}, nil); got != pid {
		t.Fatalf("after git init resolved %s, want %s", got, pid)
	}
	// A folder the desktop already captures resolves to its project by path.
	f.call(http.MethodPost, "/workspaces/register", "alice", map[string]any{"project_id": existing[1], "machine_id": "m1", "path": `C:\Work\Two`}, http.StatusCreated)
	if got := mcpWrite(t, f.s, tok, nil, map[string]any{"workspace_path": "c:/work/two/"}); got != existing[1] {
		t.Fatalf("captured folder resolved %s, want %s", got, existing[1])
	}
}

func TestMCPWorkspaceErrorsAreToolErrors(t *testing.T) {
	f, tok, _ := newMCPFixture(t)
	// A home folder is never made into a project; the agent gets a clear
	// JSON-RPC error, not an HTTP failure.
	_, rpcErr := mcpToolCall(t, f.s, tok, nil, "memory_write", map[string]any{
		"key": "k", "content": "a decision long enough to be stored", "workspace_path": `C:\Users\alice`,
	})
	if rpcErr == nil || !strings.Contains(rpcErr["message"].(string), "home folder") {
		t.Fatalf("home folder error = %v", rpcErr)
	}
	// initialize / tools/list never create projects.
	before, _ := f.s.Store.ListProjectsForUser(t.Context(), "alice")
	rec := doJSONWithHeaders(t, f.s, http.MethodPost, "/v1/agent/mcp", tok, map[string]string{"X-Nexus-Workspace": "/src/brand-new"},
		map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "workspace_path") {
		t.Fatalf("tools/list: %d %s", rec.Code, rec.Body.String())
	}
	after, _ := f.s.Store.ListProjectsForUser(t.Context(), "alice")
	if len(after) != len(before) {
		t.Fatalf("tools/list created a project: %d -> %d", len(before), len(after))
	}
	// An explicit X-Nexus-Project header still wins over the folder.
	if got := mcpWrite(t, f.s, tok, map[string]string{"X-Nexus-Project": before[0].ID, "X-Nexus-Workspace": "/src/other"}, nil); got != before[0].ID {
		t.Fatalf("header project ignored: %s", got)
	}
}
