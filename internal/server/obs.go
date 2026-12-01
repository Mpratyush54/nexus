package server

// obs.go — structured access and MCP logs (log/slog).
//
// Every request produces one "http_request" record when it finishes:
//
//	{"time":"…","level":"INFO","msg":"http_request","request_id":"7K3M9QW2HX4D",
//	 "method":"POST","route":"POST /v1/agent/mcp","status":200,"duration_ms":41,
//	 "bytes":812,"user_id":"…uuid…","agent_id":"opencode","client":"opencode"}
//
// POST /v1/agent/mcp additionally produces one "mcp_request" record with the
// JSON-RPC method, tool name, client name/version (from initialize), how the
// project was supplied, and the JSON-RPC or tool error, so "the agent
// disconnected" and "the tool said 404" reports can be traced by request id.
//
// Never logged: request or response bodies, query strings, tokens, IPs,
// emails. Error text is passed through diagnostics.Redact first.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"central-memory/internal/diagnostics"
)

// NewLogger builds the server's slog logger from the environment:
//
//	LOG_LEVEL   debug | info (default) | warn | error
//	LOG_FORMAT  json (default) | text
func NewLogger(w io.Writer, getenv func(string) string) *slog.Logger {
	if getenv == nil {
		getenv = os.Getenv
	}
	opts := &slog.HandlerOptions{Level: ParseLogLevel(getenv("LOG_LEVEL"))}
	if strings.EqualFold(strings.TrimSpace(getenv("LOG_FORMAT")), "text") {
		return slog.New(slog.NewTextHandler(w, opts))
	}
	return slog.New(slog.NewJSONHandler(w, opts))
}

// ParseLogLevel maps a LOG_LEVEL value to a slog level (info by default).
func ParseLogLevel(v string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	}
	return slog.LevelInfo
}

// slowRequestThreshold is LOG_SLOW_MS (default 2000 ms): finished requests
// slower than this log at WARN with slow=true.
func slowRequestThreshold() time.Duration {
	if v, err := strconv.Atoi(strings.TrimSpace(os.Getenv("LOG_SLOW_MS"))); err == nil && v > 0 {
		return time.Duration(v) * time.Millisecond
	}
	return 2 * time.Second
}

// logger returns the structured logger (slog.Default when unset).
func (s *Server) logger() *slog.Logger {
	if s != nil && s.Logger != nil {
		return s.Logger
	}
	return slog.Default()
}

// statusRecorder captures what the access log needs without buffering the
// response. Hijack and Flush delegate so /ws and streams keep working.
type statusRecorder struct {
	http.ResponseWriter
	status      int
	errMsg      string
	bytes       int64
	wroteHeader bool
	hijacked    bool
	// tee, when set, keeps the first teeMax bytes of the body (MCP only).
	tee    *bytes.Buffer
	teeMax int
}

func (rec *statusRecorder) WriteHeader(status int) {
	if !rec.wroteHeader {
		rec.status = status
		rec.wroteHeader = true
	}
	rec.ResponseWriter.WriteHeader(status)
}

func (rec *statusRecorder) Write(p []byte) (int, error) {
	if !rec.wroteHeader {
		rec.wroteHeader = true
	}
	if rec.tee != nil && rec.tee.Len() < rec.teeMax {
		room := rec.teeMax - rec.tee.Len()
		if room > len(p) {
			room = len(p)
		}
		rec.tee.Write(p[:room])
	}
	n, err := rec.ResponseWriter.Write(p)
	rec.bytes += int64(n)
	return n, err
}

// Hijack delegates to the underlying ResponseWriter so /ws upgrades work
// through withLogging (plain embedding hides http.Hijacker).
func (rec *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hj, ok := rec.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errNoHijacker
	}
	if rec.status == http.StatusOK {
		rec.status = http.StatusSwitchingProtocols
	}
	rec.hijacked = true
	return hj.Hijack()
}

