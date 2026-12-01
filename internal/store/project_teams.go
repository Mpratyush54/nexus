package store

// project_teams.go — create, attach and share projects (teams & projects).
//
// Resolution is scoped to the caller: a folder only ever resolves to a
// project the caller can open (creator, explicit member, or org member).
// The order is a sticky binding first (the caller's own workspace row for
// this machine + path), then normalized git URL, then root commit, then —
// only for folders with neither — the folder name. Among several accessible
// matches an org project the caller belongs to wins, then the most recently
// active. With no match a new personal project is created, owned by the
// caller. Migration 057 dropped the global UNIQUE constraints that made one
// account's project the only possible match for everyone.

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// ProjectResolveInput is one folder's identity plus who is asking.
type ProjectResolveInput struct {
	UserID       string
	CanonicalURL string
	RootCommit   string
	FolderName   string
	// MachineID + Path select the caller's sticky workspace binding.
	MachineID string
	Path      string
}

// ProjectCreateInput describes an explicitly created project.
type ProjectCreateInput struct {
	DisplayName  string
	FolderName   string
	CanonicalURL string
	RootCommit   string
	OrgID        string // "" = personal project
	CreatedBy    string
}

// ProjectWorkspaceRef is one of the caller's local checkouts of a project.
type ProjectWorkspaceRef struct {
	MachineID string `json:"machine_id"`
	Path      string `json:"path"`
}

// ProjectSummary is a project as one user sees it.
type ProjectSummary struct {
	*Project
	OrgName     string                `json:"org_name,omitempty"`
	MyRole      string                `json:"my_role"`
	MemberCount int                   `json:"member_count"`
	Workspaces  []ProjectWorkspaceRef `json:"workspaces"`
}

// ProjectInvite invites an email address onto one project.
type ProjectInvite struct {
	ID         string     `json:"id"`
	ProjectID  string     `json:"project_id"`
	Email      string     `json:"email"`
	Role       string     `json:"role"`
	Token      string     `json:"token,omitempty"`
	InvitedBy  string     `json:"invited_by,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  time.Time  `json:"expires_at"`
	AcceptedAt *time.Time `json:"accepted_at,omitempty"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
}

// Invite kinds returned by LookupInvite.
const (
	InviteKindOrg     = "org"
	InviteKindProject = "project"
)

// InviteRecord is an org or project invite found by token.
type InviteRecord struct {
	Kind       string
	ID         string
	OrgID      string
	ProjectID  string
	Email      string
	Role       string
	InvitedBy  string
	ExpiresAt  time.Time
	AcceptedAt *time.Time
	RevokedAt  *time.Time
}

// ProjectTeamStore is the teams & projects surface. MemStore and
// PostgresStore implement it; the server type-asserts like RoleStore.
type ProjectTeamStore interface {
	ResolveProjectForUser(ctx context.Context, in ProjectResolveInput) (*Project, error)
	CreateProject(ctx context.Context, in ProjectCreateInput) (*Project, error)
	RenameProject(ctx context.Context, projectID, displayName string) (*Project, error)
	DeleteProject(ctx context.Context, projectID string) error
	SetProjectOrg(ctx context.Context, projectID, orgID, actorID string) (*Project, error)
	EffectiveProjectRole(ctx context.Context, userID, projectID string) (string, error)
	ProjectSummaries(ctx context.Context, userID string, projects []*Project) ([]*ProjectSummary, error)

	CreateProjectInvite(ctx context.Context, projectID, email, role, invitedBy string, expires time.Time) (*ProjectInvite, error)
	ListProjectInvites(ctx context.Context, projectID string) ([]*ProjectInvite, error)
	RevokeProjectInvite(ctx context.Context, projectID, inviteID string) error
	LookupInvite(ctx context.Context, token string) (*InviteRecord, error)
	AcceptProjectInvite(ctx context.Context, token, userID string) (string, error)

	RenameOrganization(ctx context.Context, orgID, name string) (*Organization, error)
	DeleteOrganization(ctx context.Context, orgID, actorID string) error
}

var _ ProjectTeamStore = (*MemStore)(nil)
var _ ProjectTeamStore = (*PostgresStore)(nil)

// NormalizeInviteProjectRole validates a project invite/member role:
// ADMIN, EDITOR or VIEWER ("" = EDITOR). OWNER stays the creator's.
func NormalizeInviteProjectRole(role string) (string, error) {
	r := strings.ToUpper(strings.TrimSpace(role))
	switch r {
	case "":
		return RoleEditor, nil
	case RoleAdmin, RoleEditor, RoleViewer:
		return r, nil
	default:
		return "", fmt.Errorf("store: invalid project role %q (want ADMIN|EDITOR|VIEWER)", role)
	}
}

