package server

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"central-memory/internal/buildinfo"
	"central-memory/internal/store"
)

// registerRoutes wires every Phase 1.8 endpoint. Authenticated routes go
// through requireAuth; only /auth/login and /healthz are public.
func (s *Server) registerRoutes() {
	s.Mux.HandleFunc("POST /auth/login", s.handleLogin)
	s.Mux.HandleFunc("GET /healthz", s.handleHealth)

	s.Mux.HandleFunc("POST /projects/resolve", s.requireAuth(s.handleProjectResolve))
	s.Mux.HandleFunc("GET /projects", s.requireAuth(s.handleProjectList))
	s.Mux.HandleFunc("GET /projects/{id}/members", s.requireAuth(s.handleMemberList))
	s.Mux.HandleFunc("POST /projects/{id}/members", s.requireAuth(s.handleMemberGrant))
	s.Mux.HandleFunc("DELETE /projects/{id}/members", s.requireAuth(s.handleMemberRevoke))
	s.Mux.HandleFunc("POST /workspaces/register", s.requireAuth(s.handleWorkspaceRegister))
	s.Mux.HandleFunc("POST /workspaces/heartbeat", s.requireAuth(s.handleWorkspaceHeartbeat))
	s.Mux.HandleFunc("GET /workspaces/{projectId}/active", s.requireAuth(s.handleWorkspaceActive))
	s.registerLocalBridgeRoutes()

	s.Mux.HandleFunc("POST /memory", s.requireAuth(s.handleMemoryCreate))
	s.Mux.HandleFunc("POST /memory/extract", s.requireAuth(s.handleMemoryExtract))
	s.Mux.HandleFunc("POST /memory/harvest", s.requireAuth(s.handleMemoryHarvestEnqueue))
	s.Mux.HandleFunc("GET /memory/harvest", s.requireAuth(s.handleMemoryHarvestList))
	// Full job body: GET /memory/harvest?job_id=<uuid> (avoids ServeMux clash with /memory/{id}/…).
	s.Mux.HandleFunc("GET /memory/search", s.requireAuth(s.handleMemorySearch))

	s.Mux.HandleFunc("POST /episodes", s.requireAuth(s.handleEpisodeCreate))
	s.Mux.HandleFunc("GET /episodes/search", s.requireAuth(s.handleEpisodeSearch))

	// Issue #8: sessions, branches, confirmation flow, episode resolve.
	// Handlers live in routes_extra.go to avoid clashing with Phase 1.8 work.
	s.registerExtraRoutes()
	s.registerSteerRoutes()
	s.registerHandoffRoutes()
	s.registerAuthExtraRoutes()
	s.registerRBACRoutes()
	s.registerOrgRoutes()
	s.registerBillingRoutes()
	s.registerAdminRoutes()
	s.registerAgentV1Routes()
	s.registerTimelineRoutes()
	s.registerMemoryActionRoutes()
	s.registerBlobChunkRoutes()
	s.registerGuestOffboardRoutes()
	s.registerAgentSessionToolRoutes()
	s.registerProjectBriefRoutes()
	s.registerCodeLinkRoutes()
	s.registerMemoryGraphRoutes()
	s.registerCloudContractRoutes()
	s.registerSessionDeleteRoutes()
	s.registerSessionStateRoutes()
	s.registerChatStatusRoutes()
	s.registerOpsRoutes()
	s.registerDesktopExecutionRoutes()
	s.registerDiagnosticsRoutes()
	s.registerProjectTeamRoutes()
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"version": buildinfo.Version,
		"commit":  buildinfo.Commit,
		"app":     buildinfo.AppAPI,
	})
}

// --- project members (issue #149) ---

type memberRequest struct {
	UserID string `json:"user_id"`
}

