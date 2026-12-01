//go:build nexuscorelib

package main

// workspace_attach.go: workspaces.attach, linking a monitored folder to a
// project the person picked (docs/teams-projects-api.md).

import (
	"context"
	"errors"
	"fmt"
	"time"

	"central-memory/internal/config"
	"central-memory/internal/core"
	"central-memory/internal/daemon"
)

// attachToProject registers root against projectID on the server; the
// workspace row is the folder's sticky binding, so every later resolve of
// this folder returns that project. Replaced in tests.
var attachToProject = func(ctx context.Context, root, serverURL, token, userID, projectID string) (*daemon.ResolvedProject, error) {
	localToken, err := daemon.GenerateToken()
	if err != nil {
		return nil, err
	}
	d, err := daemon.NewDaemon(root, localToken)
	if err != nil {
		return nil, err
	}
	d.ServerURL, d.ServerToken, d.UserID = serverURL, token, userID
	return d.AttachToProject(ctx, serverURL, projectID)
}

// AttachWorkspace links a monitored folder to projectID, restarts capture so
// the folder uploads there, and returns the folder's workspace detail row.
// With add, a folder that isn't monitored yet is linked first and then added
// to the monitored list: capture's first registration then finds the sticky
// binding instead of resolving the folder to a new project of its own.
func (embeddedCaptureController) AttachWorkspace(ctx context.Context, path, projectID string, add bool) (any, error) {
	saved, err := config.LoadFile()
	if err != nil {
		return nil, err
	}
	root := ""
	for _, candidate := range saved.CaptureWorkspaces {
		if samePath(candidate, path) {
			root = candidate
			break
		}
	}
	workspaces := saved.CaptureWorkspaces
	if root == "" {
		if !add {
			return nil, fmt.Errorf("Nexus isn't monitoring %s yet. Add the folder first, then link it to a project", path)
		}
		roots, err := validateCaptureRoots([]string{path}, true)
		if err != nil {
			return nil, err
		}
		root = roots[0]
		workspaces = append(append([]string{}, saved.CaptureWorkspaces...), root)
	}
	nxState.mu.Lock()
	var serverURL, token, userID string
	if cfg := nxState.captureConfig; cfg != nil {
		serverURL, token, userID = cfg.serverURL, cfg.serverToken, cfg.userID
	}
	if cloud, ok := nxState.deps.Cloud.(*core.HTTPCloud); ok {
		serverURL, token = cloud.BaseURL, cloud.Token
	}
	paused := nxState.capturePaused
	nxState.mu.Unlock()
	if serverURL == "" {
		serverURL = config.ResolveServerURL("https://api-nexus.pratyushes.dev")
	}
	if token == "" {
		token = embeddedServerToken("")
	}
	if userID == "" {
		userID = config.ResolveUserID()
	}
	if token == "" {
		return nil, errors.New("sign in to link folders to projects")
	}
	attachCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	project, err := attachToProject(attachCtx, root, serverURL, token, userID, projectID)
	if err != nil {
		if daemon.IsAccessDenied(err) {
			return nil, errors.New("you don't have access to that project. Ask its owner to add you first")
		}
		return nil, err
	}
	// Restart capture: the folder's runtime re-registers and now resolves
	// to the attached project (sticky binding). Pause state is kept.
	if _, err := (embeddedCaptureController{}).ConfigureWorkspaces(workspaces); err != nil {
		return nil, err
	}
	if paused {
		_ = (embeddedCaptureController{}).Pause()
	}
	nxState.mu.Lock()
	generation := uint64(0)
	if nxState.captureConfig != nil {
		generation = nxState.captureConfig.generation
		if nxState.captureWorkProjects != nil {
			nxState.captureWorkProjects[root] = project.ID
		}
	}
	nxState.mu.Unlock()
	setCaptureLabel(generation, root, workspaceProjectLabel{ID: project.ID, Name: project.Name(), OrgName: project.OrgName})
	return workspaceDetail(root), nil
}

// workspaceDetail is root's row from capture status workspace_details.
func workspaceDetail(root string) map[string]any {
	status, _ := (embeddedCaptureController{}).Status().(map[string]any)
	details, _ := status["workspace_details"].([]map[string]any)
	for _, row := range details {
		if p, _ := row["path"].(string); samePath(p, root) {
			return row
		}
	}
	return map[string]any{"path": root}
}
