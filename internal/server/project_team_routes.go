// project_team_routes.go — create, attach and share projects (teams & projects).
//
// Routes (docs/teams-projects-api.md has the request/response shapes):
//
//	POST   /projects                       create a project (personal or in an org)
//	PATCH  /projects/{id}                  rename
//	DELETE /projects/{id}                  delete (project OWNER or org OWNER/ADMIN)
//	PUT    /projects/{id}/org              attach to an org / make personal again
//	GET    /projects/{id}/invites          pending project invites
//	DELETE /projects/{id}/invites/{inviteId}
//	POST   /invites/accept                 accept an org or project invite
//	PATCH  /orgs/{id}                      rename an org
//	DELETE /orgs/{id}                      delete an org (OWNER)
//	POST   /orgs/{id}/leave                leave an org
//
// POST /projects/resolve, GET /projects, POST /projects/{id}/members,
// POST /orgs/{id}/members and POST /orgs/{id}/projects are extended here too.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"central-memory/internal/store"
)

// Machine-readable error reasons for the teams & projects endpoints. They
// ride in error.reason next to the numeric code and the human message.
const (
	reasonNotProjectMember  = "not_project_member"
	reasonInsufficientRole  = "insufficient_role"
	reasonNotOrgMember      = "not_org_member"
	reasonProjectNotFound   = "project_not_found"
	reasonOrgNotFound       = "org_not_found"
	reasonInvalidRequest    = "invalid_request"
	reasonInviteNotFound    = "invite_not_found"
	reasonInviteRevoked     = "invite_revoked"
	reasonInviteExpired     = "invite_expired"
	reasonInviteUsed        = "invite_used"
	reasonInviteEmail       = "invite_email_mismatch"
	reasonLastOwner         = "last_owner"
	reasonUnsupported       = "unsupported"
	reasonDirectoryDown     = "account_lookup_unavailable"
	projectInviteTTL        = 14 * 24 * time.Hour
	inviteMailPath          = "/app/org?invite="
	projectInviteMailSubjet = "Nexus project invite"
)

// writeErrorReason writes the standard error envelope with a machine reason.
func writeErrorReason(w http.ResponseWriter, status int, reason, msg string) {
	var env errorEnvelope
	env.Error.Code = status
	env.Error.Reason = reason
	env.Error.Message = msg
	env.Error.RequestID = w.Header().Get(RequestIDHeader)
	if rec, ok := w.(*statusRecorder); ok {
		rec.errMsg = msg
	}
	writeJSON(w, status, env)
}

// UserDirectory finds accounts by email for "add by email" and invite checks.
// Production uses Accounts; SetUserDirectory overrides it (tests, hosts
// without the users table).
type UserDirectory interface {
	GetByEmail(ctx context.Context, email string) (*store.User, error)
	GetByID(ctx context.Context, id string) (*store.User, error)
}

// SetUserDirectory overrides Accounts for email lookups.
func (s *Server) SetUserDirectory(d UserDirectory) { s.userDir = d }

func (s *Server) directory() UserDirectory {
	if s.userDir != nil {
		return s.userDir
	}
	if s.Accounts != nil {
		return s.Accounts
	}
	return nil
}

func (s *Server) projectTeams() (store.ProjectTeamStore, bool) {
	ts, ok := s.Store.(store.ProjectTeamStore)
	return ts, ok
}

func (s *Server) requireProjectTeams(w http.ResponseWriter) (store.ProjectTeamStore, bool) {
	ts, ok := s.projectTeams()
	if !ok {
		writeErrorReason(w, http.StatusNotImplemented, reasonUnsupported, "projects are not supported by the configured store")
		return nil, false
	}
	return ts, true
}

func (s *Server) registerProjectTeamRoutes() {
	s.Mux.HandleFunc("POST /projects", s.requireAuth(s.handleProjectCreate))
	s.Mux.HandleFunc("PATCH /projects/{id}", s.requireAuth(s.handleProjectRename))
	s.Mux.HandleFunc("DELETE /projects/{id}", s.requireAuth(s.handleProjectDelete))
	s.Mux.HandleFunc("PUT /projects/{id}/org", s.requireAuth(s.handleProjectSetOrg))
	s.Mux.HandleFunc("GET /projects/{id}/invites", s.requireAuth(s.handleProjectInviteList))
	s.Mux.HandleFunc("DELETE /projects/{id}/invites/{inviteId}", s.requireAuth(s.handleProjectInviteRevoke))
	s.Mux.HandleFunc("POST /invites/accept", s.requireAuth(s.handleInviteAccept))
	s.Mux.HandleFunc("PATCH /orgs/{id}", s.requireAuth(s.handleOrgRename))
	s.Mux.HandleFunc("DELETE /orgs/{id}", s.requireAuth(s.handleOrgDelete))
	s.Mux.HandleFunc("POST /orgs/{id}/leave", s.requireAuth(s.handleOrgLeave))
}