// handleMemberList returns explicit grant user IDs with roles (creator is
// included as OWNER when RoleStore is available).
func (s *Server) handleMemberList(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if !s.authorizeProject(w, r, id) {
		return
	}
	members, err := s.Store.ListMembers(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not list members: "+err.Error())
		return
	}
	// Display labels ride with the ids (as on GET /orgs/{id}) so clients
	// never show a UUID; only project members can reach this endpoint.
	type memberRow struct {
		UserID string `json:"user_id"`
		Role   string `json:"role,omitempty"`
		Name   string `json:"name,omitempty"`
		Email  string `json:"email,omitempty"`
	}
	rows := make([]memberRow, 0, len(members)+1)
	seen := map[string]bool{}
	rs, hasRoles := s.roleStore()

	// Include project creator as OWNER when known.
	if proj, perr := s.Store.GetProject(r.Context(), id); perr == nil && proj != nil && proj.CreatedBy != "" {
		role := store.RoleOwner
		if hasRoles {
			if rname, rerr := rs.GetMemberRole(r.Context(), proj.CreatedBy, id); rerr == nil {
				role = rname
			}
		}
		rows = append(rows, memberRow{UserID: proj.CreatedBy, Role: role})
		seen[proj.CreatedBy] = true
	}

	for _, uid := range members {
		if seen[uid] {
			continue
		}
		row := memberRow{UserID: uid}
		if hasRoles {
			if rname, rerr := rs.GetMemberRole(r.Context(), uid, id); rerr == nil {
				row.Role = rname
			}
		}
		rows = append(rows, row)
		seen[uid] = true
	}
	if s.Accounts != nil {
		for i := range rows {
			account, err := s.Accounts.GetByID(r.Context(), rows[i].UserID)
			if err != nil || account == nil {
				continue
			}
			if label, ok := account.Settings["display_name"].(string); ok && strings.TrimSpace(label) != "" {
				rows[i].Name = strings.TrimSpace(label)
			} else {
				rows[i].Name = account.Username
			}
			rows[i].Email = account.Email
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": rows, "count": len(rows)})
}

// handleMemberRevoke removes a grant. Requires member:manage (issue #163).
// The creator cannot be revoked.
func (s *Server) handleMemberRevoke(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if !s.authorizePermission(w, r, id, store.PermMemberManage) {
		return
	}
	var req memberRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.UserID) == "" {
		writeError(w, http.StatusBadRequest, "user_id is required")
		return
	}
	userID := strings.TrimSpace(req.UserID)
	if err := s.Store.RevokeMember(r.Context(), id, userID); err != nil {
		if errors.Is(err, store.ErrConflict) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "could not revoke member: "+err.Error())
		return
	}
	s.recordAudit(r, store.AuditEvent{
		Action:       "member.removed",
		ResourceKind: "member",
		ResourceID:   userID,
		ProjectID:    id,
	})
	writeJSON(w, http.StatusOK, map[string]any{"project_id": id, "user_id": userID, "revoked": true})
}

// --- auth ---

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// clientIP extracts the login attempt source for rate limiting: the first
// X-Forwarded-For hop when behind the ALB, else the direct remote address.
func clientIP(r *http.Request) string {
	if fwd := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); fwd != "" {
		if i := strings.Index(fwd, ","); i >= 0 {
			return strings.TrimSpace(fwd[:i])
		}
		return fwd
	}
	host := r.RemoteAddr
	if h, _, err := net.SplitHostPort(host); err == nil {
		return h
	}
	return host
}

