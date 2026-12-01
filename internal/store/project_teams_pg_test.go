package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// TestProjectTeamsPostgres exercises the teams & projects SQL against a real
// Postgres (embedded locally, TEST_POSTGRES_DSN in CI).
func TestProjectTeamsPostgres(t *testing.T) {
	dsn := testPostgresDSN(t)
	ctx := t.Context()
	s, err := NewPostgresStore(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if err := s.RunMigrations(ctx, "../../migrations"); err != nil {
		t.Fatal(err)
	}
	stamp := time.Now().UnixNano()
	user := func(name string) string {
		var id string
		uname := fmt.Sprintf("%s-%d", name, stamp)
		if err := s.pool.QueryRow(ctx, `INSERT INTO users (username, email) VALUES ($1, $2) RETURNING id::text`,
			uname, uname+"@acme.dev").Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	alice, bob, mallory := user("alice"), user("bob"), user("mallory")
	var projects []string
	t.Cleanup(func() {
		bg := context.Background()
		for _, p := range projects {
			_, _ = s.pool.Exec(bg, `DELETE FROM projects WHERE id = $1::uuid`, p)
		}
		_, _ = s.pool.Exec(bg, `DELETE FROM projects WHERE created_by = ANY($1::uuid[])`, []string{alice, bob, mallory})
		_, _ = s.pool.Exec(bg, `DELETE FROM organizations WHERE created_by = ANY($1::uuid[])`, []string{alice, bob, mallory})
		_, _ = s.pool.Exec(bg, `DELETE FROM users WHERE id = ANY($1::uuid[])`, []string{alice, bob, mallory})
	})
	url := fmt.Sprintf("git@github.com:acme/pg-%d.git", stamp)
	resolve := func(uid string, in ProjectResolveInput) *Project {
		t.Helper()
		in.UserID = uid
		p, err := s.ResolveProjectForUser(ctx, in)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		projects = append(projects, p.ID)
		return p
	}

	// The global UNIQUE constraints are gone: two accounts, same URL.
	a := resolve(alice, ProjectResolveInput{CanonicalURL: url, RootCommit: "pgroot", FolderName: "pg"})
	if a.CreatedBy != alice {
		t.Fatalf("created_by = %q", a.CreatedBy)
	}
	if again := resolve(alice, ProjectResolveInput{CanonicalURL: url, FolderName: "pg"}); again.ID != a.ID {
		t.Fatalf("same user resolved %s, want %s", again.ID, a.ID)
	}
	m := resolve(mallory, ProjectResolveInput{CanonicalURL: url, RootCommit: "pgroot", FolderName: "pg"})
	if m.ID == a.ID {
		t.Fatal("resolve leaked another account's project")
	}
	if role, _ := s.EffectiveProjectRole(ctx, mallory, a.ID); role != "" {
		t.Fatalf("stranger role = %q", role)
	}

	// Org project wins for a teammate; org MEMBER works as EDITOR.
	org, err := s.CreateOrganization(ctx, "PG Team", fmt.Sprintf("pg-team-%d", stamp), alice)
	if err != nil {
		t.Fatal(err)
	}
	bobOwn := resolve(bob, ProjectResolveInput{CanonicalURL: url, FolderName: "pg"})
	if _, err := s.SetProjectOrg(ctx, a.ID, org.ID, alice); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddOrgMember(ctx, org.ID, bob, OrgRoleMember, alice); err != nil {
		t.Fatal(err)
	}
	if got := resolve(bob, ProjectResolveInput{CanonicalURL: url, FolderName: "pg"}); got.ID != a.ID {
		t.Fatalf("teammate resolved %s (own %s), want org project %s", got.ID, bobOwn.ID, a.ID)
	}
	if ok, _ := s.IsProjectMember(ctx, bob, a.ID); !ok {
		t.Fatal("org member has no access")
	}
	if role, _ := s.EffectiveProjectRole(ctx, bob, a.ID); role != RoleEditor {
		t.Fatalf("org member role = %q", role)
	}
	if ok, _ := s.HasPermission(ctx, bob, a.ID, PermMemoryWrite); !ok {
		t.Fatal("org member cannot write memory")
	}
	if ok, _ := s.HasPermission(ctx, bob, a.ID, PermMemberManage); ok {
		t.Fatal("org member can manage members")
	}
	list, err := s.ListProjectsForUser(ctx, bob)
	if err != nil {
		t.Fatal(err)
	}
	sums, err := s.ProjectSummaries(ctx, bob, list)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, sum := range sums {
		if sum.ID == a.ID {
			found = true
			if sum.OrgName != "PG Team" || sum.MyRole != RoleEditor || sum.MemberCount != 2 {
				t.Fatalf("summary = %+v", sum)
			}
		}
	}
	if !found {
		t.Fatal("org project missing from member's list")
	}

	// Sticky binding: alice's own workspace row decides.
	chosen, err := s.CreateProject(ctx, ProjectCreateInput{DisplayName: "Chosen", CreatedBy: alice})
	if err != nil {
		t.Fatal(err)
	}
	projects = append(projects, chosen.ID)
	ws := &Workspace{ProjectID: a.ID, UserID: alice, MachineID: fmt.Sprintf("m-%d", stamp), Path: "/src/pg"}
	if err := s.RegisterWorkspace(ctx, ws); err != nil {
		t.Fatal(err)
	}
	ws2 := &Workspace{ProjectID: chosen.ID, UserID: alice, MachineID: ws.MachineID, Path: ws.Path}
	if err := s.RegisterWorkspace(ctx, ws2); err != nil {
		t.Fatal(err)
	}
	if got := resolve(alice, ProjectResolveInput{CanonicalURL: url, FolderName: "pg", MachineID: ws.MachineID, Path: ws.Path}); got.ID != chosen.ID {
		t.Fatalf("sticky = %s, want %s", got.ID, chosen.ID)
	}
	// A different user cannot rebind it.
	if err := s.RegisterWorkspace(ctx, &Workspace{ProjectID: m.ID, UserID: mallory, MachineID: ws.MachineID, Path: ws.Path}); err != nil {
		t.Fatal(err)
	}
	if got := resolve(alice, ProjectResolveInput{FolderName: "pg", MachineID: ws.MachineID, Path: ws.Path}); got.ID != chosen.ID {
		t.Fatalf("binding hijacked: %s", got.ID)
	}

	// Without a machine id (an agent's MCP call) any of the caller's
	// checkouts at that path counts, case- and slash-insensitively.
	if got := resolve(alice, ProjectResolveInput{FolderName: "pg", Path: strings.ToUpper(ws.Path) + "/"}); got.ID != chosen.ID {
		t.Fatalf("path-only binding = %s, want %s", got.ID, chosen.ID)
	}
	// A never-registered folder-only project takes on the repo identity
	// once it appears, instead of a duplicate being created.
	loose := resolve(alice, ProjectResolveInput{FolderName: "adoptme"})
	adoptURL := fmt.Sprintf("github.com/acme/adopt-%d", stamp)
	if got := resolve(alice, ProjectResolveInput{CanonicalURL: adoptURL, FolderName: "AdoptMe"}); got.ID != loose.ID || got.CanonicalURL != adoptURL {
		t.Fatalf("adopt = %+v, want %s", got, loose.ID)
	}

	// Project invites: create, list (no token), accept once, email-agnostic store.
	inv, err := s.CreateProjectInvite(ctx, chosen.ID, "Someone@Acme.dev", "VIEWER", alice, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	invs, err := s.ListProjectInvites(ctx, chosen.ID)
	if err != nil || len(invs) != 1 || invs[0].Token != "" || invs[0].Email != "someone@acme.dev" {
		t.Fatalf("invites = %+v %v", invs, err)
	}
	rec, err := s.LookupInvite(ctx, inv.Token)
	if err != nil || rec.Kind != InviteKindProject || rec.ProjectID != chosen.ID {
		t.Fatalf("lookup = %+v %v", rec, err)
	}
	role, err := s.AcceptProjectInvite(ctx, inv.Token, bob)
	if err != nil || role != RoleViewer {
		t.Fatalf("accept = %q %v", role, err)
	}
	if _, err := s.AcceptProjectInvite(ctx, inv.Token, bob); !errors.Is(err, ErrConflict) {
		t.Fatalf("second accept = %v", err)
	}
	orgInv, err := s.CreateOrgInvite(ctx, org.ID, "x@acme.dev", "MEMBER", alice, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if rec, err := s.LookupInvite(ctx, orgInv.Token); err != nil || rec.Kind != InviteKindOrg || rec.OrgID != org.ID {
		t.Fatalf("org lookup = %+v %v", rec, err)
	}
	// Accepting a MEMBER invite never demotes the owner.
	if _, err := s.AcceptOrgInvite(ctx, orgInv.Token, alice); err != nil {
		t.Fatal(err)
	}
	if r, _ := s.GetOrgMemberRole(ctx, org.ID, alice); r != OrgRoleOwner {
		t.Fatalf("owner demoted to %q", r)
	}

	// Rename, org delete makes projects personal, project delete cascades.
	if o, err := s.RenameOrganization(ctx, org.ID, "PG Team 2"); err != nil || o.Name != "PG Team 2" {
		t.Fatalf("rename org = %+v %v", o, err)
	}
	if err := s.DeleteOrganization(ctx, org.ID, alice); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.IsProjectMember(ctx, bob, a.ID); ok {
		t.Fatal("org access survived org deletion")
	}
	if role, _ := s.EffectiveProjectRole(ctx, alice, a.ID); role != RoleOwner {
		t.Fatalf("creator role after org delete = %q", role)
	}
	if _, err := s.RenameProject(ctx, chosen.ID, "Renamed"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteProject(ctx, chosen.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetWorkspace(ctx, ws.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("workspace survived project delete: %v", err)
	}
	if got := resolve(alice, ProjectResolveInput{FolderName: "pg", MachineID: ws.MachineID, Path: ws.Path}); got.ID == chosen.ID {
		t.Fatal("deleted project resolved")
	}
}

// A project made by name and then linked to a folder takes the folder's git
// identity on the next resolve of that folder, so a teammate's checkout of
// the same repository resolves to it (not to a new project of their own).
func TestLinkedProjectAdoptsFolderIdentityPostgres(t *testing.T) {
	dsn := testPostgresDSN(t)
	ctx := t.Context()
	s, err := NewPostgresStore(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if err := s.RunMigrations(ctx, "../../migrations"); err != nil {
		t.Fatal(err)
	}
	stamp := time.Now().UnixNano()
	var alice, bob string
	for _, who := range []*string{&alice, &bob} {
		name := fmt.Sprintf("adopt-%p-%d", who, stamp)
		if err := s.pool.QueryRow(ctx, `INSERT INTO users (username, email) VALUES ($1, $2) RETURNING id::text`, name, name+"@acme.dev").Scan(who); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = s.pool.Exec(bg, `DELETE FROM projects WHERE created_by = ANY($1::uuid[])`, []string{alice, bob})
		_, _ = s.pool.Exec(bg, `DELETE FROM users WHERE id = ANY($1::uuid[])`, []string{alice, bob})
	})
	url := fmt.Sprintf("https://github.com/acme/adopt-%d.git", stamp)
	app, err := s.CreateProject(ctx, ProjectCreateInput{DisplayName: "Team App", CreatedBy: alice})
	if err != nil {
		t.Fatal(err)
	}
	ws := &Workspace{ProjectID: app.ID, UserID: alice, MachineID: "m1", Path: fmt.Sprintf(`C:\src\adopt-%d`, stamp)}
	if err := s.RegisterWorkspace(ctx, ws); err != nil {
		t.Fatal(err)
	}
	got, err := s.ResolveProjectForUser(ctx, ProjectResolveInput{UserID: alice, CanonicalURL: url, RootCommit: "r1", FolderName: "adopt", MachineID: "m1", Path: ws.Path})
	if err != nil || got.ID != app.ID || got.CanonicalURL == "" || got.RootCommit != "r1" {
		t.Fatalf("binding resolve = %+v, %v", got, err)
	}
	if err := s.GrantMember(ctx, app.ID, bob, alice); err != nil {
		t.Fatal(err)
	}
	other, err := s.ResolveProjectForUser(ctx, ProjectResolveInput{UserID: bob, CanonicalURL: url, RootCommit: "r1", FolderName: "adopt-copy"})
	if err != nil || other.ID != app.ID {
		t.Fatalf("teammate resolved %+v, %v; want %s", other, err, app.ID)
	}
}