// Flush delegates so streaming handlers keep working through withLogging.
func (rec *statusRecorder) Flush() {
	if f, ok := rec.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap lets http.ResponseController reach the real writer.
func (rec *statusRecorder) Unwrap() http.ResponseWriter { return rec.ResponseWriter }

type obsError string

func (e obsError) Error() string { return string(e) }

const errNoHijacker = obsError("http.ResponseWriter does not implement http.Hijacker")

// mcpPath is the cloud MCP endpoint that gets the extra mcp_request record.
const mcpPath = "/v1/agent/mcp"

// mcpPeekLimit bounds how much of an MCP request body is inspected (the
// handler itself reads at most 1 MiB).
const mcpPeekLimit = 1 << 20

// inFlight counts requests being served (logged at shutdown).
var inFlight atomic.Int64

// InFlightRequests is the number of requests currently being served.
func InFlightRequests() int64 { return inFlight.Load() }

// withLogging writes one structured record per request, also when the
// handler panics (the panic itself is recovered and logged with its stack
// by withRequestID, which wraps this middleware).
func (s *Server) withLogging(next http.Handler) http.Handler {
	slow := slowRequestThreshold()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		inFlight.Add(1)
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		var mcpReq *mcpPeek
		if r.Method == http.MethodPost && r.URL.Path == mcpPath {
			mcpReq = peekMCPRequest(r)
			rec.tee = &bytes.Buffer{}
			rec.teeMax = 64 << 10
		}
		panicked := true
		defer func() {
			inFlight.Add(-1)
			status := rec.status
			if panicked {
				status = http.StatusInternalServerError
			}
			s.logRequest(r, rec, status, time.Since(start), slow, panicked)
			if mcpReq != nil {
				s.logMCP(r, rec, mcpReq, status, time.Since(start))
			}
		}()
		next.ServeHTTP(rec, r)
		panicked = false
	})
}

func (s *Server) logRequest(r *http.Request, rec *statusRecorder, status int, d time.Duration, slow time.Duration, panicked bool) {
	route := r.Pattern
	if route == "" {
		route = "unmatched"
	}
	attrs := []slog.Attr{
		slog.String("request_id", requestIDOf(r)),
		slog.String("method", r.Method),
		slog.String("route", route),
		slog.String("path", r.URL.Path),
		slog.Int("status", status),
		slog.Int64("duration_ms", d.Milliseconds()),
		slog.Int64("bytes", rec.bytes),
	}
	if uid := r.Header.Get("X-Auth-Subject"); uid != "" {
		attrs = append(attrs, slog.String("user_id", uid))
	}
	if aid := r.Header.Get("X-Auth-Agent-ID"); aid != "" {
		attrs = append(attrs, slog.String("agent_id", aid))
	}
	if c := ClientKind(r); c != "" {
		attrs = append(attrs, slog.String("client", c))
	}
	if rec.errMsg != "" {
		attrs = append(attrs, slog.String("err", truncateLog(diagnostics.Redact(rec.errMsg), 300)))
	}
	level := slog.LevelInfo
	long := rec.hijacked || status == http.StatusSwitchingProtocols ||
		strings.Contains(rec.Header().Get("Content-Type"), "text/event-stream")
	switch {
	case panicked:
		level = slog.LevelError
		attrs = append(attrs, slog.Bool("panic", true))
	case status >= 500:
		level = slog.LevelError
	case d >= slow && !long:
		level = slog.LevelWarn
		attrs = append(attrs, slog.Bool("slow", true))
	case status < 400 && (r.URL.Path == "/healthz" || r.URL.Path == "/readyz"):
		// Probes run every few seconds; keep them out of INFO.
		level = slog.LevelDebug
	}
	if long {
		attrs = append(attrs, slog.Bool("stream", true))
	}
	s.logger().LogAttrs(r.Context(), level, "http_request", attrs...)
}