// handleLogin verifies username+password against the users table and mints
// a JWT (issue #133). Unknown users, unset passwords, and mismatches all
// 401 with the same message (no oracle for username enumeration). Without
// a configured Users source the endpoint fails closed with 503. Attempts
// are rate-limited per source IP. The username field also accepts email.
func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	login := strings.TrimSpace(req.Username)
	if login == "" || strings.TrimSpace(req.Password) == "" {
		writeError(w, http.StatusBadRequest, "username and password are required")
		return
	}
	if s.login == nil {
		s.login = newRateGate(1, 5)
	}
	if !s.login.allow("login:" + clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "too many login attempts")
		return
	}
	if s.Users == nil {
		writeError(w, http.StatusServiceUnavailable, "user authentication not configured")
		return
	}
	userID, hash, err := s.Users.GetPasswordHash(r.Context(), login)
	if err != nil {
		// Unknown user and lookup failure alike: 401, no enumeration.
		writeError(w, http.StatusUnauthorized, "invalid username or password")
		return
	}
	if strings.TrimSpace(hash) == "" {
		writeError(w, http.StatusUnauthorized, "invalid username or password")
		return
	}
	if !VerifyPassword(req.Password, hash) {
		writeError(w, http.StatusUnauthorized, "invalid username or password")
		return
	}
	// Prefer the canonical username for the display claim (email login).
	displayName := login
	if s.Accounts != nil {
		if u, uerr := s.Accounts.GetByID(r.Context(), userID); uerr == nil && u != nil && strings.TrimSpace(u.Username) != "" {
			displayName = u.Username
		}
	}
	// Canonical identity (issue #140): sub is the user UUID for Postgres
	// ownership columns; the username rides as the display claim.
	token, err := s.Auth.GenerateUser(userID, displayName, DefaultTokenTTL)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not issue token")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"token":    token,
		"username": displayName,
		"user_id":  userID,
	})
}

// --- projects ---

type projectResolveRequest struct {
	CanonicalURL string `json:"canonical_url"`
	RootCommit   string `json:"root_commit"`
	FolderName   string `json:"folder_name"`
	// MachineID + Path (optional) select the caller's sticky workspace
	// binding: a folder attached to a project stays on it.
	MachineID string `json:"machine_id,omitempty"`
	Path      string `json:"path,omitempty"`
}

// handleProjectResolve maps a folder identity to a project the caller can
// open, creating a personal project when nothing accessible matches. It
// never returns another account's project (store.ResolveProjectForUser).
func (s *Server) handleProjectResolve(w http.ResponseWriter, r *http.Request) {
	var req projectResolveRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.FolderName) == "" && strings.TrimSpace(req.CanonicalURL) == "" && strings.TrimSpace(req.RootCommit) == "" {
		writeError(w, http.StatusBadRequest, "at least one of canonical_url, root_commit, folder_name is required")
		return
	}
	subject := authSubject(r)
	ts, ok := s.projectTeams()
	if !ok {
		// Legacy store: resolve globally, but never hand back a project
		// the caller cannot open.
		p, err := s.Store.ResolveProject(r.Context(), req.CanonicalURL, req.RootCommit, req.FolderName)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not resolve project: "+err.Error())
			return
		}
		if strings.TrimSpace(p.CreatedBy) == "" {
			if claimed, cerr := s.Store.ClaimProject(r.Context(), p.ID, subject); cerr == nil && claimed {
				p.CreatedBy = subject
			}
		}
		if member, merr := s.Store.IsProjectMember(r.Context(), subject, p.ID); merr != nil || !member {
			writeErrorReason(w, http.StatusForbidden, reasonNotProjectMember, "This folder belongs to a project you don't have access to")
			return
		}
		writeJSON(w, http.StatusOK, p)
		return
	}
	p, err := ts.ResolveProjectForUser(r.Context(), store.ProjectResolveInput{
		UserID:       subject,
		CanonicalURL: req.CanonicalURL,
		RootCommit:   req.RootCommit,
		FolderName:   req.FolderName,
		MachineID:    req.MachineID,
		Path:         req.Path,
	})
	if err != nil {
		if strings.Contains(err.Error(), "invalid folder_name") {
			writeErrorReason(w, http.StatusBadRequest, reasonInvalidRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "could not resolve project: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.projectSummary(r.Context(), subject, p))
}

// handleProjectList lists the caller's projects. With a teams-capable store
// each row also carries org_name, my_role, member_count and the caller's
// workspaces (machine_id, path).
func (s *Server) handleProjectList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	items, err := s.Store.ListProjectsForUser(r.Context(), authSubject(r))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not list projects: "+err.Error())
		return
	}
	if items == nil {
		items = []*store.Project{}
	}
	if ts, ok := s.projectTeams(); ok {
		if sums, serr := ts.ProjectSummaries(r.Context(), authSubject(r), items); serr == nil {
			writeJSON(w, http.StatusOK, map[string]any{"items": sums, "count": len(sums)})
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items)})
}

