package store

// project_access.go — effective project roles for teams.
//
// Every member of a project's organization can open the project. The org
// role maps onto a project role: org OWNER/ADMIN work as project ADMIN, org
// MEMBER as EDITOR. An explicit project role (creator OWNER or a
// project_members row) wins when it is higher.
//
// GetMemberRole stays the explicit project role on purpose: session-content
// rules (session_content.go) must not treat an org admin as a project admin.
// Permission checks (HasPermission) and the my_role field use the effective
// role from this file.

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

// OrgProjectRole is the project role an org role confers on every project in
// the org: OWNER/ADMIN -> ADMIN, MEMBER -> EDITOR, anything else -> "".
func OrgProjectRole(orgRole string) string {
	switch strings.ToUpper(strings.TrimSpace(orgRole)) {
	case OrgRoleOwner, OrgRoleAdmin:
		return RoleAdmin
	case OrgRoleMember:
		return RoleEditor
	default:
		return ""
	}
}

// projectRoleRank orders project roles. Custom roles rank with VIEWER: they
// are never assumed to be broader than a built-in EDITOR.
func projectRoleRank(role string) int {
	switch strings.ToUpper(strings.TrimSpace(role)) {
	case "":
		return 0
	case RoleOwner:
		return 4
	case RoleAdmin:
		return 3
	case RoleEditor, "MEMBER":
		return 2
	default:
		return 1
	}
}

// HigherProjectRole returns whichever role ranks higher (a on ties).
func HigherProjectRole(a, b string) string {
	if projectRoleRank(b) > projectRoleRank(a) {
		return b
	}
	return a
}

// ProjectRoleAtLeast reports whether role ranks at least as high as min.
func ProjectRoleAtLeast(role, min string) bool {
	return projectRoleRank(role) > 0 && projectRoleRank(role) >= projectRoleRank(min)
}

func orgRoleRank(role string) int {
	switch strings.ToUpper(strings.TrimSpace(role)) {
	case OrgRoleOwner:
		return 3
	case OrgRoleAdmin:
		return 2
	case OrgRoleMember:
		return 1
	default:
		return 0
	}
}

// ---- MemStore ----

func (s *MemStore) orgProjectRoleLocked(userID, projectID string) string {
	p, ok := s.projects[projectID]
	if !ok || p == nil || p.OrgID == "" {
		return ""
	}
	return OrgProjectRole(s.orgMembers[p.OrgID][userID])
}

// EffectiveProjectRole is the caller's working role on the project: the
// higher of the explicit project role and the org-derived role. "" means no
// access.
func (s *MemStore) EffectiveProjectRole(ctx context.Context, userID, projectID string) (string, error) {
	explicit, err := s.GetMemberRole(ctx, userID, projectID)
	if err != nil {
		return "", err
	}
	s.mu.RLock()
	orgRole := s.orgProjectRoleLocked(strings.TrimSpace(userID), strings.TrimSpace(projectID))
	s.mu.RUnlock()
	return HigherProjectRole(explicit, orgRole), nil
}

// ---- PostgresStore ----

func (s *PostgresStore) orgProjectRole(ctx context.Context, userID, projectID string) (string, error) {
	if !looksLikeUUID(userID) || !looksLikeUUID(projectID) {
		return "", nil
	}
	var role string
	err := s.pool.QueryRow(ctx, `
		SELECT om.role FROM projects p
		JOIN organization_members om ON om.org_id = p.org_id
		WHERE p.id = $2::uuid AND om.user_id = $1::uuid`, userID, projectID).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("store: org project role: %w", err)
	}
	return OrgProjectRole(role), nil
}

// EffectiveProjectRole: see MemStore.EffectiveProjectRole.
func (s *PostgresStore) EffectiveProjectRole(ctx context.Context, userID, projectID string) (string, error) {
	explicit, err := s.GetMemberRole(ctx, userID, projectID)
	if err != nil {
		return "", err
	}
	orgRole, err := s.orgProjectRole(ctx, strings.TrimSpace(userID), strings.TrimSpace(projectID))
	if err != nil {
		return "", err
	}
	return HigherProjectRole(explicit, orgRole), nil
}
