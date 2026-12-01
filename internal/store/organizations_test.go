package store

import (
	"testing"
)

func TestMemStoreOrganizations(t *testing.T) {
	s := NewMemStore()
	ctx := t.Context()

	o, err := s.CreateOrganization(ctx, "Acme", "acme", "alice")
	if err != nil {
		t.Fatalf("CreateOrganization: %v", err)
	}
	if o.ID == "" || o.CreatedBy != "alice" {
		t.Fatalf("org = %+v", o)
	}

	role, err := s.GetOrgMemberRole(ctx, o.ID, "alice")
	if err != nil || role != OrgRoleOwner {
		t.Fatalf("creator role = %q err=%v", role, err)
	}

	if _, err := s.CreateOrganization(ctx, "Other", "acme", "bob"); err == nil {
		t.Fatal("duplicate slug should conflict")
	}

	if _, err := s.AddOrgMember(ctx, o.ID, "bob", "MEMBER", "alice"); err != nil {
		t.Fatalf("AddOrgMember: %v", err)
	}
	if _, err := s.AddOrgMember(ctx, o.ID, "carol", "ADMIN", "alice"); err != nil {
		t.Fatalf("AddOrgMember carol: %v", err)
	}

	p, err := s.CreateOrgProject(ctx, o.ID, "nexus", "Nexus", "git@github.com:Acme/nexus.git", "abc", "alice")
	if err != nil {
		t.Fatalf("CreateOrgProject: %v", err)
	}
	if p.OrgID != o.ID || p.CanonicalURL != "github.com/acme/nexus" {
		t.Fatalf("project = %+v", p)
	}

	ok, err := s.IsProjectMember(ctx, "carol", p.ID)
	if err != nil || !ok {
		t.Fatalf("org admin project access: ok=%v err=%v", ok, err)
	}
	// Every org member inherits access (org MEMBER works as project EDITOR).
	ok, err = s.IsProjectMember(ctx, "bob", p.ID)
	if err != nil || !ok {
		t.Fatalf("org member must inherit: ok=%v err=%v", ok, err)
	}
	if role, _ := s.EffectiveProjectRole(ctx, "bob", p.ID); role != RoleEditor {
		t.Fatalf("org member role = %q, want EDITOR", role)
	}
	if role, _ := s.EffectiveProjectRole(ctx, "carol", p.ID); role != RoleAdmin {
		t.Fatalf("org admin role = %q, want ADMIN", role)
	}
	if ok, _ := s.IsProjectMember(ctx, "stranger", p.ID); ok {
		t.Fatal("non-member inherited org project access")
	}

	list, err := s.ListOrganizations(ctx, "bob")
	if err != nil || len(list) != 1 {
		t.Fatalf("ListOrganizations bob: %v %+v", err, list)
	}
	projects, err := s.ListOrgProjects(ctx, o.ID)
	if err != nil || len(projects) != 1 {
		t.Fatalf("ListOrgProjects: %v %+v", err, projects)
	}

	// The last owner stays even when another admin remains.
	if err := s.RemoveOrgMember(ctx, o.ID, "alice"); err == nil {
		t.Fatal("expected conflict removing last owner")
	}
	if _, err := s.SetOrgMemberRole(ctx, o.ID, "alice", OrgRoleAdmin); err == nil {
		t.Fatal("expected conflict demoting last owner")
	}
	if _, err := s.SetOrgMemberRole(ctx, o.ID, "carol", OrgRoleOwner); err != nil {
		t.Fatalf("promote carol to owner: %v", err)
	}
	if err := s.RemoveOrgMember(ctx, o.ID, "alice"); err != nil {
		t.Fatalf("RemoveOrgMember alice after a second owner: %v", err)
	}
	if err := s.RemoveOrgMember(ctx, o.ID, "carol"); err == nil {
		t.Fatal("expected conflict removing last owner")
	}
}

func TestNormalizeOrgRole(t *testing.T) {
	r, err := NormalizeOrgRole("")
	if err != nil || r != OrgRoleMember {
		t.Fatalf("empty = %q %v", r, err)
	}
	r, err = NormalizeOrgRole("admin")
	if err != nil || r != OrgRoleAdmin {
		t.Fatalf("admin = %q %v", r, err)
	}
	if r, err := NormalizeOrgRole("OWNER"); err != nil || r != OrgRoleOwner {
		t.Fatalf("owner = %q %v", r, err)
	}
}
