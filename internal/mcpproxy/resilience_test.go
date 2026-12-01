package mcpproxy

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// stdoutLines parses every stdout line as one JSON object; anything that
// is not JSON fails the test (a host would drop the connection).
func stdoutLines(t *testing.T, out []byte) []map[string]any {
	t.Helper()
	var res []map[string]any
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		var m map[string]any
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatalf("non-JSON on stdout: %q", sc.Text())
		}
		res = append(res, m)
	}
	return res
}

func byID(lines []map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, l := range lines {
		b, _ := json.Marshal(l["id"])
		out[string(b)] = l
	}
	return out
}

func echoHandler(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	var req struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
	}
	_ = json.Unmarshal(raw, &req)
	if len(req.ID) == 0 {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":` + string(req.ID) + `,"result":{"method":"` + req.Method + `"}}` + "\n"))
}

func noSleep(context.Context, time.Duration) error { return nil }

// Upstream down for good: every request gets a JSON-RPC error with its own
// id, notifications get nothing, and stdout stays pure JSON.
func TestServeUpstreamDownAnswersWithMatchingIDs(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close() // nothing listens: connection refused

	var logs bytes.Buffer
	cfg := Config{BaseURL: "http://" + addr, Token: "nxs_secret_token_value", RetryBudget: 300 * time.Millisecond,
		Log: log.New(&logs, "", 0), sleep: noSleep}
	in := strings.NewReader(strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"clientInfo":{"name":"opencode","version":"1.0"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":"abc","method":"tools/call","params":{"name":"memory_search","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":9,"method":"ping"}`,
	}, "\n") + "\n")
	var out bytes.Buffer
	if err := cfg.Serve(context.Background(), in, &out); err != nil {
		t.Fatalf("Serve must not fail when upstream is down: %v", err)
	}
	lines := stdoutLines(t, out.Bytes())
	if len(lines) != 3 {
		t.Fatalf("want 3 replies (initialize, tools/call, ping), got %d: %s", len(lines), out.String())
	}
	ids := byID(lines)
	for _, id := range []string{`1`, `"abc"`} {
		r := ids[id]
		if r == nil || r["error"] == nil {
			t.Fatalf("id %s: want JSON-RPC error, got %v", id, r)
		}
		e := r["error"].(map[string]any)
		if e["code"] != float64(codeUnreachable) || !strings.Contains(e["message"].(string), "unreachable") {
			t.Fatalf("id %s: error %v", id, e)
		}
	}
	if ids[`9`] == nil || ids[`9`]["result"] == nil {
		t.Fatalf("ping must be answered locally: %v", ids[`9`])
	}
	if !strings.Contains(logs.String(), "upstream unreachable") || !strings.Contains(logs.String(), "client=opencode") {
		t.Fatalf("logs missing connectivity/initialize lines: %s", logs.String())
	}
	if strings.Contains(logs.String(), "nxs_secret_token_value") {
		t.Fatal("token in logs")
	}
}