// NormalizeWorkspacePath compares folder paths across tools: case-folded,
// forward slashes, no trailing slash (C:\Src\App\ == c:/src/app).
func NormalizeWorkspacePath(p string) string {
	return strings.ToLower(strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(p), `\`, "/"), "/"))
}

// resolveIdentity normalizes the identity triple the same way for both stores.
func resolveIdentity(in ProjectResolveInput) (normURL, storedURL, rootCommit, folder string, err error) {
	normURL = NormalizeGitURL(in.CanonicalURL)
	rootCommit = strings.TrimSpace(in.RootCommit)
	folder, err = SanitizeProjectFolderName(normURL, rootCommit, in.FolderName)
	if err != nil {
		return "", "", "", "", err
	}
	storedURL = strings.TrimSpace(in.CanonicalURL)
	if normURL != "" {
		storedURL = normURL
	}
	return normURL, storedURL, rootCommit, folder, nil
}

// ---- MemStore ----

func (s *MemStore) lastActiveLocked(p *Project) time.Time {
	at := p.CreatedAt
	for _, ws := range s.workspaces {
		if ws != nil && ws.ProjectID == p.ID && ws.LastSeen.After(at) {
			at = ws.LastSeen
		}
	}
	return at
}

// ResolveProjectForUser: see the file comment.
func (s *MemStore) ResolveProjectForUser(ctx context.Context, in ProjectResolveInput) (*Project, error) {
	uid := strings.TrimSpace(in.UserID)
	if uid == "" {
		return nil, errors.New("store: resolve requires a user id")
	}
	normURL, storedURL, rootCommit, folder, err := resolveIdentity(in)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	machine, path := strings.TrimSpace(in.MachineID), strings.TrimSpace(in.Path)
	if path != "" {
		np := NormalizeWorkspacePath(path)
		var best *Workspace
		for _, ws := range s.workspaces {
			if ws == nil || ws.UserID != uid || !s.projectMemberLocked(uid, ws.ProjectID) || s.projects[ws.ProjectID] == nil {
				continue
			}
			if machine != "" {
				if ws.MachineID != machine || ws.Path != path {
					continue
				}
			} else if NormalizeWorkspacePath(ws.Path) != np {
				continue
			}
			if best == nil || ws.LastSeen.After(best.LastSeen) {
				best = ws
			}
		}
		if best != nil {
			bound := s.projects[best.ProjectID]
			// See PostgresStore: a linked project without git identity adopts the folder's.
			if bound.CanonicalURL == "" && bound.RootCommit == "" {
				bound.CanonicalURL, bound.RootCommit = storedURL, rootCommit
			}
			return cloneProject(bound), nil
		}
	}
	match := func(pred func(*Project) bool) *Project {
		var best *Project
		bestOrg := false
		var bestAt time.Time
		for _, p := range s.projects {
			if p == nil || !pred(p) || !s.projectMemberLocked(uid, p.ID) {
				continue
			}
			_, inOrg := s.orgMembers[p.OrgID][uid]
			isOrg := p.OrgID != "" && inOrg
			at := s.lastActiveLocked(p)
			if best == nil || (isOrg && !bestOrg) ||
				(isOrg == bestOrg && (at.After(bestAt) || (at.Equal(bestAt) && p.ID < best.ID))) {
				best, bestOrg, bestAt = p, isOrg, at
			}
		}
		return best
	}
	var found *Project
	if normURL != "" {
		found = match(func(p *Project) bool { return NormalizeGitURL(p.CanonicalURL) == normURL })
	}
	if found == nil && rootCommit != "" {
		found = match(func(p *Project) bool { return p.RootCommit == rootCommit })
	}
	if found == nil && normURL == "" && rootCommit == "" {
		found = match(func(p *Project) bool { return p.FolderName == folder })
	}
	if found != nil {
		return cloneProject(found), nil
	}
	if normURL != "" || rootCommit != "" {
		// The caller's own folder-only project that no checkout ever
		// registered (made by an agent's first MCP call before git info was
		// known) takes on the identity instead of a duplicate being made.
		if adopt := match(func(p *Project) bool {
			if p.CreatedBy != uid || !strings.EqualFold(p.FolderName, folder) || p.CanonicalURL != "" || p.RootCommit != "" {
				return false
			}
			for _, ws := range s.workspaces {
				if ws != nil && ws.ProjectID == p.ID {
					return false
				}
			}
			return true
		}); adopt != nil {
			adopt.CanonicalURL, adopt.RootCommit = storedURL, rootCommit
			return cloneProject(adopt), nil
		}
	}
	p := &Project{
		ID: newID("proj"), CanonicalURL: storedURL, RootCommit: rootCommit,
		FolderName: folder, DisplayName: folder, CreatedBy: uid, CreatedAt: time.Now().UTC(),
	}
	s.projects[p.ID] = p
	return cloneProject(p), nil
}

// CreateProject inserts a project owned by CreatedBy (optionally in an org).
func (s *MemStore) CreateProject(ctx context.Context, in ProjectCreateInput) (*Project, error) {
	createdBy := strings.TrimSpace(in.CreatedBy)
	display := strings.TrimSpace(in.DisplayName)
	folder := strings.TrimSpace(in.FolderName)
	if createdBy == "" {
		return nil, errors.New("store: created_by is required")
	}
	if display == "" && folder == "" {
		return nil, errors.New("store: display_name is required")
	}
	if folder == "" {
		folder = display
	}
	if display == "" {
		display = folder
	}
	storedURL := strings.TrimSpace(in.CanonicalURL)
	if n := NormalizeGitURL(storedURL); n != "" {
		storedURL = n
	}
	orgID := strings.TrimSpace(in.OrgID)
	s.mu.Lock()
	defer s.mu.Unlock()
	if orgID != "" {
		if _, ok := s.orgs[orgID]; !ok {
			return nil, fmt.Errorf("store: organization %s: %w", orgID, ErrNotFound)
		}
	}
	p := &Project{
		ID: newID("proj"), CanonicalURL: storedURL, RootCommit: strings.TrimSpace(in.RootCommit),
		FolderName: folder, DisplayName: display, OrgID: orgID, CreatedBy: createdBy,
		CreatedAt: time.Now().UTC(),
	}
	s.projects[p.ID] = p
	return cloneProject(p), nil
}

// RenameProject sets display_name.
func (s *MemStore) RenameProject(ctx context.Context, projectID, displayName string) (*Project, error) {
	displayName = strings.TrimSpace(displayName)
	if displayName == "" {
		return nil, errors.New("store: display_name is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.projects[strings.TrimSpace(projectID)]
	if !ok || p == nil {
		return nil, fmt.Errorf("store: project %s: %w", projectID, ErrNotFound)
	}
	p.DisplayName = displayName
	return cloneProject(p), nil
}

// DeleteProject removes the project and what hangs off it (Postgres does
// this with ON DELETE CASCADE). Workspace bindings go too, so the folder
// resolves to a fresh personal project next time.
func (s *MemStore) DeleteProject(ctx context.Context, projectID string) error {
	projectID = strings.TrimSpace(projectID)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.projects[projectID]; !ok {
		return fmt.Errorf("store: project %s: %w", projectID, ErrNotFound)
	}
	delete(s.projects, projectID)
	delete(s.members, projectID)
	delete(s.memberRoles, projectID)
	delete(s.roles, projectID)
	delete(s.agentPerms, projectID)
	delete(s.projectCapture, projectID)
	for id, ws := range s.workspaces {
		if ws != nil && ws.ProjectID == projectID {
			delete(s.workspaces, id)
		}
	}
	for id, m := range s.memories {
		if m != nil && m.ProjectID == projectID {
			delete(s.memories, id)
		}
	}
	for id, ep := range s.episodes {
		if ep != nil && ep.ProjectID == projectID {
			delete(s.episodes, id)
		}
	}
	for id, as := range s.agentSessions {
		if as != nil && as.ProjectID == projectID {
			delete(s.agentSessions, id)
		}
	}
	for id, inv := range s.projectInvites {
		if inv != nil && inv.ProjectID == projectID {
			delete(s.projectInvites, id)
		}
	}
	return nil
}

// SetProjectOrg moves the project into orgID ("" = personal). A project
// left without a creator is given actorID as its OWNER.
func (s *MemStore) SetProjectOrg(ctx context.Context, projectID, orgID, actorID string) (*Project, error) {
	projectID, orgID, actorID = strings.TrimSpace(projectID), strings.TrimSpace(orgID), strings.TrimSpace(actorID)
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.projects[projectID]
	if !ok || p == nil {
		return nil, fmt.Errorf("store: project %s: %w", projectID, ErrNotFound)
	}
	if orgID != "" {
		if _, ok := s.orgs[orgID]; !ok {
			return nil, fmt.Errorf("store: organization %s: %w", orgID, ErrNotFound)
		}
	}
	p.OrgID = orgID
	if strings.TrimSpace(p.CreatedBy) == "" && actorID != "" {
		p.CreatedBy = actorID
	}
	return cloneProject(p), nil
}

// ProjectSummaries decorates projects with org name, the caller's role,
// member count and the caller's workspace paths.
func (s *MemStore) ProjectSummaries(ctx context.Context, userID string, projects []*Project) ([]*ProjectSummary, error) {
	userID = strings.TrimSpace(userID)
	out := make([]*ProjectSummary, 0, len(projects))
	for _, p := range projects {
		if p == nil {
			continue
		}
		role, err := s.EffectiveProjectRole(ctx, userID, p.ID)
		if err != nil {
			return nil, err
		}
		s.mu.RLock()
		sum := &ProjectSummary{Project: p, MyRole: role, Workspaces: []ProjectWorkspaceRef{}}
		if cur := s.projects[p.ID]; cur != nil {
			if o := s.orgs[cur.OrgID]; o != nil {
				sum.OrgName = o.Name
			}
			people := map[string]bool{}
			if cur.CreatedBy != "" {
				people[cur.CreatedBy] = true
			}
			for u := range s.members[p.ID] {
				people[u] = true
			}
			for u := range s.memberRoles[p.ID] {
				people[u] = true
			}
			if cur.OrgID != "" {
				for u := range s.orgMembers[cur.OrgID] {
					people[u] = true
				}
			}
			sum.MemberCount = len(people)
		}
		for _, ws := range s.workspaces {
			if ws != nil && ws.ProjectID == p.ID && ws.UserID == userID {
				sum.Workspaces = append(sum.Workspaces, ProjectWorkspaceRef{MachineID: ws.MachineID, Path: ws.Path})
			}
		}
		s.mu.RUnlock()
		sort.Slice(sum.Workspaces, func(i, j int) bool { return sum.Workspaces[i].Path < sum.Workspaces[j].Path })
		out = append(out, sum)
	}
	return out, nil
}

// CreateProjectInvite records an email invite onto a project.
func (s *MemStore) CreateProjectInvite(ctx context.Context, projectID, email, role, invitedBy string, expires time.Time) (*ProjectInvite, error) {
	projectID = strings.TrimSpace(projectID)
	email, err := normalizeInviteEmail(email)
	if err != nil {
		return nil, err
	}
	norm, err := NormalizeInviteProjectRole(role)
	if err != nil {
		return nil, err
	}
	token, err := inviteToken()
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.projects[projectID]; !ok {
		return nil, fmt.Errorf("store: project %s: %w", projectID, ErrNotFound)
	}
	if s.projectInvites == nil {
		s.projectInvites = map[string]*ProjectInvite{}
	}
	inv := &ProjectInvite{
		ID: newID("pinv"), ProjectID: projectID, Email: email, Role: norm, Token: token,
		InvitedBy: strings.TrimSpace(invitedBy), CreatedAt: time.Now().UTC(), ExpiresAt: expires.UTC(),
	}
	s.projectInvites[inv.ID] = inv
	cp := *inv
	return &cp, nil
}

// ListProjectInvites lists a project's invites, newest first, without tokens.
func (s *MemStore) ListProjectInvites(ctx context.Context, projectID string) ([]*ProjectInvite, error) {
	projectID = strings.TrimSpace(projectID)
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.projects[projectID]; !ok {
		return nil, fmt.Errorf("store: project %s: %w", projectID, ErrNotFound)
	}
	out := []*ProjectInvite{}
	for _, inv := range s.projectInvites {
		if inv != nil && inv.ProjectID == projectID {
			cp := *inv
			cp.Token = ""
			out = append(out, &cp)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

// RevokeProjectInvite marks the invite revoked.
func (s *MemStore) RevokeProjectInvite(ctx context.Context, projectID, inviteID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	inv := s.projectInvites[strings.TrimSpace(inviteID)]
	if inv == nil || inv.ProjectID != strings.TrimSpace(projectID) {
		return fmt.Errorf("store: invite %s: %w", inviteID, ErrNotFound)
	}
	if inv.RevokedAt == nil {
		now := time.Now().UTC()
		inv.RevokedAt = &now
	}
	return nil
}

// LookupInvite finds an org or project invite by token (any state).
func (s *MemStore) LookupInvite(ctx context.Context, token string) (*InviteRecord, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, fmt.Errorf("store: invite: %w", ErrNotFound)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if id, ok := s.inviteByToken[token]; ok {
		if inv := s.orgInvites[id]; inv != nil {
			return &InviteRecord{
				Kind: InviteKindOrg, ID: inv.ID, OrgID: inv.OrgID, Email: inv.Email, Role: inv.Role,
				InvitedBy: inv.InvitedBy, ExpiresAt: inv.ExpiresAt, AcceptedAt: inv.AcceptedAt, RevokedAt: inv.RevokedAt,
			}, nil
		}
	}
	for _, inv := range s.projectInvites {
		if inv != nil && inv.Token == token {
			return &InviteRecord{
				Kind: InviteKindProject, ID: inv.ID, ProjectID: inv.ProjectID, Email: inv.Email, Role: inv.Role,
				InvitedBy: inv.InvitedBy, ExpiresAt: inv.ExpiresAt, AcceptedAt: inv.AcceptedAt, RevokedAt: inv.RevokedAt,
			}, nil
		}
	}
	return nil, fmt.Errorf("store: invite: %w", ErrNotFound)
}

// AcceptProjectInvite adds userID to the project with the invite's role
// (an existing higher role is kept) and marks the invite used. Returns the
// member's resulting explicit role.
func (s *MemStore) AcceptProjectInvite(ctx context.Context, token, userID string) (string, error) {
	token, userID = strings.TrimSpace(token), strings.TrimSpace(userID)
	if token == "" || userID == "" {
		return "", errors.New("store: token and user id are required")
	}
	s.mu.Lock()
	var inv *ProjectInvite
	for _, cand := range s.projectInvites {
		if cand != nil && cand.Token == token {
			inv = cand
			break
		}
	}
	if inv == nil || inv.RevokedAt != nil {
		s.mu.Unlock()
		return "", fmt.Errorf("store: invite: %w", ErrNotFound)
	}
	if inv.AcceptedAt != nil {
		s.mu.Unlock()
		return "", fmt.Errorf("store: invite already accepted: %w", ErrConflict)
	}
	if !inv.ExpiresAt.IsZero() && time.Now().After(inv.ExpiresAt) {
		s.mu.Unlock()
		return "", ErrInviteExpired
	}
	projectID, role, invitedBy := inv.ProjectID, inv.Role, inv.InvitedBy
	s.mu.Unlock()
	current, _ := s.GetMemberRole(ctx, userID, projectID)
	if current == "" {
		if err := s.GrantMember(ctx, projectID, userID, invitedBy); err != nil {
			return "", err
		}
		current = RoleEditor
		if role != RoleEditor {
			current = ""
		}
	}
	if current == "" || projectRoleRank(role) > projectRoleRank(current) {
		if err := s.SetMemberRole(ctx, projectID, userID, role); err != nil {
			return "", err
		}
		current = role
	}
	now := time.Now().UTC()
	s.mu.Lock()
	inv.AcceptedAt = &now
	s.mu.Unlock()
	return current, nil
}

// RenameOrganization sets the org name.
func (s *MemStore) RenameOrganization(ctx context.Context, orgID, name string) (*Organization, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("store: organization name is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.orgs[strings.TrimSpace(orgID)]
	if !ok || o == nil {
		return nil, fmt.Errorf("store: organization %s: %w", orgID, ErrNotFound)
	}
	o.Name = name
	return cloneOrganization(o), nil
}

// DeleteOrganization removes the org. Its projects become personal projects
// of their creators (actorID adopts any without one); members' implicit
// access through the org ends.
func (s *MemStore) DeleteOrganization(ctx context.Context, orgID, actorID string) error {
	orgID = strings.TrimSpace(orgID)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.orgs[orgID]; !ok {
		return fmt.Errorf("store: organization %s: %w", orgID, ErrNotFound)
	}
	for _, p := range s.projects {
		if p != nil && p.OrgID == orgID {
			p.OrgID = ""
			if strings.TrimSpace(p.CreatedBy) == "" {
				p.CreatedBy = strings.TrimSpace(actorID)
			}
		}
	}
	for id, inv := range s.orgInvites {
		if inv != nil && inv.OrgID == orgID {
			delete(s.inviteByToken, inv.Token)
			delete(s.orgInvites, id)
		}
	}
	delete(s.orgMembers, orgID)
	delete(s.orgs, orgID)
	return nil
}

// ---- PostgresStore ----

// readableProjectsSQL lists project ids user $1 can open.
const readableProjectsSQL = `
	SELECT p2.id FROM projects p2 WHERE p2.created_by = $1::uuid
	UNION
	SELECT pm.project_id FROM project_members pm WHERE pm.user_id = $1::uuid
	UNION
	SELECT p3.id FROM projects p3
	JOIN organization_members om ON om.org_id = p3.org_id
	WHERE om.user_id = $1::uuid`

// ResolveProjectForUser: see the file comment. Lookup and create run in one
// transaction under an advisory lock on (user, identity), so two daemons of
// the same user resolving an unseen repo at once converge on one project.
func (s *PostgresStore) ResolveProjectForUser(ctx context.Context, in ProjectResolveInput) (*Project, error) {
	uid := strings.TrimSpace(in.UserID)
	if !looksLikeUUID(uid) {
		return nil, errors.New("store: resolve requires a user id")
	}
	normURL, storedURL, rootCommit, folder, err := resolveIdentity(in)
	if err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: begin resolve: %w", err)
	}
	defer tx.Rollback(ctx)

	machine, path := strings.TrimSpace(in.MachineID), strings.TrimSpace(in.Path)
	if path != "" {
		// With a machine id the binding is exact; without one (an agent's
		// MCP call only knows its folder) any of the caller's checkouts at
		// that path counts, compared case- and slash-insensitively.
		p, err := scanProject(tx.QueryRow(ctx, `
			SELECT `+prefixedProjectColumns+` FROM workspaces w
			JOIN projects p ON p.id = w.project_id
			WHERE w.user_id = $1::uuid
			  AND (($2 <> '' AND w.machine_id = $2 AND w.path = $3)
			    OR ($2 = '' AND lower(rtrim(replace(w.path, '\', '/'), '/')) = $4))
			  AND p.id IN (`+readableProjectsSQL+`)
			ORDER BY w.last_seen DESC NULLS LAST
			LIMIT 1`, uid, machine, path, NormalizeWorkspacePath(path)))
		if err == nil {
			// A project made by name and then linked to this folder has no git
			// identity yet: it takes the folder's, so teammates' checkouts of
			// the same repository resolve to it instead of to new projects.
			if p.CanonicalURL == "" && p.RootCommit == "" && (storedURL != "" || rootCommit != "") {
				adopted, aerr := scanProject(tx.QueryRow(ctx, `
					UPDATE projects p
					   SET canonical_url = COALESCE(p.canonical_url, NULLIF($2, '')),
					       root_commit = COALESCE(p.root_commit, NULLIF($3, ''))
					 WHERE p.id = $1
					RETURNING `+prefixedProjectColumns, p.ID, storedURL, rootCommit))
				if aerr != nil {
					return nil, fmt.Errorf("store: resolve binding adopt: %w", aerr)
				}
				p = adopted
			}
			return p, tx.Commit(ctx)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("store: resolve binding: %w", err)
		}
	}

	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`,
		"resolve:"+uid+"|"+normURL+"|"+rootCommit+"|"+folder); err != nil {
		return nil, fmt.Errorf("store: resolve lock: %w", err)
	}
	lookup := func(where string, arg string) (*Project, error) {
		p, err := scanProject(tx.QueryRow(ctx, `
			SELECT `+prefixedProjectColumns+` FROM projects p
			WHERE `+where+` AND p.id IN (`+readableProjectsSQL+`)
			ORDER BY (p.org_id IS NOT NULL AND EXISTS (
			           SELECT 1 FROM organization_members om
			           WHERE om.org_id = p.org_id AND om.user_id = $1::uuid)) DESC,
			         GREATEST(
			           p.created_at,
			           COALESCE((SELECT max(w.last_seen) FROM workspaces w WHERE w.project_id = p.id), p.created_at),
			           COALESCE((SELECT max(a.last_active_at) FROM agent_sessions a WHERE a.project_id = p.id), p.created_at)
			         ) DESC,
			         p.id
			LIMIT 1`, uid, arg))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return p, err
	}
	var found *Project
	if normURL != "" {
		if found, err = lookup(`p.canonical_url = $2`, normURL); err != nil {
			return nil, fmt.Errorf("store: resolve by url: %w", err)
		}
	}
	if found == nil && rootCommit != "" {
		if found, err = lookup(`p.root_commit = $2`, rootCommit); err != nil {
			return nil, fmt.Errorf("store: resolve by root commit: %w", err)
		}
	}
	if found == nil && normURL == "" && rootCommit == "" {
		if found, err = lookup(`p.folder_name = $2`, folder); err != nil {
			return nil, fmt.Errorf("store: resolve by folder: %w", err)
		}
	}
	if found != nil {
		return found, tx.Commit(ctx)
	}
	if normURL != "" || rootCommit != "" {
		// See MemStore: adopt the caller's never-registered folder-only project.
		adopted, err := scanProject(tx.QueryRow(ctx, `
			UPDATE projects p
			   SET canonical_url = COALESCE(p.canonical_url, NULLIF($3, '')),
			       root_commit = COALESCE(p.root_commit, NULLIF($4, ''))
			 WHERE p.id = (
			   SELECT p2.id FROM projects p2
			    WHERE p2.created_by = $1::uuid AND lower(p2.folder_name) = lower($2)
			      AND p2.canonical_url IS NULL AND p2.root_commit IS NULL
			      AND NOT EXISTS (SELECT 1 FROM workspaces w WHERE w.project_id = p2.id)
			    ORDER BY p2.created_at DESC LIMIT 1)
			RETURNING `+prefixedProjectColumns, uid, folder, storedURL, rootCommit))
		if err == nil {
			return adopted, tx.Commit(ctx)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("store: resolve adopt: %w", err)
		}
	}
	p, err := insertOwnedProject(ctx, tx, storedURL, rootCommit, folder, folder, "", uid)
	if err != nil {
		return nil, err
	}
	return p, tx.Commit(ctx)
}

const prefixedProjectColumns = `p.id, p.canonical_url, p.root_commit, p.folder_name,
	p.display_name, p.org_id, p.created_by, p.created_at`

// insertOwnedProject inserts a project and its creator's OWNER membership.
func insertOwnedProject(ctx context.Context, tx pgx.Tx, storedURL, rootCommit, folder, display, orgID, createdBy string) (*Project, error) {
	p, err := scanProject(tx.QueryRow(ctx, `
		INSERT INTO projects (canonical_url, root_commit, folder_name, display_name, org_id, created_by)
		VALUES (NULLIF($1,''), NULLIF($2,''), $3, $4, NULLIF($5,'')::uuid, $6::uuid)
		RETURNING `+projectColumns,
		storedURL, rootCommit, folder, display, orgID, createdBy))
	if err != nil {
		return nil, fmt.Errorf("store: create project: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO project_members (project_id, user_id, role, granted_by)
		VALUES ($1::uuid, $2::uuid, 'OWNER', $2::uuid)
		ON CONFLICT DO NOTHING`, p.ID, createdBy); err != nil {
		return nil, fmt.Errorf("store: create project owner: %w", err)
	}
	return p, nil
}

// CreateProject inserts a project owned by CreatedBy (optionally in an org).
func (s *PostgresStore) CreateProject(ctx context.Context, in ProjectCreateInput) (*Project, error) {
	createdBy := strings.TrimSpace(in.CreatedBy)
	display := strings.TrimSpace(in.DisplayName)
	folder := strings.TrimSpace(in.FolderName)
	if !looksLikeUUID(createdBy) {
		return nil, errors.New("store: created_by is required")
	}
	if display == "" && folder == "" {
		return nil, errors.New("store: display_name is required")
	}
	if folder == "" {
		folder = display
	}
	if display == "" {
		display = folder
	}
	storedURL := strings.TrimSpace(in.CanonicalURL)
	if n := NormalizeGitURL(storedURL); n != "" {
		storedURL = n
	}
	orgID := strings.TrimSpace(in.OrgID)
	if orgID != "" && !looksLikeUUID(orgID) {
		return nil, fmt.Errorf("store: organization %s: %w", orgID, ErrNotFound)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: begin create project: %w", err)
	}
	defer tx.Rollback(ctx)
	if orgID != "" {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM organizations WHERE id = $1::uuid)`, orgID).Scan(&exists); err != nil {
			return nil, fmt.Errorf("store: check organization: %w", err)
		}
		if !exists {
			return nil, fmt.Errorf("store: organization %s: %w", orgID, ErrNotFound)
		}
	}
	p, err := insertOwnedProject(ctx, tx, storedURL, strings.TrimSpace(in.RootCommit), folder, display, orgID, createdBy)
	if err != nil {
		return nil, err
	}
	return p, tx.Commit(ctx)
}

// RenameProject sets display_name.
func (s *PostgresStore) RenameProject(ctx context.Context, projectID, displayName string) (*Project, error) {
	displayName = strings.TrimSpace(displayName)
	if displayName == "" {
		return nil, errors.New("store: display_name is required")
	}
	if !looksLikeUUID(projectID) {
		return nil, fmt.Errorf("store: project %s: %w", projectID, ErrNotFound)
	}
	p, err := scanProject(s.pool.QueryRow(ctx,
		`UPDATE projects SET display_name = $2 WHERE id = $1::uuid RETURNING `+projectColumns,
		projectID, displayName))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("store: project %s: %w", projectID, ErrNotFound)
	}
	return p, err
}

// DeleteProject deletes the project row. Every table keyed by project_id
// cascades (members, roles, invites, workspaces, memory, episodes, agent
// sessions and their turns/blobs/grants, capture switch, code links), so the
// folder's workspace binding goes and it re-resolves to a fresh project.
func (s *PostgresStore) DeleteProject(ctx context.Context, projectID string) error {
	if !looksLikeUUID(projectID) {
		return fmt.Errorf("store: project %s: %w", projectID, ErrNotFound)
	}
	tag, err := s.pool.Exec(ctx, `DELETE FROM projects WHERE id = $1::uuid`, projectID)
	if err != nil {
		return fmt.Errorf("store: delete project: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("store: project %s: %w", projectID, ErrNotFound)
	}
	return nil
}

// SetProjectOrg moves the project into orgID ("" = personal). A project
// left without a creator is given actorID as its OWNER.
func (s *PostgresStore) SetProjectOrg(ctx context.Context, projectID, orgID, actorID string) (*Project, error) {
	projectID, orgID, actorID = strings.TrimSpace(projectID), strings.TrimSpace(orgID), strings.TrimSpace(actorID)
	if !looksLikeUUID(projectID) {
		return nil, fmt.Errorf("store: project %s: %w", projectID, ErrNotFound)
	}
	if orgID != "" && !looksLikeUUID(orgID) {
		return nil, fmt.Errorf("store: organization %s: %w", orgID, ErrNotFound)
	}
	if !looksLikeUUID(actorID) {
		actorID = ""
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: begin set project org: %w", err)
	}
	defer tx.Rollback(ctx)
	if orgID != "" {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM organizations WHERE id = $1::uuid)`, orgID).Scan(&exists); err != nil {
			return nil, fmt.Errorf("store: check organization: %w", err)
		}
		if !exists {
			return nil, fmt.Errorf("store: organization %s: %w", orgID, ErrNotFound)
		}
	}
	p, err := scanProject(tx.QueryRow(ctx, `
		UPDATE projects
		   SET org_id = NULLIF($2,'')::uuid,
		       created_by = COALESCE(created_by, NULLIF($3,'')::uuid)
		 WHERE id = $1::uuid
		RETURNING `+projectColumns, projectID, orgID, actorID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("store: project %s: %w", projectID, ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("store: set project org: %w", err)
	}
	if p.CreatedBy != "" {
		if _, err := tx.Exec(ctx, `
			INSERT INTO project_members (project_id, user_id, role, granted_by)
			VALUES ($1::uuid, $2::uuid, 'OWNER', $2::uuid)
			ON CONFLICT (project_id, user_id) DO UPDATE SET role = 'OWNER'`, p.ID, p.CreatedBy); err != nil {
			return nil, fmt.Errorf("store: keep project owner: %w", err)
		}
	}
	return p, tx.Commit(ctx)
}

// ProjectSummaries decorates projects with org name, the caller's role,
// member count and the caller's workspace paths (two queries in total).
func (s *PostgresStore) ProjectSummaries(ctx context.Context, userID string, projects []*Project) ([]*ProjectSummary, error) {
	userID = strings.TrimSpace(userID)
	out := make([]*ProjectSummary, 0, len(projects))
	ids := make([]string, 0, len(projects))
	byID := map[string]*ProjectSummary{}
	for _, p := range projects {
		if p == nil || !looksLikeUUID(p.ID) {
			continue
		}
		sum := &ProjectSummary{Project: p, Workspaces: []ProjectWorkspaceRef{}}
		out = append(out, sum)
		ids = append(ids, p.ID)
		byID[p.ID] = sum
	}
	if len(ids) == 0 || !looksLikeUUID(userID) {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT p.id::text, COALESCE(o.name, ''),
		       CASE WHEN p.created_by = $1::uuid THEN 'OWNER'
		            ELSE COALESCE((SELECT pm.role FROM project_members pm
		                            WHERE pm.project_id = p.id AND pm.user_id = $1::uuid), '') END,
		       COALESCE((SELECT om.role FROM organization_members om
		                  WHERE om.org_id = p.org_id AND om.user_id = $1::uuid), ''),
		       (SELECT count(*) FROM (
		           SELECT p.created_by AS u WHERE p.created_by IS NOT NULL
		           UNION SELECT pm.user_id FROM project_members pm WHERE pm.project_id = p.id
		           UNION SELECT om.user_id FROM organization_members om WHERE om.org_id = p.org_id
		       ) people)
		FROM projects p
		LEFT JOIN organizations o ON o.id = p.org_id
		WHERE p.id::text = ANY($2::text[])`, userID, ids)
	if err != nil {
		return nil, fmt.Errorf("store: project summaries: %w", err)
	}
	for rows.Next() {
		var id, orgName, explicit, orgRole string
		var count int
		if err := rows.Scan(&id, &orgName, &explicit, &orgRole, &count); err != nil {
			rows.Close()
			return nil, fmt.Errorf("store: project summaries scan: %w", err)
		}
		if explicit == "MEMBER" {
			explicit = RoleEditor
		}
		if sum := byID[id]; sum != nil {
			sum.OrgName = orgName
			sum.MyRole = HigherProjectRole(explicit, OrgProjectRole(orgRole))
			sum.MemberCount = count
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	wrows, err := s.pool.Query(ctx, `
		SELECT project_id::text, machine_id, path FROM workspaces
		WHERE user_id = $1::uuid AND project_id::text = ANY($2::text[])
		ORDER BY path`, userID, ids)
	if err != nil {
		return nil, fmt.Errorf("store: project workspaces: %w", err)
	}
	defer wrows.Close()
	for wrows.Next() {
		var id string
		var ref ProjectWorkspaceRef
		if err := wrows.Scan(&id, &ref.MachineID, &ref.Path); err != nil {
			return nil, err
		}
		if sum := byID[id]; sum != nil {
			sum.Workspaces = append(sum.Workspaces, ref)
		}
	}
	return out, wrows.Err()
}

const projectInviteColumns = `id::text, project_id::text, email, role, COALESCE(invited_by, ''),
	created_at, expires_at, accepted_at, revoked_at`

func scanProjectInvite(row pgx.Row, withToken bool) (*ProjectInvite, error) {
	var inv ProjectInvite
	dest := []any{&inv.ID, &inv.ProjectID, &inv.Email, &inv.Role, &inv.InvitedBy,
		&inv.CreatedAt, &inv.ExpiresAt, &inv.AcceptedAt, &inv.RevokedAt}
	if withToken {
		dest = append(dest, &inv.Token)
	}
	if err := row.Scan(dest...); err != nil {
		return nil, err
	}
	return &inv, nil
}

// CreateProjectInvite records an email invite onto a project.
func (s *PostgresStore) CreateProjectInvite(ctx context.Context, projectID, email, role, invitedBy string, expires time.Time) (*ProjectInvite, error) {
	projectID = strings.TrimSpace(projectID)
	if !looksLikeUUID(projectID) {
		return nil, fmt.Errorf("store: project %s: %w", projectID, ErrNotFound)
	}
	email, err := normalizeInviteEmail(email)
	if err != nil {
		return nil, err
	}
	norm, err := NormalizeInviteProjectRole(role)
	if err != nil {
		return nil, err
	}
	token, err := inviteToken()
	if err != nil {
		return nil, err
	}
	inv, err := scanProjectInvite(s.pool.QueryRow(ctx, `
		INSERT INTO project_invites (project_id, email, role, token, invited_by, expires_at)
		VALUES ($1::uuid, $2, $3, $4, NULLIF($5, ''), $6)
		RETURNING `+projectInviteColumns+`, token`,
		projectID, email, norm, token, strings.TrimSpace(invitedBy), expires.UTC()), true)
	if err != nil {
		if strings.Contains(err.Error(), "foreign key") {
			return nil, fmt.Errorf("store: project %s: %w", projectID, ErrNotFound)
		}
		return nil, fmt.Errorf("store: create project invite: %w", err)
	}
	return inv, nil
}

// ListProjectInvites lists a project's invites, newest first, without tokens.
func (s *PostgresStore) ListProjectInvites(ctx context.Context, projectID string) ([]*ProjectInvite, error) {
	if !looksLikeUUID(projectID) {
		return nil, fmt.Errorf("store: project %s: %w", projectID, ErrNotFound)
	}
	rows, err := s.pool.Query(ctx, `SELECT `+projectInviteColumns+` FROM project_invites
		WHERE project_id = $1::uuid ORDER BY created_at DESC`, projectID)
	if err != nil {
		return nil, fmt.Errorf("store: list project invites: %w", err)
	}
	defer rows.Close()
	out := []*ProjectInvite{}
	for rows.Next() {
		inv, err := scanProjectInvite(rows, false)
		if err != nil {
			return nil, err
		}
		out = append(out, inv)
	}
	return out, rows.Err()
}

// RevokeProjectInvite marks the invite revoked.
func (s *PostgresStore) RevokeProjectInvite(ctx context.Context, projectID, inviteID string) error {
	if !looksLikeUUID(projectID) || !looksLikeUUID(inviteID) {
		return fmt.Errorf("store: invite %s: %w", inviteID, ErrNotFound)
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE project_invites SET revoked_at = COALESCE(revoked_at, now())
		WHERE id = $1::uuid AND project_id = $2::uuid`, inviteID, projectID)
	if err != nil {
		return fmt.Errorf("store: revoke project invite: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("store: invite %s: %w", inviteID, ErrNotFound)
	}
	return nil
}

// LookupInvite finds an org or project invite by token (any state).
func (s *PostgresStore) LookupInvite(ctx context.Context, token string) (*InviteRecord, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, fmt.Errorf("store: invite: %w", ErrNotFound)
	}
	var rec InviteRecord
	err := s.pool.QueryRow(ctx, `
		SELECT 'org', id::text, org_id::text, '', email, role, COALESCE(invited_by, ''), expires_at, accepted_at, revoked_at
		  FROM org_invites WHERE token = $1
		UNION ALL
		SELECT 'project', id::text, '', project_id::text, email, role, COALESCE(invited_by, ''), expires_at, accepted_at, revoked_at
		  FROM project_invites WHERE token = $1
		LIMIT 1`, token).Scan(&rec.Kind, &rec.ID, &rec.OrgID, &rec.ProjectID, &rec.Email, &rec.Role,
		&rec.InvitedBy, &rec.ExpiresAt, &rec.AcceptedAt, &rec.RevokedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("store: invite: %w", ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("store: lookup invite: %w", err)
	}
	return &rec, nil
}

// AcceptProjectInvite adds userID to the project with the invite's role (an
// existing higher role is kept) and marks the invite used, atomically: the
// UPDATE claims the invite so a token works once.
func (s *PostgresStore) AcceptProjectInvite(ctx context.Context, token, userID string) (string, error) {
	token, userID = strings.TrimSpace(token), strings.TrimSpace(userID)
	if token == "" || !looksLikeUUID(userID) {
		return "", errors.New("store: token and user id are required")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", fmt.Errorf("store: begin accept invite: %w", err)
	}
	defer tx.Rollback(ctx)
	var projectID, role, invitedBy string
	var expires time.Time
	var accepted, revoked *time.Time
	err = tx.QueryRow(ctx, `
		SELECT project_id::text, role, COALESCE(invited_by, ''), expires_at, accepted_at, revoked_at
		FROM project_invites WHERE token = $1 FOR UPDATE`, token).Scan(&projectID, &role, &invitedBy, &expires, &accepted, &revoked)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && revoked != nil) {
		return "", fmt.Errorf("store: invite: %w", ErrNotFound)
	}
	if err != nil {
		return "", fmt.Errorf("store: accept invite: %w", err)
	}
	if accepted != nil {
		return "", fmt.Errorf("store: invite already accepted: %w", ErrConflict)
	}
	if time.Now().After(expires) {
		return "", ErrInviteExpired
	}
	var current string
	if err := tx.QueryRow(ctx, `
		SELECT CASE WHEN EXISTS(SELECT 1 FROM projects WHERE id = $1::uuid AND created_by = $2::uuid) THEN 'OWNER'
		            ELSE COALESCE((SELECT role FROM project_members WHERE project_id = $1::uuid AND user_id = $2::uuid), '') END`,
		projectID, userID).Scan(&current); err != nil {
		return "", fmt.Errorf("store: accept invite role: %w", err)
	}
	final := current
	if projectRoleRank(role) > projectRoleRank(current) {
		final = role
		if _, err := tx.Exec(ctx, `
			INSERT INTO project_members (project_id, user_id, role, granted_by)
			VALUES ($1::uuid, $2::uuid, $3, $4)
			ON CONFLICT (project_id, user_id) DO UPDATE SET role = EXCLUDED.role`,
			projectID, userID, role, nullUUIDText(invitedBy)); err != nil {
			return "", fmt.Errorf("store: accept invite grant: %w", err)
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE project_invites SET accepted_at = now() WHERE token = $1`, token); err != nil {
		return "", fmt.Errorf("store: accept invite: %w", err)
	}
	return final, tx.Commit(ctx)
}

// nullUUIDText is a nullable uuid parameter from free text (invited_by is
// TEXT on invites but UUID on project_members.granted_by).
func nullUUIDText(s string) any {
	s = strings.TrimSpace(s)
	if !looksLikeUUID(s) {
		return nil
	}
	return s
}

// RenameOrganization sets the org name.
func (s *PostgresStore) RenameOrganization(ctx context.Context, orgID, name string) (*Organization, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("store: organization name is required")
	}
	if !looksLikeUUID(orgID) {
		return nil, fmt.Errorf("store: organization %s: %w", orgID, ErrNotFound)
	}
	o, err := scanOrganization(s.pool.QueryRow(ctx,
		`UPDATE organizations SET name = $2 WHERE id = $1::uuid RETURNING `+orgColumns, orgID, name))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("store: organization %s: %w", orgID, ErrNotFound)
	}
	return o, err
}

// DeleteOrganization removes the org. projects.org_id is ON DELETE SET
// NULL, so its projects become personal projects of their creators (actorID
// adopts any without one); memberships and invites cascade.
func (s *PostgresStore) DeleteOrganization(ctx context.Context, orgID, actorID string) error {
	if !looksLikeUUID(orgID) {
		return fmt.Errorf("store: organization %s: %w", orgID, ErrNotFound)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("store: begin delete org: %w", err)
	}
	defer tx.Rollback(ctx)
	if looksLikeUUID(actorID) {
		if _, err := tx.Exec(ctx, `
			UPDATE projects SET created_by = $2::uuid
			WHERE org_id = $1::uuid AND created_by IS NULL`, orgID, actorID); err != nil {
			return fmt.Errorf("store: adopt org projects: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO project_members (project_id, user_id, role, granted_by)
			SELECT id, created_by, 'OWNER', created_by FROM projects
			WHERE org_id = $1::uuid AND created_by IS NOT NULL
			ON CONFLICT (project_id, user_id) DO UPDATE SET role = 'OWNER'`, orgID); err != nil {
			return fmt.Errorf("store: keep org project owners: %w", err)
		}
	}
	tag, err := tx.Exec(ctx, `DELETE FROM organizations WHERE id = $1::uuid`, orgID)
	if err != nil {
		return fmt.Errorf("store: delete organization: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("store: organization %s: %w", orgID, ErrNotFound)
	}
	return tx.Commit(ctx)
}