// --- workspaces ---

func (s *Server) handleWorkspaceRegister(w http.ResponseWriter, r *http.Request) {
	var ws store.Workspace
	if !decodeJSON(w, r, &ws) {
		return
	}
	if strings.TrimSpace(ws.ProjectID) == "" {
		writeError(w, http.StatusBadRequest, "project_id is required")
		return
	}
	if strings.TrimSpace(ws.MachineID) == "" || strings.TrimSpace(ws.Path) == "" {
		writeError(w, http.StatusBadRequest, "machine_id and path are required")
		return
	}
	ws.ID = ""                 // server assigns the ID; client must not set it
	ws.UserID = authSubject(r) // attribution is the authenticated user (issue #141)
	// Server-managed fields are never accepted from JSON (issue #149):
	// designation only flows from the election path; liveness/timestamps
	// from the store. The stores also force these, belt and suspenders.
	ws.IsDesignatedProcessor = false
	ws.IsOnline = false
	ws.LastSeen = time.Time{}
	ws.CreatedAt = time.Time{}
	// Registration requires membership (issue #149): it bootstraps
	// nothing — the creator claims at resolve time, others need a grant.
	if !s.authorizeProject(w, r, ws.ProjectID) {
		return
	}
	if err := s.Store.RegisterWorkspace(r.Context(), &ws); err != nil {
		writeError(w, http.StatusInternalServerError, "could not register workspace: "+err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, &ws)
}

type heartbeatRequest struct {
	WorkspaceID string `json:"workspace_id"`
	Branch      string `json:"branch"`
	CommitSHA   string `json:"commit_sha"`
	IsDirty     bool   `json:"is_dirty"`
	// ProxyURL is an optional same-machine browser CORS bridge (may be
	// loopback). Relayed to the PWA via GET /workspaces/{id}/local so the
	// UI never hardcodes :7272.
	ProxyURL string `json:"proxy_url,omitempty"`
	// GitLog is a truncated recent `git log` for the local panel.
	GitLog string `json:"git_log,omitempty"`
}

func (s *Server) handleWorkspaceHeartbeat(w http.ResponseWriter, r *http.Request) {
	var req heartbeatRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.WorkspaceID) == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	// Ownership (issue #149): callers heartbeat only their own workspaces.
	ws, err := s.Store.GetWorkspace(r.Context(), strings.TrimSpace(req.WorkspaceID))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "workspace not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "could not load workspace: "+err.Error())
		return
	}
	if ws.UserID != authSubject(r) {
		writeError(w, http.StatusForbidden, "not your workspace")
		return
	}
	if err := s.Store.Heartbeat(r.Context(), req.WorkspaceID, req.Branch, req.CommitSHA, req.IsDirty); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "workspace not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "could not record heartbeat: "+err.Error())
		return
	}
	// Refresh in-memory view for the PWA local panel (daemon→server channel).
	ws.Branch = req.Branch
	ws.CommitSHA = req.CommitSHA
	ws.IsDirty = req.IsDirty
	ws.LastSeen = time.Now().UTC()
	ws.IsOnline = true
	snap := rememberLocalBridge(ws, req.ProxyURL, req.GitLog)
	s.publishWorkspaceLocal(ws.ProjectID, snap)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "workspace_id": req.WorkspaceID})
}

func (s *Server) handleWorkspaceActive(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("projectId")
	if !s.authorizeProject(w, r, projectID) {
		return
	}
	ws, err := s.Store.GetActiveWorkspace(r.Context(), projectID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "no active workspace for project")
			return
		}
		writeError(w, http.StatusInternalServerError, "could not fetch active workspace: "+err.Error())
		return
	}
	// Defense in depth: the store filters by the same 90s window, but re-check
	// here so a future store implementation cannot leak stale presences.
	if !WorkspaceIsOnline(ws, time.Now()) {
		writeError(w, http.StatusNotFound, "no active workspace for project")
		return
	}
	writeJSON(w, http.StatusOK, ws)
}

