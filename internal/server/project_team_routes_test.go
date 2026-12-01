package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"central-memory/internal/store"
)

// fakeDirectory maps user id -> email for add-by-email and invite checks.
type fakeDirectory map[string]string

func (f fakeDirectory) GetByEmail(_ context.Context, email string) (*store.User, error) {
	for id, e := range f {
		if strings.EqualFold(e, strings.TrimSpace(email)) {
			return &store.User{ID: id, Username: id, Email: e}, nil
		}
	}
	return nil, store.ErrNotFound
}

func (f fakeDirectory) GetByID(_ context.Context, id string) (*store.User, error) {
	if e, ok := f[id]; ok {
		return &store.User{ID: id, Username: id, Email: e}, nil
	}
	return nil, store.ErrNotFound
}

type teamFixture struct {
	t *testing.T
	s *Server
}

func newTeamFixture(t *testing.T) *teamFixture {
	s := newTestServer()
	s.userDir = fakeDirectory{
		"alice": "alice@acme.dev", "bob": "bob@acme.dev", "carol": "carol@acme.dev",
		"mallory": "mallory@evil.dev",
	}
	return &teamFixture{t: t, s: s}
}

func (f *teamFixture) tok(user string) string { return loginAs(f.t, f.s, user) }

func (f *teamFixture) call(method, path, user string, body any, want int) map[string]any {
	f.t.Helper()
	rec := doJSON(f.t, f.s, method, path, f.tok(user), body)
	if rec.Code != want {
		f.t.Fatalf("%s %s as %s: %d %s (want %d)", method, path, user, rec.Code, rec.Body.String(), want)
	}
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out
}

func errReason(m map[string]any) string {
	e, _ := m["error"].(map[string]any)
	r, _ := e["reason"].(string)
	return r
}

func (f *teamFixture) resolve(user string, body map[string]any) string {
	f.t.Helper()
	out := f.call(http.MethodPost, "/projects/resolve", user, body, http.StatusOK)
	id, _ := out["id"].(string)
	if id == "" {
		f.t.Fatalf("resolve returned no id: %v", out)
	}
	return id
}

func (f *teamFixture) newOrg(owner, name string) string {
	f.t.Helper()
	out := f.call(http.MethodPost, "/orgs", owner, map[string]any{"name": name}, http.StatusCreated)
	return out["id"].(string)
}

const repoURL = "git@github.com:acme/shared.git"

func TestResolveIsScopedToCaller(t *testing.T) {
	f := newTeamFixture(t)
	alice := f.resolve("alice", map[string]any{"canonical_url": repoURL, "root_commit": "R1", "folder_name": "shared"})
	if again := f.resolve("alice", map[string]any{"canonical_url": "https://github.com/acme/shared", "folder_name": "shared"}); again != alice {
		t.Fatalf("same user, same normalized URL: %s vs %s", again, alice)
	}
	// A stranger with the same remote gets their own project — never alice's.
	mallory := f.resolve("mallory", map[string]any{"canonical_url": repoURL, "root_commit": "R1", "folder_name": "shared"})
	if mallory == alice {
		t.Fatal("resolve leaked another account's project")
	}
	f.call(http.MethodGet, "/projects/"+alice+"/members", "mallory", nil, http.StatusForbidden)
	// Root-commit-only and folder-only identities stay scoped too.
	if id := f.resolve("mallory", map[string]any{"root_commit": "R1", "folder_name": "x"}); id == alice {
		t.Fatal("root commit leaked another account's project")
	}
	folderA := f.resolve("alice", map[string]any{"folder_name": "notes"})
	if id := f.resolve("mallory", map[string]any{"folder_name": "notes"}); id == folderA {
		t.Fatal("folder name leaked another account's project")
	}
	// Folder fallback is skipped when the repo has an identity (a folder
	// project a checkout registered is never adopted by another repo).
	f.call(http.MethodPost, "/workspaces/register", "alice", map[string]any{"project_id": folderA, "machine_id": "m0", "path": "/notes"}, http.StatusCreated)
	if id := f.resolve("alice", map[string]any{"canonical_url": "github.com/acme/other", "folder_name": "notes"}); id == folderA {
		t.Fatal("folder fallback used for a repo with a URL")
	}
	// The response carries the caller's role.
	out := f.call(http.MethodPost, "/projects/resolve", "mallory", map[string]any{"canonical_url": repoURL, "folder_name": "shared"}, http.StatusOK)
	if out["my_role"] != store.RoleOwner {
		t.Fatalf("my_role = %v", out["my_role"])
	}
}

