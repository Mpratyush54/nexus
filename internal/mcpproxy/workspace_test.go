package mcpproxy

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestDetectWorkspace(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "pkg")
	top := func(string) string { return filepath.ToSlash(root) }
	fp := func(dir string) (string, string) {
		if dir != root {
			t.Fatalf("fingerprint of %q, want repo root %q", dir, root)
		}
		return "git@github.com:acme/app.git", "abc123"
	}
	got := detectWorkspace(sub, top, fp)
	if got["X-Nexus-Workspace"] != root || got["X-Nexus-Git-Remote"] != "git@github.com:acme/app.git" || got["X-Nexus-Root-Commit"] != "abc123" {
		t.Fatalf("git repo headers = %v", got)
	}
	// Not a git repo: just the folder.
	plain := detectWorkspace(sub, func(string) string { return "" }, func(string) (string, string) { return "", "" })
	if len(plain) != 1 || plain["X-Nexus-Workspace"] != sub {
		t.Fatalf("plain folder headers = %v", plain)
	}
	if detectWorkspace("", top, fp) != nil {
		t.Fatal("empty dir should send nothing")
	}
}

// A pinned project (NEXUS_PROJECT) wins: no folder headers are sent.
func TestForwardSendsWorkspaceOnlyWithoutPinnedProject(t *testing.T) {
	var seen http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.Header.Clone()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	workspaceOnce.Do(func() {})
	workspaceHdrs = map[string]string{"X-Nexus-Workspace": "/src/app"}
	c := Config{BaseURL: srv.URL, Token: "t"}
	if _, err := c.Forward(t.Context(), []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if seen.Get("X-Nexus-Workspace") != "/src/app" {
		t.Fatalf("workspace header missing: %v", seen)
	}
	c.ProjectID = "p1"
	if _, err := c.Forward(t.Context(), []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if seen.Get("X-Nexus-Workspace") != "" || seen.Get("X-Nexus-Project") != "p1" {
		t.Fatalf("pinned project headers: %v", seen)
	}
}