// --- memory ---

func (s *Server) handleMemoryCreate(w http.ResponseWriter, r *http.Request) {
	var item store.MemoryItem
	if !decodeJSON(w, r, &item) {
		return
	}
	if strings.TrimSpace(item.Key) == "" {
		writeError(w, http.StatusBadRequest, "key is required")
		return
	}
	// Length in runes, matching the store CHECK (length() counts UTF-8
	// characters) and ValidateMemoryContent — byte counts reject valid
	// multi-byte content and accept short-but-wide content (issue #153).
	if err := store.ValidateMemoryContent(strings.TrimSpace(item.Content)); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// Authorization precedes rate/quota spend (issue #134): non-members
	// must not consume buckets keyed by attacker-chosen project IDs.
	// memory:write is required for creates (issue #163).
	if !s.authorizePermission(w, r, item.ProjectID, store.PermMemoryWrite) {
		return
	}
	ownerType, ownerID := s.billingOwnerForProject(r.Context(), item.ProjectID)
	if !s.enforcePlanDimension(w, r, ownerType, ownerID, "memories") {
		return
	}
	if !s.eventAllowed("memory:" + strings.TrimSpace(item.ProjectID)) {
		writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
		return
	}
	if ok, reason := s.quotaAllowed(len(item.Content)); !ok {
		writeError(w, http.StatusTooManyRequests, "quota exceeded: "+reason)
		return
	}
	item.ID = "" // server assigns the ID
	// Lifecycle + attribution are server-derived (issue #89): clients must
	// not mint CONFIRMED rows or forge ownership. Status always starts
	// PROPOSED; the confirmer/writer is the authenticated subject; personal
	// rows are owned by the caller (ownerless personal rows leak globally).
	item.Status = "PROPOSED"
	item.ProposedBy = authSubject(r)
	if strings.ToLower(strings.TrimSpace(item.Level)) == "personal" {
		item.UserID = authSubject(r)
	}
	// Embed at write time when the client omitted a vector (issue #165).
	if len(item.Embedding) != store.EmbeddingDim {
		s.embedItem(r.Context(), &item)
	}
	if err := s.Store.CreateMemoryItem(r.Context(), &item); err != nil {
		writeError(w, http.StatusInternalServerError, "could not create memory item: "+err.Error())
		return
	}
	s.notifyProjectActivity(item.ProjectID, "MEMORY_PROPOSED", "/app/memory")
	s.publishMemoryLifecycle(&item, "MEMORY_PROPOSED", "proposed")
	writeJSON(w, http.StatusCreated, &item)
}

type memoryVectorSearcher interface {
	SearchMemoryVector(ctx context.Context, projectID string, queryVec []float32, limit int) ([]*store.MemoryItem, error)
}

type memoryVectorPager interface {
	SearchMemoryVectorPage(ctx context.Context, projectID string, queryVec []float32, limit, offset int, level string) ([]*store.MemoryItem, error)
}

var errMemoryVectorPagination = errors.New("vector pagination not supported by configured store")
var errMemoryVectorFiltering = errors.New("vector filtering not supported by configured store")

func (s *Server) searchMemoryVector(ctx context.Context, projectID string, queryVec []float32, limit, offset int, level string) ([]*store.MemoryItem, bool, error) {
	if pager, ok := s.Store.(memoryVectorPager); ok {
		items, err := pager.SearchMemoryVectorPage(ctx, projectID, queryVec, limit, offset, level)
		return items, true, err
	}
	if vs, ok := s.Store.(memoryVectorSearcher); ok {
		if offset != 0 {
			return nil, true, errMemoryVectorPagination
		}
		if level != "" {
			return nil, true, errMemoryVectorFiltering
		}
		items, err := vs.SearchMemoryVector(ctx, projectID, queryVec, limit)
		return items, true, err
	}
	return nil, false, nil
}

