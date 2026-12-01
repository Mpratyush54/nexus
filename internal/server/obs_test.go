package server

import (
	"bufio"
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// logRecords decodes the JSON lines written by the slog handler.
func logRecords(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	sc := bufio.NewScanner(bytes.NewReader(buf.Bytes()))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var m map[string]any
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatalf("log line is not JSON: %q: %v", sc.Text(), err)
		}
		out = append(out, m)
	}
	return out
}

func findRecord(recs []map[string]any, msg string) map[string]any {
	for _, r := range recs {
		if r["msg"] == msg {
			return r
		}
	}
	return nil
}

func newLoggedServer(t *testing.T, level slog.Level) (*Server, *bytes.Buffer) {
	t.Helper()
	s := newTestServer()
	var buf bytes.Buffer
	s.Logger = slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: level}))
	return s, &buf
}

func TestAccessLogStructuredFields(t *testing.T) {
	s, buf := newLoggedServer(t, slog.LevelInfo)
	token := loginAs(t, s, "user-1")
	req := httptest.NewRequest(http.MethodGet, "/projects?q=secret-search-text", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("User-Agent", "opencode/0.15.3 ai-sdk")
	req.Header.Set(RequestIDHeader, "edge-req-0001")
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Header().Get(RequestIDHeader) != "edge-req-0001" {
		t.Fatalf("inbound X-Request-ID not propagated: %q", rec.Header().Get(RequestIDHeader))
	}
	r := findRecord(logRecords(t, buf), "http_request")
	if r == nil {
		t.Fatalf("no http_request record: %s", buf.String())
	}
	want := map[string]any{
		"request_id": "edge-req-0001",
		"method":     "GET",
		"route":      "GET /projects",
		"path":       "/projects",
		"user_id":    "user-1",
		"client":     "opencode",
		"status":     float64(rec.Code),
	}
	for k, v := range want {
		if r[k] != v {
			t.Errorf("%s = %v, want %v (record %v)", k, r[k], v, r)
		}
	}
	if _, ok := r["duration_ms"]; !ok {
		t.Error("duration_ms missing")
	}
	if _, ok := r["bytes"]; !ok {
		t.Error("bytes missing")
	}
	if strings.Contains(buf.String(), "secret-search-text") {
		t.Fatal("query string leaked into the access log")
	}
	if strings.Contains(buf.String(), token) {
		t.Fatal("bearer token leaked into the access log")
	}
}

func TestHealthzLogsAtDebugOnly(t *testing.T) {
	s, buf := newLoggedServer(t, slog.LevelInfo)
	rec := doJSON(t, s, http.MethodGet, "/healthz", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("healthz = %d", rec.Code)
	}
	if buf.Len() != 0 {
		t.Fatalf("healthz logged at INFO: %s", buf.String())
	}
	s2, buf2 := newLoggedServer(t, slog.LevelDebug)
	doJSON(t, s2, http.MethodGet, "/healthz", "", nil)
	if findRecord(logRecords(t, buf2), "http_request") == nil {
		t.Fatal("healthz missing at DEBUG")
	}
}

func TestAccessLogRedactsErrorText(t *testing.T) {
	s, buf := newLoggedServer(t, slog.LevelInfo)
	s.Mux.HandleFunc("GET /test-leaky", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusBadGateway, "upstream said Bearer abcdefghijklmnop1234 and nxs_supersecrettoken1 for ops@example.com")
	})
	doJSON(t, s, http.MethodGet, "/test-leaky", "", nil)
	out := buf.String()
	for _, leak := range []string{"abcdefghijklmnop1234", "nxs_supersecrettoken1", "ops@example.com"} {
		if strings.Contains(out, leak) {
			t.Fatalf("log leaked %q: %s", leak, out)
		}
	}
	r := findRecord(logRecords(t, buf), "http_request")
	if r == nil || r["level"] != "ERROR" || r["status"] != float64(502) {
		t.Fatalf("5xx must log at ERROR: %v", r)
	}
}

func TestPanicStillProducesAccessRecord(t *testing.T) {
	s, buf := newLoggedServer(t, slog.LevelInfo)
	s.Mux.HandleFunc("GET /test-panic2", func(http.ResponseWriter, *http.Request) { panic("boom") })
	rec := doJSON(t, s, http.MethodGet, "/test-panic2", "", nil)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status %d", rec.Code)
	}
	recs := logRecords(t, buf)
	acc := findRecord(recs, "http_request")
	if acc == nil || acc["panic"] != true || acc["status"] != float64(500) {
		t.Fatalf("access record for panic: %v", acc)
	}
	p := findRecord(recs, "panic")
	if p == nil || !strings.Contains(p["stack"].(string), "goroutine") {
		t.Fatalf("panic record with stack: %v", p)
	}
}