func TestResolveTeammateGetsSharedOrgProject(t *testing.T) {
	f := newTeamFixture(t)
	org := f.newOrg("alice", "Acme")
	shared := f.resolve("alice", map[string]any{"canonical_url": repoURL, "folder_name": "shared"})
	f.call(http.MethodPut, "/projects/"+shared+"/org", "alice", map[string]any{"org_id": org}, http.StatusOK)
	// bob already has a personal project for the same repo...
	bobOwn := f.resolve("bob", map[string]any{"canonical_url": repoURL, "folder_name": "shared"})
	if bobOwn == shared {
		t.Fatal("bob resolved alice's personal project before joining")
	}
	f.call(http.MethodPost, "/orgs/"+org+"/members", "alice", map[string]any{"user_id": "bob", "role": "MEMBER"}, http.StatusCreated)
	// ...but once he is in the team, the team project wins.
	if got := f.resolve("bob", map[string]any{"canonical_url": repoURL, "folder_name": "shared"}); got != shared {
		t.Fatalf("teammate resolved %s, want org project %s", got, shared)
	}
	// Org MEMBER works as EDITOR: can write memory and register a workspace.
	f.call(http.MethodPost, "/workspaces/register", "bob", map[string]any{"project_id": shared, "machine_id": "mb", "path": "/b/shared"}, http.StatusCreated)
	f.call(http.MethodPost, "/memory", "bob", map[string]any{"project_id": shared, "key": "k", "content": "a fact long enough to pass validation"}, http.StatusCreated)
	list := f.call(http.MethodGet, "/projects", "bob", nil, http.StatusOK)
	found := false
	for _, raw := range list["items"].([]any) {
		row := raw.(map[string]any)
		if row["id"] == shared {
			found = true
			if row["my_role"] != store.RoleEditor || row["org_name"] != "Acme" || row["org_id"] != org {
				t.Fatalf("list row = %v", row)
			}
			if n, _ := row["member_count"].(float64); n != 2 {
				t.Fatalf("member_count = %v", row["member_count"])
			}
			ws, _ := row["workspaces"].([]any)
			if len(ws) != 1 || ws[0].(map[string]any)["path"] != "/b/shared" {
				t.Fatalf("workspaces = %v", row["workspaces"])
			}
		}
	}
	if !found {
		t.Fatal("org project missing from bob's list")
	}
	// Leaving the team ends implicit access.
	f.call(http.MethodPost, "/orgs/"+org+"/leave", "bob", nil, http.StatusOK)
	f.call(http.MethodGet, "/projects/"+shared+"/members", "bob", nil, http.StatusForbidden)
	if got := f.resolve("bob", map[string]any{"canonical_url": repoURL, "folder_name": "shared"}); got == shared {
		t.Fatal("resolve returned a project bob can no longer open")
	}
}