// orgRoleOf is the caller's org role ("" when not a member or no org store).
func (s *Server) orgRoleOf(ctx context.Context, orgID, userID string) (string, error) {
	orgID = strings.TrimSpace(orgID)
	if orgID == "" {
		return "", nil
	}
	os, ok := s.orgStore()
	if !ok {
		return "", nil
	}
	role, err := os.GetOrgMemberRole(ctx, orgID, userID)
	if errors.Is(err, store.ErrNotFound) {
		return "", nil
	}
	return role, err
}

// effectiveRole is the caller's working role on the project ("" = none).
func (s *Server) effectiveRole(ctx context.Context, userID, projectID string) (string, error) {
	if ts, ok := s.projectTeams(); ok {
		return ts.EffectiveProjectRole(ctx, userID, projectID)
	}
	member, err := s.Store.IsProjectMember(ctx, userID, projectID)
	if err != nil || !member {
		return "", err
	}
	return store.RoleEditor, nil
}

// loadProjectForRole loads the project and requires the caller's effective
// role to be at least min. Non-members get 403 (no existence oracle).
func (s *Server) loadProjectForRole(w http.ResponseWriter, r *http.Request, projectID, min string) (*store.Project, string, bool) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		writeErrorReason(w, http.StatusBadRequest, reasonInvalidRequest, "project id is required")
		return nil, "", false
	}
	role, err := s.effectiveRole(r.Context(), authSubject(r), projectID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not check project access")
		return nil, "", false
	}
	if role == "" {
		writeErrorReason(w, http.StatusForbidden, reasonNotProjectMember, "You don't have access to this project")
		return nil, "", false
	}
	if !store.ProjectRoleAtLeast(role, min) {
		writeErrorReason(w, http.StatusForbidden, reasonInsufficientRole, "Only a project "+strings.ToLower(min)+" or above can do this")
		return nil, "", false
	}
	p, err := s.Store.GetProject(r.Context(), projectID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeErrorReason(w, http.StatusNotFound, reasonProjectNotFound, "Project not found")
			return nil, "", false
		}
		writeError(w, http.StatusInternalServerError, "could not load project")
		return nil, "", false
	}
	return p, role, true
}

// projectSummary decorates one project for the caller (falls back to a
// bare summary when the store cannot).
func (s *Server) projectSummary(ctx context.Context, userID string, p *store.Project) any {
	if ts, ok := s.projectTeams(); ok && p != nil {
		if sums, err := ts.ProjectSummaries(ctx, userID, []*store.Project{p}); err == nil && len(sums) == 1 {
			return sums[0]
		}
	}
	return p
}

// --- create / rename / delete ---

type projectCreateRequest struct {
	DisplayName string `json:"display_name"`
	OrgID       string `json:"org_id"`
}

func (s *Server) handleProjectCreate(w http.ResponseWriter, r *http.Request) {
	ts, ok := s.requireProjectTeams(w)
	if !ok {
		return
	}
	var req projectCreateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.DisplayName)
	if name == "" {
		writeErrorReason(w, http.StatusBadRequest, reasonInvalidRequest, "display_name is required")
		return
	}
	if len([]rune(name)) > 200 {
		writeErrorReason(w, http.StatusBadRequest, reasonInvalidRequest, "display_name is too long (200 characters max)")
		return
	}
	orgID := strings.TrimSpace(req.OrgID)
	subject := authSubject(r)
	if orgID != "" {
		role, err := s.orgRoleOf(r.Context(), orgID, subject)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not check org membership")
			return
		}
		if role == "" {
			writeErrorReason(w, http.StatusForbidden, reasonNotOrgMember, "You're not a member of this team")
			return
		}
		if !s.enforcePlanDimension(w, r, store.OwnerOrg, orgID, "projects") {
			return
		}
	}
	p, err := ts.CreateProject(r.Context(), store.ProjectCreateInput{DisplayName: name, OrgID: orgID, CreatedBy: subject})
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeErrorReason(w, http.StatusNotFound, reasonOrgNotFound, "Team not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "could not create project: "+err.Error())
		return
	}
	s.recordAudit(r, store.AuditEvent{TenantID: orgID, Action: "project.created", ResourceKind: "project", ResourceID: p.ID, ProjectID: p.ID})
	writeJSON(w, http.StatusCreated, s.projectSummary(r.Context(), subject, p))
}

