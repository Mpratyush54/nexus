// Package mcpproxy is the stdio→HTTPS MCP bridge (spec 7.5, D7).
// It forwards each JSON-RPC frame unchanged to POST {base}/v1/agent/mcp.
// No local DB, no cache, no TCP listener — outbound HTTPS only.
//
// Resilience (docs/reliability.md):
//   - stdout carries only JSON-RPC: one compact JSON value per line. Logs go
//     to a rotating file (logging.go), never to stdout.
//   - When the server is unreachable or restarting (deploys, Cloudflare
//     52x, 503 while draining) the proxy retries with backoff for up to
//     RetryBudget, then answers the request with a JSON-RPC error that
//     carries the request's own id, so the host never waits on a reply that
//     will not come and keeps the connection. Notifications never get a
//     reply.
//   - ping is answered locally: the host is checking the proxy, and a slow
//     or restarting server must not make the host drop the connection.
//   - Requests run concurrently (bounded) so one slow tool call does not
//     block every other request behind it.
package mcpproxy

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

const (
	mcpPath      = "/v1/agent/mcp"
	maxScanBytes = 10 * 1024 * 1024
	maxBody      = 8 << 20

	// DefaultRetryBudget is how long one request keeps retrying while the
	// server is unreachable. A deploy restarts the API in about 10 s.
	DefaultRetryBudget = 30 * time.Second
	// DefaultAttemptTimeout bounds one HTTP attempt (slow tools included).
	DefaultAttemptTimeout = 2 * time.Minute
	// maxConcurrent bounds in-flight upstream requests.
	maxConcurrent = 8

	// JSON-RPC error codes used for proxy-side failures.
	codeInternal    = -32603
	codeUnreachable = -32000
	codeParse       = -32700
)

// Config is the cloud MCP endpoint the proxy posts to.
type Config struct {
	// BaseURL is the API root (e.g. https://api-nexus.pratyushes.dev).
	BaseURL string
	// Token is the Bearer credential (NEXUS_TOKEN / CENTRAL_MEMORY_TOKEN).
	Token string
	// ProjectID is sent as X-Nexus-Project when non-empty (NEXUS_PROJECT).
	ProjectID string
	// HTTP is optional; defaults to a shared keep-alive client.
	HTTP *http.Client
	// Log receives operational logs. Nil discards them. It must never be
	// stdout: stdout is the JSON-RPC channel (see OpenLog).
	Log *log.Logger
	// UserAgent identifies the proxy to the server (default nexus-mcp-proxy).
	UserAgent string
	// RetryBudget overrides DefaultRetryBudget (tests use a few ms).
	RetryBudget time.Duration
	// AttemptTimeout overrides DefaultAttemptTimeout.
	AttemptTimeout time.Duration
	// sleep is replaced in tests.
	sleep func(context.Context, time.Duration) error
}

// FromEnv builds Config from the standard Nexus env vars and optional base.
func FromEnv(baseFallback string) Config {
	base := firstNonEmpty(
		os.Getenv("NEXUS_SERVER"),
		os.Getenv("CENTRAL_SERVER_URL"),
		baseFallback,
	)
	return Config{
		BaseURL:   base,
		Token:     firstNonEmpty(os.Getenv("NEXUS_TOKEN"), os.Getenv("CENTRAL_MEMORY_TOKEN"), os.Getenv("CENTRAL_SERVER_TOKEN")),
		ProjectID: strings.TrimSpace(os.Getenv("NEXUS_PROJECT")),
	}
}

var defaultTransport = func() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.MaxIdleConnsPerHost = maxConcurrent
	// Shorter than any proxy's idle timeout, so the proxy never sends a
	// request into a connection the other side is closing.
	t.IdleConnTimeout = 60 * time.Second
	t.ForceAttemptHTTP2 = true
	return t
}()

func (c Config) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Transport: defaultTransport}
}

func (c Config) logf(format string, args ...any) {
	if c.Log != nil {
		c.Log.Printf(format, args...)
	}
}

