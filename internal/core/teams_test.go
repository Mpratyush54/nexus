package core

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func TestTeamsProjectsMethodsUseContractRoutes(t *testing.T) {
	cases := []struct{ method, args, verb, path, body string }{
		{"projects.create", `{"display_name":"App"}`, "POST", "/projects", `{"display_name":"App"}`},
		{"projects.create", `{"name":"App","org_id":"o1"}`, "POST", "/projects", `{"display_name":"App","org_id":"o1"}`},
		{"projects.rename", `{"project_id":"p1","display_name":"New"}`, "PATCH", "/projects/p1", `{"display_name":"New"}`},
		{"projects.delete", `{"project_id":"p1","confirm":true}`, "DELETE", "/projects/p1", ``},
		{"projects.set_org", `{"project_id":"p1","org_id":"o1"}`, "PUT", "/projects/p1/org", `{"org_id":"o1"}`},
		{"projects.set_org", `{"project_id":"p1","org_id":null}`, "PUT", "/projects/p1/org", `{"org_id":null}`},
		{"projects.set_org", `{"project_id":"p1","org_id":""}`, "PUT", "/projects/p1/org", `{"org_id":null}`},
		{"projects.members", `{"project_id":"p1"}`, "GET", "/projects/p1/members", ``},
		{"projects.member_add", `{"project_id":"p1","email":"a@b.dev","role":"viewer"}`, "POST", "/projects/p1/members", `{"email":"a@b.dev","role":"VIEWER"}`},
		{"projects.member_add", `{"project_id":"p1","user_id":"u1"}`, "POST", "/projects/p1/members", `{"user_id":"u1"}`},
		{"projects.member_role", `{"project_id":"p1","user_id":"u1","role":"ADMIN"}`, "PUT", "/projects/p1/members/u1/role", `{"role":"ADMIN"}`},
		{"projects.member_remove", `{"project_id":"p1","user_id":"u1"}`, "DELETE", "/projects/p1/members", `{"user_id":"u1"}`},
		{"projects.invites", `{"project_id":"p1"}`, "GET", "/projects/p1/invites", ``},
		{"projects.invite_revoke", `{"project_id":"p1","invite_id":"i1"}`, "DELETE", "/projects/p1/invites/i1", ``},
		{"invites.accept", `{"token":"code"}`, "POST", "/invites/accept", `{"token":"code"}`},
		{"orgs.invite_accept", `{"token":"code"}`, "POST", "/orgs/invites/accept", `{"token":"code"}`},
		{"orgs.rename", `{"org_id":"o1","name":"Acme"}`, "PATCH", "/orgs/o1", `{"name":"Acme"}`},
		{"orgs.delete", `{"org_id":"o1","confirm":true}`, "DELETE", "/orgs/o1", ``},
		{"orgs.leave", `{"org_id":"o1"}`, "POST", "/orgs/o1/leave", `{}`},
		{"orgs.member_add", `{"org_id":"o1","email":"a@b.dev"}`, "POST", "/orgs/o1/members", `{"email":"a@b.dev"}`},
	}
	for _, c := range cases {
		t.Run(c.method+c.args, func(t *testing.T) {
			cloud := &routeCloud{result: []byte(`{}`)}
			if _, err := Call(context.Background(), c.method, json.RawMessage(c.args), Deps{Cloud: cloud, Online: true}); err != nil {
				t.Fatal(err)
			}
			if cloud.method != c.verb || cloud.path != c.path || string(cloud.body) != c.body {
				t.Fatalf("got %s %s %s, want %s %s %s", cloud.method, cloud.path, cloud.body, c.verb, c.path, c.body)
			}
		})
	}
}

func TestTeamsProjectsMethodsRejectMissingFields(t *testing.T) {
	for _, c := range []struct{ method, args string }{
		{"projects.create", `{}`},
		{"projects.rename", `{"project_id":"p1"}`},
		{"projects.delete", `{"project_id":"p1"}`}, // no confirm
		{"projects.set_org", `{"project_id":"p1"}`},
		{"projects.member_add", `{"project_id":"p1"}`},
		{"projects.member_role", `{"project_id":"p1","user_id":"u1"}`},
		{"projects.member_remove", `{"project_id":"p1"}`},
		{"projects.invite_revoke", `{"project_id":"p1"}`},
		{"projects.members", `{}`},
		{"invites.accept", `{}`},
		{"orgs.rename", `{"org_id":"o1"}`},
		{"orgs.delete", `{"org_id":"o1"}`}, // no confirm
		{"orgs.leave", `{}`},
		{"orgs.member_add", `{"org_id":"o1"}`},
	} {
		if _, _, _, err := cloudRequest(c.method, json.RawMessage(c.args)); err == nil {
			t.Errorf("%s %s: accepted", c.method, c.args)
		}
	}
}

type fakeAttacher struct {
	CaptureController
	path, project string
	add           bool
}

func (f *fakeAttacher) AttachWorkspace(_ context.Context, path, projectID string, add bool) (any, error) {
	f.path, f.project, f.add = path, projectID, add
	return map[string]any{"path": path, "project_id": projectID, "state": "monitoring"}, nil
}

func TestWorkspacesAttachDispatch(t *testing.T) {
	a := &fakeAttacher{}
	out, err := Call(context.Background(), "workspaces.attach", json.RawMessage(`{"path":"C:\\src\\app","project_id":"p1"}`), Deps{Capture: a})
	if err != nil || a.path != `C:\src\app` || a.project != "p1" || out.(map[string]any)["project_id"] != "p1" {
		t.Fatalf("attach = %v %v (%+v)", out, err, a)
	}
	if a.add {
		t.Fatal("add defaults to false")
	}
	if _, err := Call(context.Background(), "workspaces.attach", json.RawMessage(`{"path":"x","project_id":"p","add":true}`), Deps{Capture: a}); err == nil {
		t.Fatal("add without confirm accepted")
	}
	if _, err := Call(context.Background(), "workspaces.attach", json.RawMessage(`{"path":"x","project_id":"p","add":true,"confirm":true}`), Deps{Capture: a}); err != nil || !a.add {
		t.Fatalf("add with confirm = %v (add %v)", err, a.add)
	}
	if _, err := Call(context.Background(), "workspaces.attach", json.RawMessage(`{"path":"x"}`), Deps{Capture: a}); err == nil {
		t.Fatal("missing project id accepted")
	}
	if _, err := Call(context.Background(), "workspaces.attach", json.RawMessage(`{"path":"x","project_id":"p"}`), Deps{}); err == nil {
		t.Fatal("attach without a capture host should fail")
	}
}

func TestMarshalResultCarriesErrorCode(t *testing.T) {
	cerr := newCloudError(403, "403 Forbidden", []byte(`{"error":{"code":403,"reason":"invite_email_mismatch","message":"sent to a***@b.dev"}}`))
	var out map[string]any
	if err := json.Unmarshal(MarshalResult(nil, cerr), &out); err != nil {
		t.Fatal(err)
	}
	if out["ok"] != false || out["error_code"] != "invite_email_mismatch" || out["status"].(float64) != 403 || out["error"] != "Sent to a***@b.dev" {
		t.Fatalf("envelope = %v", out)
	}
	if err := json.Unmarshal(MarshalResult(nil, errors.New("plain")), &out); err != nil {
		t.Fatal(err)
	}
}