type projectRenameRequest struct {
	DisplayName string `json:"display_name"`
}

func (s *Server) handleProjectRename(w http.ResponseWriter, r *http.Request) {
	ts, ok := s.requireProjectTeams(w)
	if !ok {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if _, _, ok := s.loadProjectForRole(w, r, id, store.RoleAdmin); !ok {
		return
	}
	var req projectRenameRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.DisplayName)
	if name == "" || len([]rune(name)) > 200 {
		writeErrorReason(w, http.StatusBadRequest, reasonInvalidRequest, "display_name must be 1-200 characters")
		return
	}
	p, err := ts.RenameProject(r.Context(), id, name)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeErrorReason(w, http.StatusNotFound, reasonProjectNotFound, "Project not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "could not rename project: "+err.Error())
		return
	}
	s.recordAudit(r, store.AuditEvent{Action: "project.renamed", ResourceKind: "project", ResourceID: id, ProjectID: id})
	writeJSON(w, http.StatusOK, s.projectSummary(r.Context(), authSubject(r), p))
}

// canDeleteOrDetach: the project's OWNER (creator) or an OWNER/ADMIN of the
// project's org.
func (s *Server) canDeleteOrDetach(ctx context.Context, userID string, p *store.Project) (bool, error) {
	if p.CreatedBy != "" && p.CreatedBy == userID {
		return true, nil
	}
	if rs, ok := s.roleStore(); ok {
		role, err := rs.GetMemberRole(ctx, userID, p.ID)
		if err != nil {
			return false, err
		}
		if role == store.RoleOwner {
			return true, nil
		}
	}
	orgRole, err := s.orgRoleOf(ctx, p.OrgID, userID)
	if err != nil {
		return false, err
	}
	return store.OrgManages(orgRole), nil
}

func (s *Server) handleProjectDelete(w http.ResponseWriter, r *http.Request) {
	ts, ok := s.requireProjectTeams(w)
	if !ok {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	p, _, ok := s.loadProjectForRole(w, r, id, store.RoleViewer)
	if !ok {
		return
	}
	allowed, err := s.canDeleteOrDetach(r.Context(), authSubject(r), p)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not check project role")
		return
	}
	if !allowed {
		writeErrorReason(w, http.StatusForbidden, reasonInsufficientRole, "Only the project owner or a team owner/admin can delete this project")
		return
	}
	if err := ts.DeleteProject(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeErrorReason(w, http.StatusNotFound, reasonProjectNotFound, "Project not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "could not delete project: "+err.Error())
		return
	}
	s.recordAudit(r, store.AuditEvent{TenantID: p.OrgID, Action: "project.deleted", ResourceKind: "project", ResourceID: id, ProjectID: id,
		Metadata: map[string]any{"name": firstNonEmpty(p.DisplayName, p.FolderName)}})
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "project_id": id})
}

// --- attach / detach ---

type projectSetOrgRequest struct {
	OrgID json.RawMessage `json:"org_id"`
}

func (s *Server) handleProjectSetOrg(w http.ResponseWriter, r *http.Request) {
	var req projectSetOrgRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	raw := strings.TrimSpace(string(req.OrgID))
	if raw == "" {
		writeErrorReason(w, http.StatusBadRequest, reasonInvalidRequest, `org_id is required (a team id, or null to make the project personal)`)
		return
	}
	orgID := ""
	if raw != "null" {
		if err := json.Unmarshal(req.OrgID, &orgID); err != nil || strings.TrimSpace(orgID) == "" {
			writeErrorReason(w, http.StatusBadRequest, reasonInvalidRequest, "org_id must be a team id string or null")
			return
		}
	}
	s.setProjectOrg(w, r, strings.TrimSpace(r.PathValue("id")), strings.TrimSpace(orgID), http.StatusOK)
}