// ClientKind names the calling program from X-Nexus-Agent or the
// User-Agent: opencode, claude-code, codex, cursor, gemini, kimi,
// nexus-desktop, nexus-mcp-proxy, browser, curl, go … or the first
// User-Agent product token (capped). Empty when nothing was sent.
func ClientKind(r *http.Request) string {
	if a := strings.TrimSpace(r.Header.Get("X-Nexus-Agent")); a != "" {
		return truncateLog(sanitizeToken(a), 40)
	}
	ua := strings.ToLower(r.Header.Get("User-Agent"))
	if ua == "" {
		return ""
	}
	for _, k := range []struct{ needle, name string }{
		{"opencode", "opencode"},
		{"claude-code", "claude-code"},
		{"claude", "claude"},
		{"codex", "codex"},
		{"cursor", "cursor"},
		{"gemini", "gemini"},
		{"kimi", "kimi"},
		{"antigravity", "antigravity"},
		{"nexus-mcp-proxy", "nexus-mcp-proxy"},
		{"nexus-desktop", "nexus-desktop"},
		{"nexus", "nexus"},
		{"mozilla", "browser"},
		{"curl", "curl"},
		{"wget", "wget"},
		{"go-http-client", "go"},
		{"node", "node"},
		{"python", "python"},
	} {
		if strings.Contains(ua, k.needle) {
			return k.name
		}
	}
	first := ua
	if i := strings.IndexAny(first, " /"); i > 0 {
		first = first[:i]
	}
	return truncateLog(sanitizeToken(first), 40)
}

// sanitizeToken keeps [A-Za-z0-9._-] so a header cannot inject log fields.
func sanitizeToken(s string) string {
	var b strings.Builder
	for _, c := range s {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '.', c == '_', c == '-':
			b.WriteRune(c)
		}
	}
	return b.String()
}

// mcpPeek is what the access log learns from one JSON-RPC request frame.
type mcpPeek struct {
	Method          string
	ID              string
	Tool            string
	ClientName      string
	ClientVersion   string
	ProtocolVersion string
	ArgsProject     bool // tools/call arguments carried project_id
	Batch           int  // >0 when the body was a JSON array
	Invalid         bool
}

// peekMCPRequest reads the body (bounded) and puts it back for the handler.
func peekMCPRequest(r *http.Request) *mcpPeek {
	p := &mcpPeek{}
	if r.Body == nil {
		return p
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, mcpPeekLimit))
	r.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(raw), r.Body), r.Body}
	if err != nil {
		p.Invalid = true
		return p
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		var frames []json.RawMessage
		if json.Unmarshal(trimmed, &frames) != nil {
			p.Invalid = true
			return p
		}
		p.Batch = len(frames)
		if len(frames) > 0 {
			fillMCPPeek(p, frames[0])
		}
		return p
	}
	fillMCPPeek(p, trimmed)
	return p
}

func fillMCPPeek(p *mcpPeek, raw []byte) {
	var f struct {
		Method string          `json:"method"`
		ID     json.RawMessage `json:"id"`
		Params struct {
			Name            string          `json:"name"`
			Arguments       json.RawMessage `json:"arguments"`
			ProtocolVersion string          `json:"protocolVersion"`
			ClientInfo      struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"clientInfo"`
		} `json:"params"`
	}
	if json.Unmarshal(raw, &f) != nil {
		p.Invalid = true
		return
	}
	p.Method = truncateLog(sanitizeMethod(f.Method), 64)
	if len(f.ID) > 0 && string(f.ID) != "null" {
		p.ID = truncateLog(strings.Trim(string(f.ID), `"`), 40)
	}
	p.Tool = truncateLog(sanitizeToken(f.Params.Name), 64)
	p.ClientName = truncateLog(sanitizeToken(f.Params.ClientInfo.Name), 64)
	p.ClientVersion = truncateLog(sanitizeToken(f.Params.ClientInfo.Version), 32)
	p.ProtocolVersion = truncateLog(sanitizeToken(f.Params.ProtocolVersion), 32)
	if len(f.Params.Arguments) > 0 {
		var args struct {
			ProjectID string `json:"project_id"`
		}
		_ = json.Unmarshal(f.Params.Arguments, &args)
		p.ArgsProject = strings.TrimSpace(args.ProjectID) != ""
	}
}

func sanitizeMethod(s string) string {
	var b strings.Builder
	for _, c := range s {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '.', c == '_', c == '-', c == '/':
			b.WriteRune(c)
		}
	}
	return b.String()
}

// mcpOutcome is what the access log learns from the JSON-RPC answer.
type mcpOutcome struct {
	RPCErrorCode int
	RPCError     string
	ToolError    string
}