func (c Config) endpoint() string {
	return strings.TrimSuffix(strings.TrimSpace(c.BaseURL), "/") + mcpPath
}

func (c Config) retryBudget() time.Duration {
	if c.RetryBudget > 0 {
		return c.RetryBudget
	}
	return DefaultRetryBudget
}

func (c Config) attemptTimeout() time.Duration {
	if c.AttemptTimeout > 0 {
		return c.AttemptTimeout
	}
	return DefaultAttemptTimeout
}

// UpstreamError is a failed exchange with the server.
type UpstreamError struct {
	// Status is the HTTP status (0 for transport errors).
	Status int
	// Msg is the server's error message or the transport error.
	Msg string
	// RequestID is the server's X-Request-ID, when it answered.
	RequestID string
	// NotSent is true when the request certainly never reached the API
	// (dial/DNS failure, or an edge status meaning the origin was down), so
	// retrying even a write is safe.
	NotSent bool
	// Retryable is true for transient failures (network, 429, 5xx edge).
	Retryable bool
}

func (e *UpstreamError) Error() string {
	msg := e.Msg
	if e.Status > 0 {
		msg = fmt.Sprintf("server %d: %s", e.Status, e.Msg)
	}
	if e.RequestID != "" {
		msg += " (ref " + e.RequestID + ")"
	}
	return "mcp-proxy: " + msg
}

// Forward POSTs one JSON-RPC frame to /v1/agent/mcp and returns the response
// body. A nil body with nil error means HTTP 202/204 (notification: no
// reply). It makes exactly one attempt; Serve adds retries.
func (c Config) Forward(ctx context.Context, frame []byte) ([]byte, error) {
	base := strings.TrimSpace(c.BaseURL)
	if base == "" {
		return nil, fmt.Errorf("mcp-proxy: server URL is required (NEXUS_SERVER)")
	}
	token := strings.TrimSpace(c.Token)
	if token == "" {
		return nil, fmt.Errorf("mcp-proxy: bearer token is required (NEXUS_TOKEN)")
	}
	actx, cancel := context.WithTimeout(ctx, c.attemptTimeout())
	defer cancel()
	req, err := http.NewRequestWithContext(actx, http.MethodPost, c.endpoint(), bytes.NewReader(frame))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("User-Agent", firstNonEmpty(c.UserAgent, "nexus-mcp-proxy"))
	if pid := strings.TrimSpace(c.ProjectID); pid != "" {
		req.Header.Set("X-Nexus-Project", pid)
	} else {
		for k, v := range workspaceHeaders() {
			req.Header.Set(k, v)
		}
	}
	resp, err := c.client().Do(req)
	if err != nil {
		notSent := isDialError(err)
		return nil, &UpstreamError{Msg: transportMessage(err), NotSent: notSent, Retryable: actx.Err() == nil || notSent}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, &UpstreamError{Msg: "reading answer: " + transportMessage(err), Retryable: actx.Err() == nil}
	}
	if resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusAccepted {
		return nil, nil
	}
	if resp.StatusCode >= 400 {
		return nil, &UpstreamError{
			Status:    resp.StatusCode,
			Msg:       serverMessage(resp.Status, body),
			RequestID: resp.Header.Get("X-Request-ID"),
			NotSent:   notSentStatus(resp.StatusCode),
			Retryable: retryableStatus(resp.StatusCode),
		}
	}
	return body, nil
}

// retryableStatus: rate limited, or the server/edge was unavailable.
func retryableStatus(code int) bool {
	switch code {
	case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout,
		520, 521, 522, 523, 524, 525, 526, 527, 530:
		return true
	}
	return false
}

// notSentStatus: the request was not processed by the API (rate limit
// rejects before work; 503 while draining; Cloudflare 521/522/523/530 mean
// the origin could not be reached at all).
func notSentStatus(code int) bool {
	switch code {
	case http.StatusTooManyRequests, http.StatusServiceUnavailable, 521, 522, 523, 525, 526, 530:
		return true
	}
	return false
}