// setProjectOrg attaches the project to orgID ("" = make personal) with the
// attach/detach rules, then writes the project summary.
func (s *Server) setProjectOrg(w http.ResponseWriter, r *http.Request, projectID, orgID string, okStatus int) {
	ts, ok := s.requireProjectTeams(w)
	if !ok {
		return
	}
	subject := authSubject(r)
	p, role, ok := s.loadProjectForRole(w, r, projectID, store.RoleViewer)
	if !ok {
		return
	}
	if orgID == "" {
		if p.OrgID == "" {
			writeJSON(w, okStatus, s.projectSummary(r.Context(), subject, p))
			return
		}
		allowed, err := s.canDeleteOrDetach(r.Context(), subject, p)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not check project role")
			return
		}
		if !allowed {
			writeErrorReason(w, http.StatusForbidden, reasonInsufficientRole, "Only the project owner or a team owner/admin can make this project personal")
			return
		}
	} else {
		if !store.ProjectRoleAtLeast(role, store.RoleAdmin) {
			writeErrorReason(w, http.StatusForbidden, reasonInsufficientRole, "Only a project owner or admin can move this project to a team")
			return
		}
		orgRole, err := s.orgRoleOf(r.Context(), orgID, subject)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not check org membership")
			return
		}
		if orgRole == "" {
			writeErrorReason(w, http.StatusForbidden, reasonNotOrgMember, "You're not a member of that team")
			return
		}
		if p.OrgID == orgID {
			writeJSON(w, okStatus, s.projectSummary(r.Context(), subject, p))
			return
		}
		if !s.enforcePlanDimension(w, r, store.OwnerOrg, orgID, "projects") {
			return
		}
	}
	updated, err := ts.SetProjectOrg(r.Context(), projectID, orgID, subject)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeErrorReason(w, http.StatusNotFound, reasonOrgNotFound, "Project or team not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "could not move project: "+err.Error())
		return
	}
	action := "project.attached"
	tenant := orgID
	if orgID == "" {
		action, tenant = "project.detached", p.OrgID
	}
	s.recordAudit(r, store.AuditEvent{TenantID: tenant, Action: action, ResourceKind: "project", ResourceID: projectID, ProjectID: projectID,
		Metadata: map[string]any{"from_org_id": p.OrgID, "to_org_id": orgID}})
	writeJSON(w, okStatus, s.projectSummary(r.Context(), subject, updated))
}

// --- project members by email, project invites ---

type projectMemberAddRequest struct {
	UserID string `json:"user_id"`
	Email  string `json:"email"`
	Role   string `json:"role"`
}

// handleMemberGrant adds a member by user_id or email; an email without an
// account becomes a project invite. Requires member:invite (issue #163).
func (s *Server) handleMemberGrant(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if !s.authorizePermission(w, r, id, store.PermMemberInvite) {
		return
	}
	var req projectMemberAddRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	userID := strings.TrimSpace(req.UserID)
	email := strings.TrimSpace(req.Email)
	if userID == "" && email == "" {
		writeErrorReason(w, http.StatusBadRequest, reasonInvalidRequest, "user_id or email is required")
		return
	}
	role := strings.ToUpper(strings.TrimSpace(req.Role))
	if role == store.RoleOwner {
		writeErrorReason(w, http.StatusBadRequest, reasonInvalidRequest, "OWNER is reserved for the project creator")
		return
	}
	if role == store.RoleAdmin {
		callerRole, err := s.effectiveRole(r.Context(), authSubject(r), id)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not check project role")
			return
		}
		if !store.ProjectRoleAtLeast(callerRole, store.RoleAdmin) {
			writeErrorReason(w, http.StatusForbidden, reasonInsufficientRole, "Only a project owner or admin can add admins")
			return
		}
	}
	if userID == "" {
		dir := s.directory()
		if dir == nil {
			writeErrorReason(w, http.StatusServiceUnavailable, reasonDirectoryDown, "Adding people by email is unavailable right now")
			return
		}
		u, err := dir.GetByEmail(r.Context(), email)
		switch {
		case err == nil && u != nil:
			userID = u.ID
		case err == nil || errors.Is(err, store.ErrNotFound):
			s.createProjectInvite(w, r, id, email, role)
			return
		default:
			writeError(w, http.StatusInternalServerError, "could not look up that email")
			return
		}
	}
	ownerType, ownerID := s.billingOwnerForProject(r.Context(), id)
	if !s.enforcePlanDimension(w, r, ownerType, ownerID, "members") {
		return
	}
	before := ""
	if rs, ok := s.roleStore(); ok {
		before, _ = rs.GetMemberRole(r.Context(), userID, id)
	}
	if err := s.Store.GrantMember(r.Context(), id, userID, authSubject(r)); err != nil {
		writeError(w, http.StatusInternalServerError, "could not grant member: "+err.Error())
		return
	}
	finalRole := firstNonEmpty(before, store.RoleEditor)
	if rs, ok := s.roleStore(); ok && role != "" && role != finalRole && before != store.RoleOwner {
		if err := rs.SetMemberRole(r.Context(), id, userID, role); err != nil {
			if isRoleInputError(err) || errors.Is(err, store.ErrNotFound) {
				writeErrorReason(w, http.StatusBadRequest, reasonInvalidRequest, err.Error())
				return
			}
			writeError(w, http.StatusInternalServerError, "could not set member role: "+err.Error())
			return
		}
		finalRole = role
	}
	s.recordAudit(r, store.AuditEvent{
		Action:       "member.invited",
		ResourceKind: "member",
		ResourceID:   userID,
		ProjectID:    id,
		Metadata:     map[string]any{"role": finalRole},
	})
	writeJSON(w, http.StatusCreated, map[string]any{
		"project_id": id, "user_id": userID, "role": finalRole, "added": true, "invited": false,
	})
}