func TestResolveStickyBinding(t *testing.T) {
	f := newTeamFixture(t)
	created := f.call(http.MethodPost, "/projects", "alice", map[string]any{"display_name": "Chosen"}, http.StatusCreated)
	chosen := created["id"].(string)
	if created["my_role"] != store.RoleOwner {
		t.Fatalf("creator role = %v", created["my_role"])
	}
	// A brand-new repo with no remote or commits: folder fallback.
	first := f.resolve("alice", map[string]any{"folder_name": "fresh", "machine_id": "m1", "path": "/src/fresh"})
	if first == chosen {
		t.Fatal("unexpected match")
	}
	// Attach the folder to the chosen project (re-register the workspace).
	f.call(http.MethodPost, "/workspaces/register", "alice", map[string]any{"project_id": first, "machine_id": "m1", "path": "/src/fresh"}, http.StatusCreated)
	f.call(http.MethodPost, "/workspaces/register", "alice", map[string]any{"project_id": chosen, "machine_id": "m1", "path": "/src/fresh"}, http.StatusCreated)
	// Later the repo gets a remote and commits: the binding keeps it.
	if got := f.resolve("alice", map[string]any{"canonical_url": "github.com/acme/fresh", "root_commit": "C9", "folder_name": "fresh", "machine_id": "m1", "path": "/src/fresh"}); got != chosen {
		t.Fatalf("sticky resolve = %s, want %s", got, chosen)
	}
	// Someone else's binding on the same machine/path is ignored.
	if got := f.resolve("mallory", map[string]any{"folder_name": "fresh", "machine_id": "m1", "path": "/src/fresh"}); got == chosen {
		t.Fatal("sticky binding leaked to another user")
	}
	// Another user cannot rebind alice's workspace row.
	mal := f.resolve("mallory", map[string]any{"folder_name": "mal"})
	f.call(http.MethodPost, "/workspaces/register", "mallory", map[string]any{"project_id": mal, "machine_id": "m1", "path": "/src/fresh"}, http.StatusCreated)
	if got := f.resolve("alice", map[string]any{"folder_name": "fresh", "machine_id": "m1", "path": "/src/fresh"}); got != chosen {
		t.Fatalf("binding hijacked: %s", got)
	}
	// Deleting the project removes the binding: the folder re-resolves fresh.
	f.call(http.MethodDelete, "/projects/"+chosen, "alice", nil, http.StatusOK)
	again := f.resolve("alice", map[string]any{"canonical_url": "github.com/acme/fresh", "folder_name": "fresh", "machine_id": "m1", "path": "/src/fresh"})
	// (It may reuse alice's own never-registered folder project "first"
	// rather than make a third one; it must never be the deleted one.)
	if again == chosen {
		t.Fatalf("after delete resolved the deleted project %s", again)
	}
	if p, err := f.s.Store.GetProject(t.Context(), again); err != nil || p.CreatedBy != "alice" {
		t.Fatalf("after delete resolved %+v %v", p, err)
	}
}

func TestProjectCreateRenameDelete(t *testing.T) {
	f := newTeamFixture(t)
	org := f.newOrg("alice", "Acme")
	f.call(http.MethodPost, "/orgs/"+org+"/members", "alice", map[string]any{"user_id": "bob", "role": "MEMBER"}, http.StatusCreated)
	out := f.call(http.MethodPost, "/projects", "bob", map[string]any{"display_name": "Bob's", "org_id": org}, http.StatusCreated)
	id := out["id"].(string)
	if out["org_name"] != "Acme" || out["my_role"] != store.RoleOwner {
		t.Fatalf("create = %v", out)
	}
	// Not an org member: 403 with a reason.
	if r := errReason(f.call(http.MethodPost, "/projects", "mallory", map[string]any{"display_name": "x", "org_id": org}, http.StatusForbidden)); r != reasonNotOrgMember {
		t.Fatalf("reason = %q", r)
	}
	f.call(http.MethodPost, "/projects", "alice", map[string]any{"display_name": "  "}, http.StatusBadRequest)
	// Rename: project admin via org admin works; a plain member can't.
	f.call(http.MethodPatch, "/projects/"+id, "alice", map[string]any{"display_name": "Renamed"}, http.StatusOK)
	f.call(http.MethodPost, "/orgs/"+org+"/members", "alice", map[string]any{"user_id": "carol", "role": "MEMBER"}, http.StatusCreated)
	if r := errReason(f.call(http.MethodPatch, "/projects/"+id, "carol", map[string]any{"display_name": "Nope"}, http.StatusForbidden)); r != reasonInsufficientRole {
		t.Fatalf("reason = %q", r)
	}
	f.call(http.MethodPatch, "/projects/"+id, "mallory", map[string]any{"display_name": "Nope"}, http.StatusForbidden)
	// Delete: a plain org member can't; the org owner can.
	f.call(http.MethodDelete, "/projects/"+id, "carol", nil, http.StatusForbidden)
	f.call(http.MethodDelete, "/projects/"+id, "alice", nil, http.StatusOK)
	f.call(http.MethodGet, "/projects/"+id+"/members", "bob", nil, http.StatusForbidden)
}

