// org_routes.go — organization CRUD + membership + org projects (issue #168).
//
// Routes:
//
//	POST/GET /orgs
//	GET      /orgs/{id}
//	POST     /orgs/{id}/members
//	PUT      /orgs/{id}/members/{userId}/role
//	DELETE   /orgs/{id}/members/{userId}
//	POST     /orgs/{id}/projects   (create, or attach with {project_id})
//
// Store methods live on both MemStore and PostgresStore; the orgStore seam
// keeps the core Store interface unchanged (same pattern as memoryEditStore).
package server

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"central-memory/internal/store"
)

// orgStore is the Phase 8 organizations surface (issue #168).
type orgStore interface {
	CreateOrganization(ctx context.Context, name, slug, createdBy string) (*store.Organization, error)
	ListOrganizations(ctx context.Context, userID string) ([]*store.Organization, error)
	GetOrganization(ctx context.Context, id string) (*store.Organization, error)
	IsOrgMember(ctx context.Context, userID, orgID string) (bool, error)
	GetOrgMemberRole(ctx context.Context, orgID, userID string) (string, error)
	ListOrgMembers(ctx context.Context, orgID string) ([]*store.OrganizationMember, error)
	ListOrgProjects(ctx context.Context, orgID string) ([]*store.Project, error)
	AddOrgMember(ctx context.Context, orgID, userID, role, grantedBy string) (*store.OrganizationMember, error)
	SetOrgMemberRole(ctx context.Context, orgID, userID, role string) (*store.OrganizationMember, error)
	RemoveOrgMember(ctx context.Context, orgID, userID string) error
	CreateOrgProject(ctx context.Context, orgID, folderName, displayName, canonicalURL, rootCommit, createdBy string) (*store.Project, error)
}

func (s *Server) orgStore() (orgStore, bool) {
	os, ok := s.Store.(orgStore)
	return os, ok
}

func (s *Server) registerOrgRoutes() {
	s.Mux.HandleFunc("POST /orgs", s.requireAuth(s.handleOrgCreate))
	s.Mux.HandleFunc("GET /orgs", s.requireAuth(s.handleOrgList))
	s.Mux.HandleFunc("GET /orgs/{id}", s.requireAuth(s.handleOrgGet))
	s.Mux.HandleFunc("POST /orgs/{id}/members", s.requireAuth(s.handleOrgMemberAdd))
	s.Mux.HandleFunc("PUT /orgs/{id}/members/{userId}/role", s.requireAuth(s.handleOrgMemberSetRole))
	s.Mux.HandleFunc("DELETE /orgs/{id}/members/{userId}", s.requireAuth(s.handleOrgMemberRemove))
	s.Mux.HandleFunc("POST /orgs/{id}/projects", s.requireAuth(s.handleOrgProjectCreate))
	s.registerOrgAdminRoutes()
}

type orgCreateRequest struct {
	Name string `json:"name"`
	Slug string `json:"slug"`
}

type orgMemberAddRequest struct {
	UserID string `json:"user_id"`
	Email  string `json:"email"`
	Role   string `json:"role"`
}

type orgMemberRoleRequest struct {
	Role string `json:"role"`
}

type orgProjectCreateRequest struct {
	// ProjectID attaches an existing project instead of creating one.
	ProjectID    string `json:"project_id"`
	FolderName   string `json:"folder_name"`
	DisplayName  string `json:"display_name"`
	CanonicalURL string `json:"canonical_url"`
	RootCommit   string `json:"root_commit"`
}

func (s *Server) requireOrgStore(w http.ResponseWriter) (orgStore, bool) {
	os, ok := s.orgStore()
	if !ok {
		writeError(w, http.StatusNotImplemented, "organizations not supported by configured store")
		return nil, false
	}
	return os, true
}

// authorizeOrgMember requires org membership (any role).
func (s *Server) authorizeOrgMember(w http.ResponseWriter, r *http.Request, os orgStore, orgID string) bool {
	orgID = strings.TrimSpace(orgID)
	if orgID == "" {
		writeError(w, http.StatusBadRequest, "org id is required")
		return false
	}
	ok, err := os.IsOrgMember(r.Context(), authSubject(r), orgID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not check org membership")
		return false
	}
	if !ok {
		writeError(w, http.StatusForbidden, "not a member of this organization")
		return false
	}
	return true
}