func (s *Server) createProjectInvite(w http.ResponseWriter, r *http.Request, projectID, email, role string) {
	ts, ok := s.requireProjectTeams(w)
	if !ok {
		return
	}
	inv, err := ts.CreateProjectInvite(r.Context(), projectID, email, role, authSubject(r), time.Now().Add(projectInviteTTL))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeErrorReason(w, http.StatusNotFound, reasonProjectNotFound, "Project not found")
			return
		}
		writeErrorReason(w, http.StatusBadRequest, reasonInvalidRequest, strings.TrimPrefix(err.Error(), "store: "))
		return
	}
	emailSent := false
	if s.Mail != nil && s.Mail.Configured() {
		name := ""
		if p, perr := s.Store.GetProject(r.Context(), projectID); perr == nil && p != nil {
			name = firstNonEmpty(p.DisplayName, p.FolderName)
		}
		link := appPublicURL() + inviteMailPath + url.QueryEscape(inv.Token)
		body := "You have been invited to the Nexus project " + strings.TrimSpace(name) + ".\n\nOpen this link to join:\n" + link +
			"\n\nOr paste this code under \"Join with a code\" in Nexus:\n" + inv.Token + "\n"
		if err := s.Mail.Send(inv.Email, projectInviteMailSubjet, body); err != nil {
			s.Log.Printf("project invite mail: %v", err)
		} else {
			emailSent = true
		}
	}
	s.recordAudit(r, store.AuditEvent{
		Action: "member.invited", ResourceKind: "project_invite", ResourceID: inv.ID, ProjectID: projectID,
		Metadata: map[string]any{"email": inv.Email, "role": inv.Role, "email_sent": emailSent},
	})
	writeJSON(w, http.StatusCreated, map[string]any{"invited": true, "added": false, "email_sent": emailSent, "invite": inv})
}

func (s *Server) handleProjectInviteList(w http.ResponseWriter, r *http.Request) {
	ts, ok := s.requireProjectTeams(w)
	if !ok {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if !s.authorizePermission(w, r, id, store.PermMemberInvite) {
		return
	}
	items, err := ts.ListProjectInvites(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeErrorReason(w, http.StatusNotFound, reasonProjectNotFound, "Project not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "could not list invites: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items)})
}

