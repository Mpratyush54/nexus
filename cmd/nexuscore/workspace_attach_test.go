//go:build nexuscorelib

package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"central-memory/internal/config"
	"central-memory/internal/daemon"
)

func TestAccessRetryDelayBacksOff(t *testing.T) {
	want := []time.Duration{time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 15 * time.Minute, 15 * time.Minute}
	for i, w := range want {
		if got := accessRetryDelay(i + 1); got != w {
			t.Fatalf("attempt %d: %v, want %v", i+1, got, w)
		}
	}
}

// A folder whose project the person can't use shows needs_access with the
// project's name; a linked folder shows its project and team.
func TestWorkspaceDetailsShowProjectAndNeedsAccess(t *testing.T) {
	t.Setenv("CENTRAL_MEMORY_CONFIG_DIR", t.TempDir())
	linked, denied := t.TempDir(), t.TempDir()
	if err := config.SetCaptureWorkspaces([]string{linked, denied}); err != nil {
		t.Fatal(err)
	}
	nxState.mu.Lock()
	nxState.captureGeneration++
	gen := nxState.captureGeneration
	nxState.captureConfig = &embeddedCaptureConfig{generation: gen, root: linked, roots: []string{linked, denied}}
	nxState.captureWorkProjects = map[string]string{}
	nxState.captureWorkErrors = map[string]string{}
	nxState.captureWorkLabels = nil
	nxState.captureWorkAccess = nil
	nxState.capturePaused = false
	nxState.mu.Unlock()
	t.Cleanup(func() {
		nxState.mu.Lock()
		nxState.captureConfig = nil
		nxState.mu.Unlock()
	})
	setCaptureLabel(gen, linked, workspaceProjectLabel{ID: "p1", Name: "Shared app", OrgName: "Acme"})
	setCaptureConnection(gen, linked, "", "p1")
	problem := workspaceAccessProblem{ProjectID: "p2", ProjectName: "Secret", Reason: "not_project_member", Message: accessMessage("Secret")}
	setCaptureAccess(gen, denied, &problem)
	setCaptureConnection(gen, denied, problem.Message, "")

	rows := map[string]map[string]any{}
	status := (embeddedCaptureController{}).Status().(map[string]any)
	for _, row := range status["workspace_details"].([]map[string]any) {
		rows[row["path"].(string)] = row
	}
	if r := rows[linked]; r["project_id"] != "p1" || r["project_name"] != "Shared app" || r["org_name"] != "Acme" {
		t.Fatalf("linked row = %v", r)
	}
	r := rows[denied]
	access, _ := r["access"].(map[string]any)
	if r["state"] != "needs_access" || access["project_name"] != "Secret" || !strings.Contains(r["error"].(string), "Secret") {
		t.Fatalf("denied row = %v", r)
	}
	// Access granted later: the next successful registration clears it.
	setCaptureAccess(gen, denied, nil)
	status = (embeddedCaptureController{}).Status().(map[string]any)
	for _, row := range status["workspace_details"].([]map[string]any) {
		if row["path"] == denied && row["state"] == "needs_access" {
			t.Fatal("needs_access not cleared")
		}
	}
}

func TestAttachWorkspaceRequiresMonitoredFolder(t *testing.T) {
	t.Setenv("CENTRAL_MEMORY_CONFIG_DIR", t.TempDir())
	if err := config.SaveFile(config.File{Token: "tok"}); err != nil {
		t.Fatal(err)
	}
	called := false
	prev := attachToProject
	attachToProject = func(context.Context, string, string, string, string, string) (*daemon.ResolvedProject, error) {
		called = true
		return &daemon.ResolvedProject{ID: "p"}, nil
	}
	t.Cleanup(func() { attachToProject = prev })
	_, err := (embeddedCaptureController{}).AttachWorkspace(context.Background(), t.TempDir(), "p", false)
	if err == nil || !strings.Contains(err.Error(), "isn't monitoring") || called {
		t.Fatalf("attach of an unmonitored folder = %v (called %v)", err, called)
	}
}