func writeMemoryVectorPage(w http.ResponseWriter, items []*store.MemoryItem, limit, offset int) {
	if items == nil {
		items = []*store.MemoryItem{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items, "count": len(items), "total": offset + len(items),
		"limit": limit, "offset": offset, "has_more": len(items) >= limit,
	})
}

func (s *Server) handleMemorySearch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	projectID := strings.TrimSpace(q.Get("project_id"))
	if !s.authorizeProject(w, r, projectID) {
		return
	}
	// NOTE(search): MemStore does keyword fallback only. The Postgres store
	// will run pgvector cosine search first and fall back to full-text; the
	// response shape {"items","count"} is kept stable for that swap.
	var tags []string
	if raw := q.Get("tags"); raw != "" {
		for _, t := range strings.Split(raw, ",") {
			if t = strings.TrimSpace(t); t != "" {
				tags = append(tags, t)
			}
		}
	}
	limit := clampSearchLimit(q.Get("limit"), w)
	if limit < 0 {
		return
	}
	offset := clampSearchOffset(q.Get("offset"), w)
	if offset < 0 {
		return
	}
	level := strings.ToLower(strings.TrimSpace(q.Get("level")))
	if level != "" && !store.IsValidMemoryLevel(level) {
		writeError(w, http.StatusBadRequest, "invalid level: want organization, project, personal, session, or ephemeral")
		return
	}
	// Use tracking (plan §1.7): only agent retrieval counts as use. The
	// desktop Memory page lists through this same route, and browsing must
	// not bump use_count (that would defeat archival of never-used rows), so
	// callers opt in with record_use=1 (mcp.HTTPStore does).
	recordUse := searchRecordsUse(q.Get("record_use"))
	viewerCtx := store.WithViewer(r.Context(), authSubject(r))
	// Vector path (issue #37): a caller-supplied ?embedding= vector routes
	// through pgvector cosine search when the configured store supports it
	// (PostgresStore.SearchMemoryVector). Text-only stores answer 400, never
	// silent text results. When both are present, embedding wins and ?q= is
	// ignored.
	if rawEmb := strings.TrimSpace(q.Get("embedding")); rawEmb != "" {
		vec, err := parseEmbeddingParam(rawEmb)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid embedding: "+err.Error())
			return
		}
		items, supported, err := s.searchMemoryVector(viewerCtx, projectID, vec, limit, offset, level)
		if !supported {
			writeError(w, http.StatusBadRequest, "vector search not supported by configured store")
			return
		}
		if errors.Is(err, errMemoryVectorPagination) {
			writeError(w, http.StatusBadRequest, "vector pagination not supported by configured store")
			return
		}
		if errors.Is(err, errMemoryVectorFiltering) {
			writeError(w, http.StatusBadRequest, "vector filtering not supported by configured store")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "vector search failed: "+err.Error())
			return
		}
		items = s.filterMemoriesByVisibility(r, items, authSubject(r))
		if recordUse {
			recordMemoryUse(r.Context(), s.Store, items)
		}
		writeMemoryVectorPage(w, items, limit, offset)
		return
	}
	// Text query → embed via configured provider, then vector search
	// (issue #165). Falls back to keyword SearchMemory when the store has
	// no vector path or vector ranking returns nothing.
	query := q.Get("q")
	if strings.TrimSpace(query) != "" {
		if search := s.modelVectorSearchPage(); search != nil {
			// A failing embedding model skips straight to keyword search
			// (embedQuery never substitutes a hash vector for a model), and
			// only rows embedded by the query's model are compared.
			if vec, ok := s.embedQuery(r.Context(), query); ok {
				if items, err := search(viewerCtx, projectID, vec, limit, offset, level); err == nil {
					items = s.filterMemoriesByVisibility(r, items, authSubject(r))
					vectorMode := len(items) > 0
					if !vectorMode && offset > 0 {
						// Keep the same search mode across pages. An empty vector
						// index uses keyword fallback on every page, whereas an
						// exhausted vector page must not switch to keyword ranking.
						first, firstErr := search(viewerCtx, projectID, vec, 1, 0, level)
						vectorMode = firstErr == nil && len(s.filterMemoriesByVisibility(r, first, authSubject(r))) > 0
					}
					if vectorMode {
						if recordUse {
							recordMemoryUse(r.Context(), s.Store, items)
						}
						writeMemoryVectorPage(w, items, limit, offset)
						return
					}
				}
			}
		}
	}
	var items []*store.MemoryItem
	total := 0
	if pager, ok := s.Store.(interface {
		SearchMemoryPage(ctx context.Context, projectID string, query string, tags []string, limit, offset int, level string) ([]*store.MemoryItem, int, error)
	}); ok {
		var err error
		items, total, err = pager.SearchMemoryPage(viewerCtx, projectID, query, tags, limit, offset, level)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "search failed: "+err.Error())
			return
		}
	} else {
		var err error
		items, err = s.Store.SearchMemory(viewerCtx, projectID, query, tags, limit)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "search failed: "+err.Error())
			return
		}
		if level != "" {
			filtered := make([]*store.MemoryItem, 0, len(items))
			for _, item := range items {
				if item != nil && strings.EqualFold(item.Level, level) {
					filtered = append(filtered, item)
				}
			}
			items = filtered
		}
		total = len(items)
	}
	if recordUse {
		recordMemoryUse(r.Context(), s.Store, items)
	}
	if items == nil {
		items = []*store.MemoryItem{}
	}
	response := map[string]any{
		"items":    items,
		"count":    len(items),
		"total":    total,
		"limit":    limit,
		"offset":   offset,
		"has_more": offset+len(items) < total,
	}
	if level != "" {
		response["level"] = level
	}
	writeJSON(w, http.StatusOK, response)
}