func (s *Server) handleProjectInviteRevoke(w http.ResponseWriter, r *http.Request) {
	ts, ok := s.requireProjectTeams(w)
	if !ok {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if !s.authorizePermission(w, r, id, store.PermMemberInvite) {
		return
	}
	if err := ts.RevokeProjectInvite(r.Context(), id, strings.TrimSpace(r.PathValue("inviteId"))); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeErrorReason(w, http.StatusNotFound, reasonInviteNotFound, "Invite not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "could not revoke invite: "+err.Error())
		return
	}
	s.recordAudit(r, store.AuditEvent{Action: "member.invite_revoked", ResourceKind: "project_invite",
		ResourceID: r.PathValue("inviteId"), ProjectID: id})
	writeJSON(w, http.StatusOK, map[string]any{"revoked": true})
}

// --- unified invite accept ---

type inviteAcceptRequest struct {
	Token string `json:"token"`
}

// maskEmail shows enough of an address to recognise it: "p***@example.com".
func maskEmail(email string) string {
	at := strings.LastIndex(email, "@")
	if at <= 0 {
		return "another address"
	}
	return email[:1] + "***" + email[at:]
}

// handleInviteAccept accepts an org or project invite. POST
// /orgs/invites/accept is an alias. When the invite names an email, the
// caller's account email must match it (case-insensitive).
func (s *Server) handleInviteAccept(w http.ResponseWriter, r *http.Request) {
	ts, ok := s.projectTeams()
	if !ok {
		s.handleOrgInviteAccept(w, r)
		return
	}
	var req inviteAcceptRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	token := strings.TrimSpace(req.Token)
	if token == "" {
		writeErrorReason(w, http.StatusBadRequest, reasonInvalidRequest, "token is required")
		return
	}
	rec, err := ts.LookupInvite(r.Context(), token)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeErrorReason(w, http.StatusNotFound, reasonInviteNotFound, "This invite code isn't valid. Check it and try again.")
			return
		}
		writeError(w, http.StatusInternalServerError, "could not load invite")
		return
	}
	switch {
	case rec.RevokedAt != nil:
		writeErrorReason(w, http.StatusGone, reasonInviteRevoked, "This invite was withdrawn. Ask for a new one.")
		return
	case rec.AcceptedAt != nil:
		writeErrorReason(w, http.StatusConflict, reasonInviteUsed, "This invite has already been used.")
		return
	case !rec.ExpiresAt.IsZero() && time.Now().After(rec.ExpiresAt):
		writeErrorReason(w, http.StatusGone, reasonInviteExpired, "This invite has expired. Ask for a new one.")
		return
	}
	subject := authSubject(r)
	if want := strings.TrimSpace(rec.Email); want != "" {
		dir := s.directory()
		if dir == nil {
			writeErrorReason(w, http.StatusServiceUnavailable, reasonDirectoryDown, "Can't check your account email right now. Try again shortly.")
			return
		}
		u, uerr := dir.GetByID(r.Context(), subject)
		if uerr != nil && !errors.Is(uerr, store.ErrNotFound) {
			writeError(w, http.StatusInternalServerError, "could not load your account")
			return
		}
		if u == nil || !strings.EqualFold(strings.TrimSpace(u.Email), want) {
			writeErrorReason(w, http.StatusForbidden, reasonInviteEmail,
				"This invite was sent to "+maskEmail(want)+". Sign in with that email to accept it.")
			return
		}
	}
	switch rec.Kind {
	case store.InviteKindOrg:
		as, ok := s.orgAdminStore()
		if !ok {
			writeErrorReason(w, http.StatusNotImplemented, reasonUnsupported, "invites unavailable")
			return
		}
		member, err := as.AcceptOrgInvite(r.Context(), token, subject)
		if err != nil {
			s.writeAcceptError(w, err)
			return
		}
		orgName := ""
		if os, ok := s.orgStore(); ok {
			if o, oerr := os.GetOrganization(r.Context(), member.OrgID); oerr == nil && o != nil {
				orgName = o.Name
			}
		}
		s.recordAudit(r, store.AuditEvent{
			TenantID: member.OrgID, Action: "member.joined", ResourceKind: "member", ResourceID: member.UserID,
			Metadata: map[string]any{"role": member.Role},
		})
		writeJSON(w, http.StatusOK, map[string]any{
			"kind": store.InviteKindOrg, "org_id": member.OrgID, "org_name": orgName,
			"user_id": member.UserID, "role": member.Role, "granted_by": member.GrantedBy, "created_at": member.CreatedAt,
		})
	case store.InviteKindProject:
		role, err := ts.AcceptProjectInvite(r.Context(), token, subject)
		if err != nil {
			s.writeAcceptError(w, err)
			return
		}
		var summary any = map[string]any{"id": rec.ProjectID}
		name := ""
		if p, perr := s.Store.GetProject(r.Context(), rec.ProjectID); perr == nil && p != nil {
			summary = s.projectSummary(r.Context(), subject, p)
			name = firstNonEmpty(p.DisplayName, p.FolderName)
		}
		s.recordAudit(r, store.AuditEvent{Action: "member.joined", ResourceKind: "member", ResourceID: subject,
			ProjectID: rec.ProjectID, Metadata: map[string]any{"role": role}})
		writeJSON(w, http.StatusOK, map[string]any{
			"kind": store.InviteKindProject, "project_id": rec.ProjectID, "project_name": name,
			"user_id": subject, "role": role, "project": summary,
		})
	default:
		writeErrorReason(w, http.StatusNotFound, reasonInviteNotFound, "This invite code isn't valid.")
	}
}