func TestMCPRequestLogged(t *testing.T) {
	s, buf := newLoggedServer(t, slog.LevelInfo)
	token := loginAs(t, s, "user-mcp")
	post := func(body string, hdr map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/v1/agent/mcp", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, req)
		return rec
	}
	rec := post(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","clientInfo":{"name":"opencode","version":"0.15.3"}}}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("initialize = %d %s", rec.Code, rec.Body.String())
	}
	// The handler still sees the whole body after the log peeked at it.
	if !strings.Contains(rec.Body.String(), `"result"`) {
		t.Fatalf("initialize answer: %s", rec.Body.String())
	}
	m := findRecord(logRecords(t, buf), "mcp_request")
	if m == nil {
		t.Fatalf("no mcp_request record: %s", buf.String())
	}
	for k, v := range map[string]any{
		"rpc_method": "initialize", "rpc_id": "1", "mcp_client": "opencode",
		"mcp_client_version": "0.15.3", "protocol_version": "2025-06-18",
		"project_source": "none", "user_id": "user-mcp", "status": float64(200),
	} {
		if m[k] != v {
			t.Errorf("%s = %v, want %v", k, m[k], v)
		}
	}

	// A project the caller is not a member of: the failure, its status and
	// how the project was supplied are on the record.
	buf.Reset()
	rec = post(`{"jsonrpc":"2.0","id":"a7","method":"tools/call","params":{"name":"memory_search","arguments":{"query":"x","project_id":"not-mine"}}}`, nil)
	m = findRecord(logRecords(t, buf), "mcp_request")
	if m == nil {
		t.Fatalf("no mcp_request record: %s", buf.String())
	}
	if m["tool"] != "memory_search" || m["project_source"] != "arguments" || m["status"] != float64(rec.Code) {
		t.Fatalf("tools/call record: %v (status %d)", m, rec.Code)
	}
	if rec.Code >= 400 && (m["err"] == nil || m["level"] != "WARN") {
		t.Fatalf("failed call must carry err at WARN: %v", m)
	}
	if strings.Contains(buf.String(), token) {
		t.Fatal("token leaked")
	}

	// Header-supplied project.
	buf.Reset()
	post(`{"jsonrpc":"2.0","id":3,"method":"tools/list"}`, map[string]string{"X-Nexus-Project": "p-1"})
	m = findRecord(logRecords(t, buf), "mcp_request")
	if m == nil || m["project_source"] != "header" {
		t.Fatalf("header project: %v", m)
	}
}

func TestParseMCPOutcome(t *testing.T) {
	o := parseMCPOutcome([]byte(`{"jsonrpc":"2.0","id":1,"error":{"code":-32601,"message":"method not found"}}`))
	if o.RPCErrorCode != -32601 || o.RPCError != "method not found" {
		t.Fatalf("rpc error: %+v", o)
	}
	o = parseMCPOutcome([]byte(`{"jsonrpc":"2.0","id":1,"result":{"isError":true,"content":[{"type":"text","text":"project not found"}]}}`))
	if o.ToolError != "project not found" {
		t.Fatalf("tool error: %+v", o)
	}
	o = parseMCPOutcome([]byte(`{"jsonrpc":"2.0","id":1,"result":{"content":[]}}`))
	if o.RPCError != "" || o.ToolError != "" {
		t.Fatalf("success parsed as error: %+v", o)
	}
}

func TestClientKind(t *testing.T) {
	cases := map[string]string{
		"opencode/0.15.3":               "opencode",
		"claude-code/2.1.0 (cli)":       "claude-code",
		"Go-http-client/1.1":            "go",
		"Mozilla/5.0 (Windows NT 10.0)": "browser",
		"codex_cli_rs/0.50.0":           "codex",
		"node":                          "node",
		"weird\nagent/1 injected=\"x\"": "weirdagent", // sanitized, no injection
		"":                              "",
	}
	for ua, want := range cases {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("User-Agent", ua)
		if got := ClientKind(r); got != want {
			t.Errorf("ClientKind(%q) = %q, want %q", ua, got, want)
		}
	}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("X-Nexus-Agent", "kimi")
	if ClientKind(r) != "kimi" {
		t.Fatal("X-Nexus-Agent wins")
	}
}

func TestParseLogLevel(t *testing.T) {
	for in, want := range map[string]slog.Level{"debug": slog.LevelDebug, "WARN": slog.LevelWarn, "error": slog.LevelError, "": slog.LevelInfo, "bogus": slog.LevelInfo} {
		if got := ParseLogLevel(in); got != want {
			t.Errorf("ParseLogLevel(%q) = %v", in, got)
		}
	}
	var buf bytes.Buffer
	l := NewLogger(&buf, func(k string) string {
		if k == "LOG_FORMAT" {
			return "text"
		}
		return ""
	})
	l.Info("hello")
	if !strings.Contains(buf.String(), "msg=hello") {
		t.Fatalf("text format: %q", buf.String())
	}
}