func TestProjectAttachDetach(t *testing.T) {
	f := newTeamFixture(t)
	org := f.newOrg("alice", "Acme")
	f.call(http.MethodPost, "/orgs/"+org+"/members", "alice", map[string]any{"user_id": "bob", "role": "ADMIN"}, http.StatusCreated)
	f.call(http.MethodPost, "/orgs/"+org+"/members", "alice", map[string]any{"user_id": "carol", "role": "MEMBER"}, http.StatusCreated)
	p := f.resolve("carol", map[string]any{"folder_name": "carols"})
	// Not a member of the target org.
	other := f.newOrg("mallory", "Other")
	if r := errReason(f.call(http.MethodPut, "/projects/"+p+"/org", "carol", map[string]any{"org_id": other}, http.StatusForbidden)); r != reasonNotOrgMember {
		t.Fatalf("reason = %q", r)
	}
	f.call(http.MethodPut, "/projects/"+p+"/org", "carol", map[string]any{}, http.StatusBadRequest)
	// Attach through POST /orgs/{id}/projects {project_id}.
	out := f.call(http.MethodPost, "/orgs/"+org+"/projects", "carol", map[string]any{"project_id": p}, http.StatusOK)
	if out["org_id"] != org {
		t.Fatalf("attach = %v", out)
	}
	// bob (org ADMIN) sees and administers it.
	if out := f.call(http.MethodGet, "/projects", "bob", nil, http.StatusOK); !strings.Contains(asJSON(t, out), p) {
		t.Fatal("org admin cannot list attached project")
	}
	// A different org member (EDITOR) may not detach it.
	f.call(http.MethodPost, "/orgs/"+org+"/members", "alice", map[string]any{"user_id": "dave", "role": "MEMBER"}, http.StatusCreated)
	f.call(http.MethodPut, "/projects/"+p+"/org", "dave", map[string]any{"org_id": nil}, http.StatusForbidden)
	// The org admin may make it personal again; carol stays OWNER.
	out = f.call(http.MethodPut, "/projects/"+p+"/org", "bob", map[string]any{"org_id": nil}, http.StatusOK)
	if out["org_id"] != nil && out["org_id"] != "" {
		t.Fatalf("detach = %v", out)
	}
	f.call(http.MethodGet, "/projects/"+p+"/members", "bob", nil, http.StatusForbidden)
	out = f.call(http.MethodPatch, "/projects/"+p, "carol", map[string]any{"display_name": "Still mine"}, http.StatusOK)
	if out["my_role"] != store.RoleOwner {
		t.Fatalf("owner after detach = %v", out["my_role"])
	}
}