// authorizeOrgAdmin requires ADMIN role on the org.
func (s *Server) authorizeOrgAdmin(w http.ResponseWriter, r *http.Request, os orgStore, orgID string) bool {
	if !s.authorizeOrgMember(w, r, os, orgID) {
		return false
	}
	role, err := os.GetOrgMemberRole(r.Context(), orgID, authSubject(r))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusForbidden, "not a member of this organization")
			return false
		}
		writeError(w, http.StatusInternalServerError, "could not check org role")
		return false
	}
	if !store.OrgManages(role) {
		writeError(w, http.StatusForbidden, "org admin role required")
		return false
	}
	return true
}

func (s *Server) handleOrgCreate(w http.ResponseWriter, r *http.Request) {
	os, ok := s.requireOrgStore(w)
	if !ok {
		return
	}
	var req orgCreateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	if !s.enforcePlanDimension(w, r, store.OwnerUser, authSubject(r), "orgs") {
		return
	}
	o, err := os.CreateOrganization(r.Context(), req.Name, req.Slug, authSubject(r))
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "could not create organization: "+err.Error())
		return
	}
	if bs, ok := s.billingStore(); ok {
		_, _ = bs.EnsureSubscription(r.Context(), store.OwnerOrg, o.ID)
	}
	writeJSON(w, http.StatusCreated, o)
}

func (s *Server) handleOrgList(w http.ResponseWriter, r *http.Request) {
	os, ok := s.requireOrgStore(w)
	if !ok {
		return
	}
	items, err := os.ListOrganizations(r.Context(), authSubject(r))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not list organizations: "+err.Error())
		return
	}
	if items == nil {
		items = []*store.Organization{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items)})
}

func (s *Server) handleOrgGet(w http.ResponseWriter, r *http.Request) {
	os, ok := s.requireOrgStore(w)
	if !ok {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if !s.authorizeOrgMember(w, r, os, id) {
		return
	}
	o, err := os.GetOrganization(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "organization not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "could not load organization: "+err.Error())
		return
	}
	members, err := os.ListOrgMembers(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not list members: "+err.Error())
		return
	}
	projects, err := os.ListOrgProjects(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not list projects: "+err.Error())
		return
	}
	if members == nil {
		members = []*store.OrganizationMember{}
	}
	if projects == nil {
		projects = []*store.Project{}
	}
	// Only organization members can reach this endpoint. Return display labels
	// alongside stable IDs so native clients never need to ask users for UUIDs.
	type namedMember struct {
		*store.OrganizationMember
		Name string `json:"name"`
	}
	named := make([]namedMember, 0, len(members))
	for _, member := range members {
		name := member.UserID
		if s.Accounts != nil {
			if account, err := s.Accounts.GetByID(r.Context(), member.UserID); err == nil && account != nil {
				if label, ok := account.Settings["display_name"].(string); ok && strings.TrimSpace(label) != "" {
					name = strings.TrimSpace(label)
				} else if account.Username != "" {
					name = account.Username
				}
			}
		}
		named = append(named, namedMember{member, name})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"organization": o,
		"members":      named,
		"projects":     projects,
	})
}