// --- episodes ---

func (s *Server) handleEpisodeCreate(w http.ResponseWriter, r *http.Request) {
	var ep store.Episode
	if !decodeJSON(w, r, &ep) {
		return
	}
	if strings.TrimSpace(ep.ProjectID) == "" {
		writeError(w, http.StatusBadRequest, "project_id is required")
		return
	}
	if strings.TrimSpace(ep.Title) == "" {
		writeError(w, http.StatusBadRequest, "title is required")
		return
	}
	if strings.TrimSpace(ep.EpisodeType) == "" {
		writeError(w, http.StatusBadRequest, "episode_type is required")
		return
	}
	// Authorization precedes rate/quota spend (issue #134).
	if !s.authorizeProject(w, r, ep.ProjectID) {
		return
	}
	if !s.eventAllowed("episodes:" + strings.TrimSpace(ep.ProjectID)) {
		writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
		return
	}
	if ok, reason := s.quotaAllowed(len(ep.Title) + len(ep.Trigger)); !ok {
		writeError(w, http.StatusTooManyRequests, "quota exceeded: "+reason)
		return
	}
	ep.ID = ""                    // server assigns the ID
	ep.CreatedBy = authSubject(r) // attribution is the authenticated user (issue #89)
	if err := s.Store.CreateEpisode(r.Context(), &ep); err != nil {
		writeError(w, http.StatusInternalServerError, "could not create episode: "+err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, &ep)
}

func (s *Server) handleEpisodeSearch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	projectID := strings.TrimSpace(q.Get("project_id"))
	if !s.authorizeProject(w, r, projectID) {
		return
	}
	limit := clampSearchLimit(q.Get("limit"), w)
	if limit < 0 {
		return
	}
	episodes, err := s.Store.SearchEpisodes(r.Context(), projectID, q.Get("error_pattern"), q.Get("q"), limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "search failed: "+err.Error())
		return
	}
	if episodes == nil {
		episodes = []*store.Episode{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": episodes, "count": len(episodes)})
}