func isDialError(err error) bool {
	var dns *net.DNSError
	if errors.As(err, &dns) {
		return true
	}
	var op *net.OpError
	if errors.As(err, &op) && op.Op == "dial" {
		return true
	}
	return errors.Is(err, syscall.ECONNREFUSED)
}

func transportMessage(err error) string {
	var dns *net.DNSError
	switch {
	case errors.As(err, &dns):
		return "cannot resolve " + dns.Name + " (offline or DNS problem)"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connection refused (server restarting?)"
	case errors.Is(err, context.DeadlineExceeded):
		return "timed out waiting for the server"
	}
	return err.Error()
}

// serverMessage pulls error.message out of the API's JSON envelope; edge
// HTML pages (Cloudflare) are summarised, never echoed.
func serverMessage(status string, body []byte) string {
	var env struct {
		Error json.RawMessage `json:"error"`
	}
	if json.Unmarshal(body, &env) == nil && len(env.Error) > 0 {
		var inner struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(env.Error, &inner) == nil && inner.Message != "" {
			return inner.Message
		}
		var plain string
		if json.Unmarshal(env.Error, &plain) == nil && plain != "" {
			return plain
		}
	}
	msg := strings.TrimSpace(string(body))
	if msg == "" || strings.HasPrefix(msg, "<") || len(msg) > 300 {
		return status
	}
	return msg
}

// frameInfo is what the proxy needs from one JSON-RPC message.
type frameInfo struct {
	ID       json.RawMessage
	HasID    bool
	Method   string
	Tool     string
	Client   string
	Version  string
	Response bool // a reply to a server→client request (has result/error)
}