func (s *Server) writeAcceptError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrInviteExpired):
		writeErrorReason(w, http.StatusGone, reasonInviteExpired, "This invite has expired. Ask for a new one.")
	case errors.Is(err, store.ErrNotFound):
		writeErrorReason(w, http.StatusNotFound, reasonInviteNotFound, "This invite code isn't valid.")
	case errors.Is(err, store.ErrConflict):
		writeErrorReason(w, http.StatusConflict, reasonInviteUsed, "This invite has already been used.")
	default:
		writeErrorReason(w, http.StatusBadRequest, reasonInvalidRequest, err.Error())
	}
}

// --- org rename / delete / leave ---

type orgRenameRequest struct {
	Name string `json:"name"`
}

func (s *Server) handleOrgRename(w http.ResponseWriter, r *http.Request) {
	os, ok := s.requireOrgStore(w)
	if !ok {
		return
	}
	ts, ok := s.requireProjectTeams(w)
	if !ok {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if !s.authorizeOrgAdmin(w, r, os, id) {
		return
	}
	var req orgRenameRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len([]rune(name)) > 200 {
		writeErrorReason(w, http.StatusBadRequest, reasonInvalidRequest, "name must be 1-200 characters")
		return
	}
	o, err := ts.RenameOrganization(r.Context(), id, name)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeErrorReason(w, http.StatusNotFound, reasonOrgNotFound, "Team not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "could not rename team: "+err.Error())
		return
	}
	s.recordAudit(r, store.AuditEvent{TenantID: id, Action: "org.renamed", ResourceKind: "org", ResourceID: id})
	writeJSON(w, http.StatusOK, o)
}

func (s *Server) handleOrgDelete(w http.ResponseWriter, r *http.Request) {
	os, ok := s.requireOrgStore(w)
	if !ok {
		return
	}
	ts, ok := s.requireProjectTeams(w)
	if !ok {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if !s.authorizeOrgMember(w, r, os, id) {
		return
	}
	role, err := os.GetOrgMemberRole(r.Context(), id, authSubject(r))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not check org role")
		return
	}
	if role != store.OrgRoleOwner {
		writeErrorReason(w, http.StatusForbidden, reasonInsufficientRole, "Only a team owner can delete the team")
		return
	}
	projects, _ := os.ListOrgProjects(r.Context(), id)
	if err := ts.DeleteOrganization(r.Context(), id, authSubject(r)); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeErrorReason(w, http.StatusNotFound, reasonOrgNotFound, "Team not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "could not delete team: "+err.Error())
		return
	}
	s.recordAudit(r, store.AuditEvent{TenantID: id, Action: "org.deleted", ResourceKind: "org", ResourceID: id,
		Metadata: map[string]any{"projects_made_personal": len(projects)}})
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "org_id": id, "projects_made_personal": len(projects)})
}

func (s *Server) handleOrgLeave(w http.ResponseWriter, r *http.Request) {
	os, ok := s.requireOrgStore(w)
	if !ok {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if !s.authorizeOrgMember(w, r, os, id) {
		return
	}
	subject := authSubject(r)
	if err := os.RemoveOrgMember(r.Context(), id, subject); err != nil {
		if errors.Is(err, store.ErrConflict) {
			writeErrorReason(w, http.StatusConflict, reasonLastOwner,
				"You're the last owner of this team. Make someone else an owner, or delete the team.")
			return
		}
		writeError(w, http.StatusInternalServerError, "could not leave team: "+err.Error())
		return
	}
	s.recordAudit(r, store.AuditEvent{TenantID: id, Action: "member.left", ResourceKind: "member", ResourceID: subject})
	writeJSON(w, http.StatusOK, map[string]any{"left": true, "org_id": id})
}
