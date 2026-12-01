package daemon

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// fakeTeamsServer answers resolve/register like the teams & projects server:
// resolve returns the folder's sticky binding when one exists.
type fakeTeamsServer struct {
	mu       sync.Mutex
	legacy   bool              // reject machine_id/path like an older server
	denied   map[string]bool   // project ids register refuses (403)
	bindings map[string]string // path -> project id
	resolves []map[string]any
}

func (f *fakeTeamsServer) handler(t *testing.T) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch r.URL.Path {
		case "/projects/resolve":
			f.resolves = append(f.resolves, body)
			if _, ok := body["machine_id"]; ok && f.legacy {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":{"code":400,"message":"invalid JSON body: json: unknown field \"machine_id\""}}`))
				return
			}
			id := "proj-auto"
			if p, _ := body["path"].(string); p != "" && f.bindings[p] != "" {
				id = f.bindings[p]
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "display_name": "Name " + id, "org_name": "Acme", "my_role": "EDITOR"})
		case "/workspaces/register":
			pid, _ := body["project_id"].(string)
			if f.denied[pid] {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"error":{"code":403,"reason":"not_project_member","message":"You don't have access to this project"}}`))
				return
			}
			if p, _ := body["path"].(string); p != "" {
				f.bindings[p] = pid
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"id": "ws-1"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
}

func newAttachDaemon(t *testing.T, url string) *Daemon {
	t.Helper()
	d, err := NewDaemon(t.TempDir(), "local-token")
	if err != nil {
		t.Fatal(err)
	}
	d.ServerURL, d.ServerToken, d.UserID, d.MachineID = url, "tok", "user-1", "machine-1"
	return d
}

func TestRegisterSendsBindingAndKeepsProject(t *testing.T) {
	f := &fakeTeamsServer{denied: map[string]bool{}, bindings: map[string]string{}}
	srv := httptest.NewServer(f.handler(t))
	defer srv.Close()
	d := newAttachDaemon(t, srv.URL)
	if err := d.Register(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	if got := f.resolves[0]; got["machine_id"] != "machine-1" || got["path"] != d.Root {
		t.Fatalf("resolve body = %v", got)
	}
	if p := d.LastProject(); p == nil || p.ID != "proj-auto" || p.OrgName != "Acme" || p.Name() != "Name proj-auto" {
		t.Fatalf("last project = %+v", p)
	}
}

func TestResolveFallsBackForOlderServer(t *testing.T) {
	f := &fakeTeamsServer{legacy: true, denied: map[string]bool{}, bindings: map[string]string{}}
	srv := httptest.NewServer(f.handler(t))
	defer srv.Close()
	d := newAttachDaemon(t, srv.URL)
	p, err := d.ResolveProjectForRoot(t.Context())
	if err != nil || p.ID != "proj-auto" {
		t.Fatalf("resolve = %+v %v", p, err)
	}
	if len(f.resolves) != 2 {
		t.Fatalf("want a retry without binding fields, got %d calls", len(f.resolves))
	}
	if _, ok := f.resolves[1]["machine_id"]; ok {
		t.Fatalf("retry still sent machine_id: %v", f.resolves[1])
	}
}

func TestAttachToProject(t *testing.T) {
	f := &fakeTeamsServer{denied: map[string]bool{"proj-secret": true}, bindings: map[string]string{}}
	srv := httptest.NewServer(f.handler(t))
	defer srv.Close()
	d := newAttachDaemon(t, srv.URL)
	p, err := d.AttachToProject(t.Context(), "", "proj-chosen")
	if err != nil || p.ID != "proj-chosen" || p.Name() != "Name proj-chosen" {
		t.Fatalf("attach = %+v %v", p, err)
	}
	// The server now remembers the binding: plain resolve returns it.
	if id, err := d.ResolveProjectIDForRoot(t.Context()); err != nil || id != "proj-chosen" {
		t.Fatalf("resolve after attach = %q %v", id, err)
	}
	_, err = d.AttachToProject(t.Context(), "", "proj-secret")
	if !IsAccessDenied(err) {
		t.Fatalf("attach without access = %v, want access denied", err)
	}
	if !strings.Contains(err.Error(), "You don't have access") {
		t.Fatalf("error text = %v", err)
	}
}