// The server restarts (502/503 for a while, as during a deploy): requests
// are retried and succeed once it is back, and recovery is logged.
func TestServeRecoversAfterRestart(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) <= 3 {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("<html>Cloudflare 502</html>"))
			return
		}
		echoHandler(w, r)
	}))
	defer srv.Close()
	var logs bytes.Buffer
	cfg := Config{BaseURL: srv.URL, Token: "t", HTTP: srv.Client(), RetryBudget: 10 * time.Second,
		Log: log.New(&logs, "", 0), sleep: noSleep}
	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}` + "\n")
	var out bytes.Buffer
	if err := cfg.Serve(context.Background(), in, &out); err != nil {
		t.Fatal(err)
	}
	lines := stdoutLines(t, out.Bytes())
	if len(lines) != 1 || lines[0]["result"] == nil {
		t.Fatalf("want recovered result, got %s", out.String())
	}
	if !strings.Contains(logs.String(), "reachable again") {
		t.Fatalf("recovery not logged: %s", logs.String())
	}
	if strings.Contains(out.String(), "<html>") {
		t.Fatal("edge HTML reached stdout")
	}
}

// A write that may have reached the server (502 is ambiguous) is not
// repeated; the agent gets an error instead of a duplicate memory.
func TestToolsCallNotRetriedWhenMaybeProcessed(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()
	cfg := Config{BaseURL: srv.URL, Token: "t", HTTP: srv.Client(), RetryBudget: 5 * time.Second, sleep: noSleep}
	in := strings.NewReader(`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"memory_write"}}` + "\n")
	var out bytes.Buffer
	if err := cfg.Serve(context.Background(), in, &out); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatalf("tools/call sent %d times after an ambiguous 502", calls.Load())
	}
	lines := stdoutLines(t, out.Bytes())
	if len(lines) != 1 || lines[0]["error"] == nil || lines[0]["id"] != float64(5) {
		t.Fatalf("want error for id 5: %s", out.String())
	}
}

// 503 (draining) means not processed: even tools/call is retried.
func TestToolsCallRetriedWhenNotSent(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		echoHandler(w, r)
	}))
	defer srv.Close()
	cfg := Config{BaseURL: srv.URL, Token: "t", HTTP: srv.Client(), RetryBudget: 5 * time.Second, sleep: noSleep}
	in := strings.NewReader(`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"memory_write"}}` + "\n")
	var out bytes.Buffer
	if err := cfg.Serve(context.Background(), in, &out); err != nil {
		t.Fatal(err)
	}
	lines := stdoutLines(t, out.Bytes())
	if calls.Load() != 2 || len(lines) != 1 || lines[0]["result"] == nil {
		t.Fatalf("calls=%d out=%s", calls.Load(), out.String())
	}
}

// 4xx from the API is final: surfaced with the server's message and ref.
func TestServerErrorMessageSurfaced(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Request-ID", "REQ123456789")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":{"code":403,"message":"not a member of this project","request_id":"REQ123456789"}}`))
	}))
	defer srv.Close()
	cfg := Config{BaseURL: srv.URL, Token: "t", HTTP: srv.Client(), sleep: noSleep}
	in := strings.NewReader(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}` + "\n")
	var out bytes.Buffer
	if err := cfg.Serve(context.Background(), in, &out); err != nil {
		t.Fatal(err)
	}
	lines := stdoutLines(t, out.Bytes())
	e := lines[0]["error"].(map[string]any)
	if !strings.Contains(e["message"].(string), "not a member of this project") {
		t.Fatalf("message: %v", e)
	}
	if e["data"].(map[string]any)["request_id"] != "REQ123456789" {
		t.Fatalf("request id: %v", e)
	}
}

// A slow call does not block a fast one behind it.
func TestRequestsRunConcurrently(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if bytes.Contains(raw, []byte(`"slow"`)) {
			<-release
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
		echoHandler(w, r)
	}))
	defer srv.Close()
	defer close(release)
	pr, pw := io.Pipe()
	var mu sync.Mutex
	var out bytes.Buffer
	w := writerFunc(func(p []byte) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		return out.Write(p)
	})
	cfg := Config{BaseURL: srv.URL, Token: "t", HTTP: srv.Client(), sleep: noSleep}
	done := make(chan error, 1)
	go func() { done <- cfg.Serve(context.Background(), pr, w) }()
	_, _ = pw.Write([]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"slow"}}` + "\n"))
	_, _ = pw.Write([]byte(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}` + "\n"))
	deadline := time.Now().Add(5 * time.Second)
	for {
		mu.Lock()
		got := out.String()
		mu.Unlock()
		if strings.Contains(got, `"id":2`) {
			if strings.Contains(got, `"id":1`) {
				t.Fatal("slow call finished first?")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("fast request blocked behind slow one")
		}
		time.Sleep(10 * time.Millisecond)
	}
	release <- struct{}{}
	pw.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(stdoutLines(t, out.Bytes())) != 2 {
		t.Fatalf("want 2 replies: %s", out.String())
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func TestUnparseableFrameGetsParseError(t *testing.T) {
	cfg := Config{BaseURL: "http://127.0.0.1:1", Token: "t", sleep: noSleep}
	var out bytes.Buffer
	if err := cfg.Serve(context.Background(), strings.NewReader("not json\n"), &out); err != nil {
		t.Fatal(err)
	}
	lines := stdoutLines(t, out.Bytes())
	if len(lines) != 1 || lines[0]["error"].(map[string]any)["code"] != float64(codeParse) {
		t.Fatalf("out=%s", out.String())
	}
}

// OpenLog writes to <dir>/mcp-*.log, redacted, and nothing to stdout.
func TestOpenLogWritesFileNotStdout(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("NEXUS_MCP_LOG_DIR", dir)

	// Capture the real stdout while the logger runs.
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	orig := os.Stdout
	os.Stdout = w
	logger, closeLog := OpenLog("test")
	logger.Printf("WARN mcp-proxy: upstream unreachable token=Bearer abcdefghijklmnopqrstu user ops@example.com")
	closeLog()
	os.Stdout = orig
	w.Close()
	leaked, _ := io.ReadAll(r)
	if len(leaked) != 0 {
		t.Fatalf("logger wrote to stdout: %q", leaked)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "mcp-*.log"))
	if len(files) != 1 {
		t.Fatalf("log files: %v", files)
	}
	data, _ := os.ReadFile(files[0])
	text := string(data)
	if !strings.Contains(text, "WARN [mcp] mcp-proxy: upstream unreachable") {
		t.Fatalf("log content: %s", text)
	}
	if strings.Contains(text, "abcdefghijklmnopqrstu") || strings.Contains(text, "ops@example.com") {
		t.Fatalf("log not redacted: %s", text)
	}

	t.Setenv("NEXUS_MCP_LOG", "off")
	l2, c2 := OpenLog("test")
	l2.Printf("INFO nothing")
	c2()
}