func inspect(frame []byte) (frameInfo, error) {
	var f struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Result json.RawMessage `json:"result"`
		Error  json.RawMessage `json:"error"`
		Params struct {
			Name       string `json:"name"`
			ClientInfo struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"clientInfo"`
		} `json:"params"`
	}
	if err := json.Unmarshal(frame, &f); err != nil {
		return frameInfo{}, err
	}
	info := frameInfo{
		ID: f.ID, Method: f.Method, Tool: f.Params.Name,
		Client: f.Params.ClientInfo.Name, Version: f.Params.ClientInfo.Version,
	}
	info.HasID = len(f.ID) > 0 && string(f.ID) != "null"
	info.Response = f.Method == "" && (len(f.Result) > 0 || len(f.Error) > 0)
	return info, nil
}

// safeToRepeat reports whether a method may be re-sent after the server
// might already have processed it. Writes (tools/call) are only retried
// when the request certainly never arrived.
func safeToRepeat(method string) bool {
	switch {
	case method == "initialize", method == "ping", method == "tools/list",
		strings.HasPrefix(method, "resources/"), strings.HasPrefix(method, "prompts/"),
		strings.HasPrefix(method, "notifications/"), method == "logging/setLevel",
		method == "completion/complete":
		return true
	}
	return false
}

// upstream tracks reachability for transition logs.
type upstream struct {
	down      atomic.Bool
	downSince atomic.Int64
}

// forwardWithRetry retries transient failures with jittered exponential
// backoff (250ms → 4s) until the retry budget is spent.
func (c Config) forwardWithRetry(ctx context.Context, frame []byte, info frameInfo, up *upstream) ([]byte, int, error) {
	sleep := c.sleep
	if sleep == nil {
		sleep = sleepCtx
	}
	deadline := time.Now().Add(c.retryBudget())
	backoff := 250 * time.Millisecond
	for attempt := 1; ; attempt++ {
		body, err := c.Forward(ctx, frame)
		if err == nil {
			if up != nil && up.down.CompareAndSwap(true, false) {
				since := time.Unix(0, up.downSince.Load())
				c.logf("INFO mcp-proxy: upstream reachable again after %s", time.Since(since).Round(time.Millisecond))
			}
			return body, attempt, nil
		}
		var ue *UpstreamError
		if !errors.As(err, &ue) || !ue.Retryable || ctx.Err() != nil {
			return nil, attempt, err
		}
		if !ue.NotSent && !safeToRepeat(info.Method) {
			return nil, attempt, err
		}
		if up != nil && up.down.CompareAndSwap(false, true) {
			up.downSince.Store(time.Now().UnixNano())
			c.logf("WARN mcp-proxy: upstream unreachable: %v", err)
		}
		wait := backoff/2 + time.Duration(rand.Int64N(int64(backoff)))
		if time.Now().Add(wait).After(deadline) {
			return nil, attempt, err
		}
		c.logf("INFO mcp-proxy: retry %d for %s in %s: %v", attempt, describe(info), wait.Round(time.Millisecond), err)
		if serr := sleep(ctx, wait); serr != nil {
			return nil, attempt, err
		}
		if backoff < 4*time.Second {
			backoff *= 2
		}
	}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func describe(info frameInfo) string {
	if info.Tool != "" {
		return info.Method + " " + safeField(info.Tool)
	}
	if info.Method == "" {
		return "response"
	}
	return safeField(info.Method)
}

// errorFrame is a JSON-RPC error reply carrying the request's id.
func errorFrame(id json.RawMessage, code int, msg string, data map[string]any) []byte {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	e := map[string]any{"code": code, "message": msg}
	if len(data) > 0 {
		e["data"] = data
	}
	out, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "error": e})
	return out
}

// userMessage turns an upstream failure into a sentence an agent can act on.
func userMessage(err error) (int, string, map[string]any) {
	var ue *UpstreamError
	if !errors.As(err, &ue) {
		return codeInternal, err.Error(), nil
	}
	data := map[string]any{}
	if ue.Status > 0 {
		data["http_status"] = ue.Status
	}
	if ue.RequestID != "" {
		data["request_id"] = ue.RequestID
	}
	switch {
	case ue.Status == http.StatusUnauthorized:
		return codeInternal, "Nexus rejected the token (" + ue.Msg + "). Reconnect the agent from Nexus > Agents.", data
	case ue.Status >= 400 && ue.Status < 500 && ue.Status != http.StatusTooManyRequests:
		return codeInternal, "Nexus: " + ue.Msg, data
	case ue.Retryable:
		return codeUnreachable, "Nexus server is unreachable right now (" + ue.Msg + "); the request was not completed. Try again in a moment.", data
	}
	return codeInternal, "Nexus: " + ue.Msg, data
}

// lineWriter serialises whole lines onto stdout.
type lineWriter struct {
	mu  sync.Mutex
	out *bufio.Writer
	err error
}

func (lw *lineWriter) write(frame []byte) error {
	lw.mu.Lock()
	defer lw.mu.Unlock()
	if lw.err != nil {
		return lw.err
	}
	if _, err := lw.out.Write(append(frame, '\n')); err != nil {
		lw.err = err
		return err
	}
	if err := lw.out.Flush(); err != nil {
		lw.err = err
	}
	return lw.err
}

// compactJSON returns body as one line of JSON, or false when it is not
// JSON (it must never reach stdout then).
func compactJSON(body []byte) ([]byte, bool) {
	var buf bytes.Buffer
	if err := json.Compact(&buf, bytes.TrimSpace(body)); err != nil {
		return nil, false
	}
	return buf.Bytes(), true
}

// Serve reads newline-delimited JSON-RPC from r and writes responses to w.
// It returns on EOF (after in-flight requests are answered) or ctx cancel.
// Empty lines are skipped. Notifications get no reply.
func (c Config) Serve(ctx context.Context, r io.Reader, w io.Writer) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), maxScanBytes)
	lw := &lineWriter{out: bufio.NewWriter(w)}
	up := &upstream{}
	sem := make(chan struct{}, maxConcurrent)
	var wg sync.WaitGroup
	defer wg.Wait()
	c.logf("INFO mcp-proxy: started pid=%d server=%s project=%t", os.Getpid(), strings.TrimSpace(c.BaseURL), strings.TrimSpace(c.ProjectID) != "")

	lines := make(chan []byte)
	scanErr := make(chan error, 1)
	go func() {
		defer close(lines)
		for sc.Scan() {
			line := bytes.TrimSpace(sc.Bytes())
			if len(line) == 0 {
				continue
			}
			cp := append([]byte(nil), line...)
			select {
			case lines <- cp:
			case <-ctx.Done():
				return
			}
		}
		scanErr <- sc.Err()
	}()

	for {
		var line []byte
		var ok bool
		select {
		case <-ctx.Done():
			c.logf("INFO mcp-proxy: stopping: %v", ctx.Err())
			return ctx.Err()
		case line, ok = <-lines:
		}
		if !ok {
			var err error
			select {
			case err = <-scanErr:
			default:
			}
			if err != nil {
				c.logf("WARN mcp-proxy: stdin read failed: %v", err)
				return fmt.Errorf("mcp-proxy stdio read: %w", err)
			}
			c.logf("INFO mcp-proxy: stdin closed, host disconnected")
			return nil
		}
		info, err := inspect(line)
		if err != nil {
			c.logf("WARN mcp-proxy: unparseable frame from host (%d bytes)", len(line))
			if werr := lw.write(errorFrame(nil, codeParse, "parse error: "+err.Error(), nil)); werr != nil {
				return fmt.Errorf("mcp-proxy stdio write: %w", werr)
			}
			continue
		}
		if info.Method == "initialize" {
			c.logf("INFO mcp-proxy: initialize client=%s version=%s", safeField(info.Client), safeField(info.Version))
		}
		if info.Method == "ping" && info.HasID {
			// Answered locally: the host is checking the proxy is alive.
			if werr := lw.write([]byte(`{"jsonrpc":"2.0","id":` + string(info.ID) + `,"result":{}}`)); werr != nil {
				return fmt.Errorf("mcp-proxy stdio write: %w", werr)
			}
			continue
		}
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			return ctx.Err()
		}
		wg.Add(1)
		go func(frame []byte, info frameInfo) {
			defer wg.Done()
			defer func() { <-sem }()
			c.handle(ctx, frame, info, lw, up)
		}(line, info)
	}
}

func (c Config) handle(ctx context.Context, frame []byte, info frameInfo, lw *lineWriter, up *upstream) {
	start := time.Now()
	body, attempts, err := c.forwardWithRetry(ctx, frame, info, up)
	elapsed := time.Since(start).Round(time.Millisecond)
	if err != nil {
		code, msg, data := userMessage(err)
		c.logf("WARN mcp-proxy: %s failed after %s (%d attempts): %v", describe(info), elapsed, attempts, err)
		if !info.HasID || info.Response {
			return // notifications and replies never get an answer
		}
		_ = lw.write(errorFrame(info.ID, code, msg, data))
		return
	}
	if len(body) == 0 {
		c.logf("DEBUG mcp-proxy: %s ok in %s (no reply)", describe(info), elapsed)
		return
	}
	out, ok := compactJSON(body)
	if !ok {
		c.logf("WARN mcp-proxy: %s: server answered non-JSON (%d bytes) in %s", describe(info), len(body), elapsed)
		if info.HasID {
			_ = lw.write(errorFrame(info.ID, codeInternal, "Nexus server sent an unreadable answer; try again", nil))
		}
		return
	}
	level := "INFO"
	if bytes.Contains(out, []byte(`"error":{`)) || bytes.Contains(out, []byte(`"isError":true`)) {
		level = "WARN"
	}
	c.logf("%s mcp-proxy: %s ok in %s attempts=%d bytes=%d", level, describe(info), elapsed, attempts, len(out))
	_ = lw.write(out)
}

func safeField(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == '.' || r == '-' || r == '_' || r == '/' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			b.WriteRune(r)
		}
		if b.Len() >= 64 {
			break
		}
	}
	if b.Len() == 0 {
		return "-"
	}
	return b.String()
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