func parseMCPOutcome(body []byte) mcpOutcome {
	var out mcpOutcome
	body = bytes.TrimSpace(body)
	if len(body) == 0 || body[0] != '{' {
		return out
	}
	var resp struct {
		Error *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
		Result *struct {
			IsError bool `json:"isError"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if json.Unmarshal(body, &resp) != nil {
		// A truncated tee: fall back to the error envelope's message only.
		return out
	}
	if resp.Error != nil {
		out.RPCErrorCode = resp.Error.Code
		out.RPCError = resp.Error.Message
	}
	if resp.Result != nil && resp.Result.IsError {
		for _, c := range resp.Result.Content {
			if c.Type == "text" && c.Text != "" {
				out.ToolError = c.Text
				break
			}
		}
		if out.ToolError == "" {
			out.ToolError = "tool returned isError"
		}
	}
	return out
}

// logMCP writes the mcp_request record for one POST /v1/agent/mcp.
func (s *Server) logMCP(r *http.Request, rec *statusRecorder, p *mcpPeek, status int, d time.Duration) {
	attrs := []slog.Attr{
		slog.String("request_id", requestIDOf(r)),
		slog.String("rpc_method", p.Method),
		slog.Int("status", status),
		slog.Int64("duration_ms", d.Milliseconds()),
	}
	if p.ID != "" {
		attrs = append(attrs, slog.String("rpc_id", p.ID))
	}
	if p.Tool != "" {
		attrs = append(attrs, slog.String("tool", p.Tool))
	}
	if p.ClientName != "" {
		attrs = append(attrs, slog.String("mcp_client", p.ClientName), slog.String("mcp_client_version", p.ClientVersion))
	}
	if p.ProtocolVersion != "" {
		attrs = append(attrs, slog.String("protocol_version", p.ProtocolVersion))
	}
	if p.Batch > 0 {
		attrs = append(attrs, slog.Int("batch", p.Batch))
	}
	if p.Invalid {
		attrs = append(attrs, slog.Bool("invalid_json", true))
	}
	if uid := r.Header.Get("X-Auth-Subject"); uid != "" {
		attrs = append(attrs, slog.String("user_id", uid))
	}
	agent := firstNonEmpty(r.Header.Get("X-Auth-Agent-ID"), sanitizeToken(r.Header.Get("X-Nexus-Agent")))
	if agent != "" {
		attrs = append(attrs, slog.String("agent", truncateLog(agent, 40)))
	}
	if c := ClientKind(r); c != "" {
		attrs = append(attrs, slog.String("client", c))
	}
	// How the project was supplied: header, tool arguments, or neither (the
	// server then falls back to the caller's only project, if exactly one).
	source := "none"
	switch {
	case strings.TrimSpace(r.Header.Get("X-Nexus-Project")) != "":
		source = "header"
	case p.ArgsProject:
		source = "arguments"
	}
	attrs = append(attrs, slog.String("project_source", source))
	if r.Header.Get("Mcp-Session-Id") != "" {
		attrs = append(attrs, slog.Bool("has_session_id", true))
	}
	level := slog.LevelInfo
	if rec.errMsg != "" {
		attrs = append(attrs, slog.String("err", truncateLog(diagnostics.Redact(rec.errMsg), 300)))
	}
	if rec.tee != nil {
		o := parseMCPOutcome(rec.tee.Bytes())
		if o.RPCError != "" {
			attrs = append(attrs, slog.Int("rpc_error_code", o.RPCErrorCode), slog.String("rpc_error", truncateLog(diagnostics.Redact(o.RPCError), 300)))
		}
		if o.ToolError != "" {
			attrs = append(attrs, slog.String("tool_error", truncateLog(diagnostics.Redact(o.ToolError), 300)))
		}
		if o.RPCError != "" || o.ToolError != "" {
			level = slog.LevelWarn
		}
	}
	if status >= 400 {
		level = slog.LevelWarn
	}
	if status >= 500 {
		level = slog.LevelError
	}
	s.logger().LogAttrs(context.Background(), level, "mcp_request", attrs...)
}