func (s *Server) handleOrgMemberAdd(w http.ResponseWriter, r *http.Request) {
	os, ok := s.requireOrgStore(w)
	if !ok {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if !s.authorizeOrgAdmin(w, r, os, id) {
		return
	}
	var req orgMemberAddRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	userID := strings.TrimSpace(req.UserID)
	email := strings.TrimSpace(req.Email)
	if userID == "" && email == "" {
		writeErrorReason(w, http.StatusBadRequest, reasonInvalidRequest, "user_id or email is required")
		return
	}
	if !s.ownerMayChangeRole(w, r, os, id, "", req.Role, false) {
		return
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
			// No account yet: invite them; they join when they accept.
			as, ok := s.orgAdminStore()
			if !ok {
				writeErrorReason(w, http.StatusNotImplemented, reasonUnsupported, "invites unavailable")
				return
			}
			inv, ierr := as.CreateOrgInvite(r.Context(), id, email, req.Role, authSubject(r), time.Now().Add(14*24*time.Hour))
			if ierr != nil {
				if errors.Is(ierr, store.ErrNotFound) {
					writeErrorReason(w, http.StatusNotFound, reasonOrgNotFound, "Team not found")
					return
				}
				writeErrorReason(w, http.StatusBadRequest, reasonInvalidRequest, strings.TrimPrefix(ierr.Error(), "store: "))
				return
			}
			sent := s.deliverOrgInvite(r, id, inv)
			writeJSON(w, http.StatusCreated, map[string]any{"invited": true, "added": false, "email_sent": sent, "invite": inv})
			return
		default:
			writeError(w, http.StatusInternalServerError, "could not look up that email")
			return
		}
	}
	if !s.enforcePlanDimension(w, r, store.OwnerOrg, id, "members") {
		return
	}
	m, err := os.AddOrgMember(r.Context(), id, userID, req.Role, authSubject(r))
	if err != nil {
		if strings.Contains(err.Error(), "invalid org role") {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "could not add member: "+err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, m)
}

func (s *Server) handleOrgMemberSetRole(w http.ResponseWriter, r *http.Request) {
	os, ok := s.requireOrgStore(w)
	if !ok {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	userID := strings.TrimSpace(r.PathValue("userId"))
	if !s.authorizeOrgAdmin(w, r, os, id) {
		return
	}
	if userID == "" {
		writeError(w, http.StatusBadRequest, "userId is required")
		return
	}
	var req orgMemberRoleRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Role) == "" {
		writeError(w, http.StatusBadRequest, "role is required")
		return
	}
	if !s.ownerMayChangeRole(w, r, os, id, userID, req.Role, false) {
		return
	}
	m, err := os.SetOrgMemberRole(r.Context(), id, userID, req.Role)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "member not found")
			return
		}
		if errors.Is(err, store.ErrConflict) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		if strings.Contains(err.Error(), "invalid org role") {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "could not update role: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (s *Server) handleOrgMemberRemove(w http.ResponseWriter, r *http.Request) {
	os, ok := s.requireOrgStore(w)
	if !ok {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	userID := strings.TrimSpace(r.PathValue("userId"))
	if !s.authorizeOrgAdmin(w, r, os, id) {
		return
	}
	if userID == "" {
		writeError(w, http.StatusBadRequest, "userId is required")
		return
	}
	if !s.ownerMayChangeRole(w, r, os, id, userID, "", true) {
		return
	}
	if err := os.RemoveOrgMember(r.Context(), id, userID); err != nil {
		if errors.Is(err, store.ErrConflict) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "could not remove member: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"org_id": id, "user_id": userID, "revoked": true})
}

func (s *Server) handleOrgProjectCreate(w http.ResponseWriter, r *http.Request) {
	os, ok := s.requireOrgStore(w)
	if !ok {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	var req orgProjectCreateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if pid := strings.TrimSpace(req.ProjectID); pid != "" {
		// Attach an existing project: same rules as PUT /projects/{id}/org.
		s.setProjectOrg(w, r, pid, id, http.StatusOK)
		return
	}
	if !s.authorizeOrgMember(w, r, os, id) {
		return
	}
	if strings.TrimSpace(req.FolderName) == "" && strings.TrimSpace(req.DisplayName) == "" {
		writeErrorReason(w, http.StatusBadRequest, reasonInvalidRequest, "folder_name or display_name is required")
		return
	}
	if !s.enforcePlanDimension(w, r, store.OwnerOrg, id, "projects") {
		return
	}
	var p *store.Project
	var err error
	if ts, ok := s.projectTeams(); ok {
		p, err = ts.CreateProject(r.Context(), store.ProjectCreateInput{
			DisplayName: req.DisplayName, FolderName: req.FolderName,
			CanonicalURL: req.CanonicalURL, RootCommit: req.RootCommit,
			OrgID: id, CreatedBy: authSubject(r),
		})
	} else {
		p, err = os.CreateOrgProject(r.Context(), id, req.FolderName, req.DisplayName, req.CanonicalURL, req.RootCommit, authSubject(r))
	}
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "organization not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "could not create project: "+err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, s.projectSummary(r.Context(), authSubject(r), p))
}