func asJSON(t *testing.T, v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestProjectMemberAddByEmailAndInvites(t *testing.T) {
	f := newTeamFixture(t)
	p := f.resolve("alice", map[string]any{"folder_name": "app"})
	// Existing account: added directly with the requested role.
	out := f.call(http.MethodPost, "/projects/"+p+"/members", "alice", map[string]any{"email": "BOB@acme.dev", "role": "VIEWER"}, http.StatusCreated)
	if out["user_id"] != "bob" || out["role"] != store.RoleViewer || out["invited"] != false {
		t.Fatalf("add bob = %v", out)
	}
	// VIEWER cannot invite.
	f.call(http.MethodPost, "/projects/"+p+"/members", "bob", map[string]any{"email": "x@y.dev"}, http.StatusForbidden)
	// No account yet: a project invite with a token.
	out = f.call(http.MethodPost, "/projects/"+p+"/members", "alice", map[string]any{"email": "newbie@acme.dev", "role": "EDITOR"}, http.StatusCreated)
	inv := out["invite"].(map[string]any)
	token, _ := inv["token"].(string)
	if out["invited"] != true || token == "" || inv["email"] != "newbie@acme.dev" {
		t.Fatalf("invite = %v", out)
	}
	list := f.call(http.MethodGet, "/projects/"+p+"/invites", "alice", nil, http.StatusOK)
	if strings.Contains(asJSON(t, list), token) || list["count"].(float64) != 1 {
		t.Fatalf("invite list = %v", list)
	}
	// Wrong account: 403 with a clear reason.
	if r := errReason(f.call(http.MethodPost, "/invites/accept", "mallory", map[string]any{"token": token}, http.StatusForbidden)); r != reasonInviteEmail {
		t.Fatalf("reason = %q", r)
	}
	// The invited person signs up and accepts.
	f.s.userDir.(fakeDirectory)["newbie"] = "Newbie@Acme.dev"
	out = f.call(http.MethodPost, "/invites/accept", "newbie", map[string]any{"token": token}, http.StatusOK)
	if out["kind"] != store.InviteKindProject || out["project_id"] != p || out["role"] != store.RoleEditor {
		t.Fatalf("accept = %v", out)
	}
	f.call(http.MethodPost, "/memory", "newbie", map[string]any{"project_id": p, "key": "k", "content": "a fact long enough to pass validation"}, http.StatusCreated)
	if r := errReason(f.call(http.MethodPost, "/invites/accept", "newbie", map[string]any{"token": token}, http.StatusConflict)); r != reasonInviteUsed {
		t.Fatalf("reuse reason = %q", r)
	}
	// Revoked invites are refused.
	out = f.call(http.MethodPost, "/projects/"+p+"/members", "alice", map[string]any{"email": "late@acme.dev"}, http.StatusCreated)
	late := out["invite"].(map[string]any)
	f.call(http.MethodDelete, "/projects/"+p+"/invites/"+late["id"].(string), "alice", nil, http.StatusOK)
	f.s.userDir.(fakeDirectory)["late"] = "late@acme.dev"
	if r := errReason(f.call(http.MethodPost, "/invites/accept", "late", map[string]any{"token": late["token"]}, http.StatusGone)); r != reasonInviteRevoked {
		t.Fatalf("revoked reason = %q", r)
	}
	if r := errReason(f.call(http.MethodPost, "/invites/accept", "late", map[string]any{"token": "nope"}, http.StatusNotFound)); r != reasonInviteNotFound {
		t.Fatalf("unknown reason = %q", r)
	}
}

func TestOrgMemberByEmailAndUnifiedAccept(t *testing.T) {
	f := newTeamFixture(t)
	org := f.newOrg("alice", "Acme")
	out := f.call(http.MethodPost, "/orgs/"+org+"/members", "alice", map[string]any{"email": "bob@acme.dev"}, http.StatusCreated)
	if out["user_id"] != "bob" || out["role"] != store.OrgRoleMember {
		t.Fatalf("add by email = %v", out)
	}
	out = f.call(http.MethodPost, "/orgs/"+org+"/members", "alice", map[string]any{"email": "zed@acme.dev", "role": "ADMIN"}, http.StatusCreated)
	inv := out["invite"].(map[string]any)
	if out["invited"] != true || inv["token"] == "" {
		t.Fatalf("org invite = %v", out)
	}
	// Email must match; the legacy alias enforces it too.
	if r := errReason(f.call(http.MethodPost, "/orgs/invites/accept", "mallory", map[string]any{"token": inv["token"]}, http.StatusForbidden)); r != reasonInviteEmail {
		t.Fatalf("reason = %q", r)
	}
	f.s.userDir.(fakeDirectory)["zed"] = "zed@acme.dev"
	out = f.call(http.MethodPost, "/invites/accept", "zed", map[string]any{"token": inv["token"]}, http.StatusOK)
	if out["kind"] != store.InviteKindOrg || out["org_id"] != org || out["role"] != store.OrgRoleAdmin || out["org_name"] != "Acme" {
		t.Fatalf("accept = %v", out)
	}
	// Accepting never demotes: an OWNER accepting a MEMBER invite stays OWNER.
	out = f.call(http.MethodPost, "/orgs/"+org+"/invites", "alice", map[string]any{"email": "alice@acme.dev", "role": "MEMBER"}, http.StatusCreated)
	f.call(http.MethodPost, "/invites/accept", "alice", map[string]any{"token": out["token"]}, http.StatusOK)
	if role, _ := f.s.Store.(*store.MemStore).GetOrgMemberRole(t.Context(), org, "alice"); role != store.OrgRoleOwner {
		t.Fatalf("owner demoted to %q", role)
	}
}

func TestOrgRenameDeleteLeave(t *testing.T) {
	f := newTeamFixture(t)
	org := f.newOrg("alice", "Acme")
	f.call(http.MethodPost, "/orgs/"+org+"/members", "alice", map[string]any{"user_id": "bob", "role": "ADMIN"}, http.StatusCreated)
	f.call(http.MethodPost, "/orgs/"+org+"/members", "alice", map[string]any{"user_id": "carol", "role": "MEMBER"}, http.StatusCreated)
	if out := f.call(http.MethodPatch, "/orgs/"+org, "bob", map[string]any{"name": "Acme Inc"}, http.StatusOK); out["name"] != "Acme Inc" {
		t.Fatalf("rename = %v", out)
	}
	f.call(http.MethodPatch, "/orgs/"+org, "carol", map[string]any{"name": "No"}, http.StatusForbidden)
	// The last owner cannot leave.
	if r := errReason(f.call(http.MethodPost, "/orgs/"+org+"/leave", "alice", nil, http.StatusConflict)); r != reasonLastOwner {
		t.Fatalf("reason = %q", r)
	}
	f.call(http.MethodPost, "/orgs/"+org+"/leave", "carol", nil, http.StatusOK)
	f.call(http.MethodPost, "/orgs/"+org+"/leave", "mallory", nil, http.StatusForbidden)
	// Projects survive deletion as their creators' personal projects.
	out := f.call(http.MethodPost, "/projects", "bob", map[string]any{"display_name": "Team thing", "org_id": org}, http.StatusCreated)
	p := out["id"].(string)
	f.call(http.MethodGet, "/projects/"+p+"/members", "alice", nil, http.StatusOK)
	f.call(http.MethodDelete, "/orgs/"+org, "bob", nil, http.StatusForbidden) // ADMIN, not OWNER
	out = f.call(http.MethodDelete, "/orgs/"+org, "alice", nil, http.StatusOK)
	if out["projects_made_personal"].(float64) != 1 {
		t.Fatalf("delete = %v", out)
	}
	f.call(http.MethodGet, "/projects/"+p+"/members", "alice", nil, http.StatusForbidden)
	if out := f.call(http.MethodPatch, "/projects/"+p, "bob", map[string]any{"display_name": "Mine now"}, http.StatusOK); out["org_id"] != nil {
		t.Fatalf("project after org delete = %v", out)
	}
}
