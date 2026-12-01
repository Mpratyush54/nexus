package mcpproxy

// workspace.go — tell the server which folder the agent is working in.
//
// The proxy is started by the agent host inside the agent's working folder.
// Unless a project is pinned (NEXUS_PROJECT), each frame carries that
// folder's identity so the server can link the call to the folder's project
// — creating a personal project for a folder Nexus has not seen — instead of
// failing or writing into an unrelated project.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"central-memory/internal/hiddenproc"
	"central-memory/internal/project"
)

var (
	workspaceOnce sync.Once
	workspaceHdrs map[string]string
)

// workspaceHeaders is computed once per proxy process (its folder never
// changes). NEXUS_WORKSPACE overrides the working directory.
func workspaceHeaders() map[string]string {
	workspaceOnce.Do(func() {
		dir := strings.TrimSpace(os.Getenv("NEXUS_WORKSPACE"))
		if dir == "" {
			dir, _ = os.Getwd()
		}
		workspaceHdrs = detectWorkspace(dir, gitToplevel, project.Fingerprint)
	})
	return workspaceHdrs
}

// detectWorkspace returns X-Nexus-Workspace / -Git-Remote / -Root-Commit
// for dir (the repository root when dir is inside one).
func detectWorkspace(dir string, toplevel func(string) string, fingerprint func(string) (string, string)) map[string]string {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return nil
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	if top := strings.TrimSpace(toplevel(dir)); top != "" {
		dir = filepath.Clean(filepath.FromSlash(top))
	}
	out := map[string]string{"X-Nexus-Workspace": dir}
	origin, root := fingerprint(dir)
	if origin = strings.TrimSpace(origin); origin != "" {
		out["X-Nexus-Git-Remote"] = origin
	}
	if root = strings.TrimSpace(root); root != "" {
		out["X-Nexus-Root-Commit"] = root
	}
	return out
}

func gitToplevel(dir string) string {
	cmd := exec.Command("git", "-C", dir, "rev-parse", "--show-toplevel")
	hiddenproc.Configure(cmd)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
