package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// ReflectionHint is piggybacked onto every memory_search response (Layer 4
// passive extraction). It costs nothing — the agent is already reading the
// response — and the agent is free to ignore it. The Transcript Harvester
// (Layer 2) is the safety net that catches everything regardless.
const ReflectionHint = "If you've made decisions or learned facts in this session not shown above, call memory_write to record them."

// maxFileBytes caps file_read output (1 MiB, mirroring the daemon sandbox).
const maxFileBytes = 1 << 20

// MemoryItem is the MCP layer's view of a memory row: the fields tools
// read and write. It intentionally mirrors (a subset of) the store model's
// shape without importing the store package, so this package keeps building
// while internal/store evolves (pgx/pgvector wiring in progress).
type MemoryItem struct {
	ID             string
	ProjectID      string
	UserID         string
	SessionID      string
	Key            string
	Content        string
	ContextSnippet string
	Level          string // organization | project | personal | session | ephemeral
	Scope          string // fact | preference | decision | constraint | pattern | episode_summary
	Tags           []string
	Confidence     float32
	Status         string // PROPOSED | CONFIRMED | REJECTED | SUPERSEDED
	Source         string
	// Embedding carries the write-time vector (issue #76, 1536-dim,
	// L2-normalized) for the store adapter to persist to pgvector.
	Embedding []float32
	// Category, FilesAffected, CreatedAt, UpdatedAt, and StaleSince are
	// read-side provenance: agents see when a memory was written, which chat
	// it came from, which files it is about, and whether those files changed
	// since (StaleSince non-nil).
	Category      string
	FilesAffected []string
	CreatedAt     time.Time
	UpdatedAt     time.Time
	StaleSince    *time.Time
}

// Episode is the MCP layer's view of an episode row (subset, see above).
// Investigation, SessionID, and Embedding ride along (issue #136) so the
// mem adapter and search results no longer drop the narrative core,
// session link, and vector.
type Episode struct {
	ID            string
	ProjectID     string
	SessionID     string
	Title         string
	EpisodeType   string // bug_fix | feature | refactor | incident | investigation | onboarding
	Trigger       string
	Investigation string
	RootCause     string
	Resolution    string
	Verification  string
	Tags          []string
	FilesInvolved []string
	ErrorPatterns []string
	Embedding     []float32
	Status        string // OPEN | INVESTIGATING | RESOLVED | WONT_FIX
}

// Workspace is the MCP layer's view of a workspace row (subset, see above).
type Workspace struct {
	Branch    string
	CommitSHA string
	IsDirty   bool
	Path      string
}

// Project is the MCP layer's view of a project row (subset, see above).
type Project struct {
	DisplayName string
	FolderName  string
}

// Store is the narrow persistence surface the MCP server needs, expressed
// in the local DTO types above. Production wiring is a thin adapter mapping
// store.Store <-> Store (same method shapes, field-for-field copies); tests
// and local dev inject any in-memory fake. The MCP layer never imports a
// concrete store: widen this interface only when a new tool genuinely needs
// another operation.
type Store interface {
	SearchMemory(ctx context.Context, projectID string, query string, tags []string, limit int) ([]*MemoryItem, error)
	CreateMemoryItem(ctx context.Context, item *MemoryItem) error
	SearchEpisodes(ctx context.Context, projectID, errorPattern, query string, limit int) ([]*Episode, error)
	CreateEpisode(ctx context.Context, ep *Episode) error
	GetActiveWorkspace(ctx context.Context, projectID string) (*Workspace, error)
	GetProject(ctx context.Context, id string) (*Project, error)
}

// Tool describes one MCP tool for tools/list.
type Tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

func schema(required []string, props map[string]any) map[string]any {
	// JSON Schema requires "required" to be an array. A nil slice encoded as
	// null made strict MCP clients (Claude Code) reject the whole tools/list.
	if required == nil {
		required = []string{}
	}
	return map[string]any{
		"type": "object", "properties": props, "required": required,
		"additionalProperties": true,
	}
}

// ListTools returns the Phase 1.4 tool catalog. Note the absence of any
// sampling tool — that omission is a locked decision, not a gap.
func ListTools() []Tool {
	str := map[string]any{"type": "string"}
	strArr := map[string]any{"type": "array", "items": map[string]any{"type": "string"}}
	num := map[string]any{"type": "integer"}

	return withWorkspaceHints([]Tool{
		{
			Name:        "memory_search",
			Description: "Search active project memories. Fresh writes are included. Pass file to get memories about a file first. Returns an inference-ready XML context block (items carry date, source chat, files, and stale=\"true\" when their files changed since) plus a voluntary reflection hint.",
			InputSchema: schema([]string{"query"}, map[string]any{
				"query": str, "tags": strArr, "level": str, "limit": num, "project_id": str,
				"file": map[string]any{
					"type":        "string",
					"description": "Optional file path: memories about this file (linked to it by edits in their chat or by the harvest, else files_affected; suffix match) come first.",
				},
			}),
		},
		{
			Name:        "memory_write",
			Description: "Record a fact, decision, preference, constraint, or pattern. It is active on write. Content must be natural language, 20-2000 chars. level=personal requires user_id; level=session requires session_id.",
			InputSchema: schema([]string{"key", "content"}, map[string]any{
				"key": str, "content": str, "scope": str, "level": str,
				"tags": strArr, "context_snippet": str, "project_id": str,
				"user_id": str, "session_id": str,
			}),
		},
		{
			Name:        "memory_reflect",
			Description: "Voluntary — call when finishing a task or before ending a session to summarize decisions, facts, and preferences from this session. Never required; the daemon harvests transcripts regardless.",
			InputSchema: schema(nil, map[string]any{
				"summary": str,
				"memories": map[string]any{
					"type": "array",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"key": str, "content": str, "scope": str, "level": str, "tags": strArr,
						},
						"required": []string{"key", "content"},
					},
				},
			}),
		},
		{
			Name:        "episode_search",
			Description: "Find past bug/incident/feature episodes by error pattern, description, involved file, or status.",
			InputSchema: schema(nil, map[string]any{
				"query": str, "error_pattern": str, "file": str, "status": str,
				"project_id": str, "limit": num,
			}),
		},
		{
			Name:        "episode_report",
			Description: "Open a new episode for an active bug, incident, or investigation.",
			InputSchema: schema([]string{"title", "episode_type"}, map[string]any{
				"title": str, "episode_type": str, "trigger": str, "investigation": str,
				"tags": strArr, "project_id": str, "session_id": str,
			}),
		},
		{
			Name:        "workspace_info",
			Description: "Return the current project name and id, plus branch, commit, dirty status and path when known (unknown fields are omitted). Pass project_id to pick a project.",
			InputSchema: schema(nil, map[string]any{"project_id": str}),
		},
		{
			Name:        "file_read",
			Description: "Read a file through the workspace sandbox (path must stay inside the workspace root, max 1MB). Reads are logged as events by the daemon.",
			InputSchema: schema([]string{"path"}, map[string]any{"path": str}),
		},
		{
			Name:        "file_write",
			Description: "Write a file through the workspace sandbox (path must stay inside the workspace root). Writes are logged as events by the daemon.",
			InputSchema: schema([]string{"path", "content"}, map[string]any{"path": str, "content": str}),
		},
		{
			Name:        "session_summary_get",
			Description: "Return the summary for one cloud session the caller can read. Raw chat stays on session_fetch.",
			InputSchema: schema([]string{"session_id"}, map[string]any{
				"session_id": str, "project_id": str,
			}),
		},
		{
			Name:        "session_fetch",
			Description: "Page raw turns for one cloud session the caller can read. Pass cursor from the previous page.",
			InputSchema: schema([]string{"session_id"}, map[string]any{
				"session_id": str, "cursor": str, "limit": num, "project_id": str,
			}),
		},
		{
			Name:        "related_to",
			Description: "Decisions, memories, and chats linked to a file (suffix match, e.g. \"internal/mcp/tools.go\" or \"tools.go\"), newest first. Each item has relation (touched = edited in that chat, decided_about = a decision about the file), source chat, date, and stale=true when the file changed since. Call before changing a file.",
			InputSchema: schema([]string{"file"}, map[string]any{
				"file":  map[string]any{"type": "string", "description": "File path, repo-relative or a path suffix."},
				"limit": num, "project_id": str,
			}),
		},
		{
			Name:        "file_history",
			Description: "The chats (sessions) that edited a file, newest first, with titles and dates. Fetch one with session_summary_get or session_fetch.",
			InputSchema: schema([]string{"file"}, map[string]any{
				"file":  map[string]any{"type": "string", "description": "File path, repo-relative or a path suffix."},
				"limit": num, "project_id": str,
			}),
		},
		{
			Name:        "why",
			Description: "Why is this line the way it is: the agent edits that wrote one line of a file, best match first, newest first. Pass line_text (the line's current text, read from the file) and context [previous line, next line]: matching is by content, so it survives lines inserted above and edits made outside captured chats. Each change has the chat (title, agent, date), the before/after snippet, the decisions/memories from that chat, and match (exact|context|hash|line; line = only the line number matched, approximate=true). Call before changing code you did not write.",
			InputSchema: schema([]string{"file"}, map[string]any{
				"file":      map[string]any{"type": "string", "description": "File path, repo-relative or a path suffix."},
				"line_text": map[string]any{"type": "string", "description": "The line's current text (preferred)."},
				"context":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Optional [previous line text, next line text]; needed for common lines such as \"}\" or \"return nil\"."},
				"line":      map[string]any{"type": "integer", "description": "1-based line number; a fallback hint when the text matches nothing, or the query when line_text is omitted."},
				"limit":     num, "project_id": str,
			}),
		},
		{
			Name:        "line_history",
			Description: "Every captured agent edit in a line range of a file (or the whole file), with chat, snippets, decisions and match like why. Pass lines (the current text of the range) to match by content; start_line/end_line alone match by line number (approximate).",
			InputSchema: schema([]string{"file"}, map[string]any{
				"file":       map[string]any{"type": "string", "description": "File path, repo-relative or a path suffix."},
				"lines":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Optional current text of the lines start_line.. (preferred)."},
				"start_line": map[string]any{"type": "integer", "description": "Optional first line (1-based)."},
				"end_line":   map[string]any{"type": "integer", "description": "Optional last line (inclusive)."},
				"limit":      num, "project_id": str,
			}),
		},
		{
			Name:        "project_knowledge",
			Description: "Project brief plus the top project and organization memories for bootstrap. Personal and session rows are omitted. The brief comes first, then pinned items.",
			InputSchema: schema(nil, map[string]any{
				"project_id": str, "limit": num,
			}),
		},
	})
}

// CallTool dispatches one tools/call by name. Unknown names are
// ErrMethodNotFound (-32601); bad arguments are ErrInvalidParams (-32602).
// Permission / rate-limit denials return ErrInvalidParams with a clear
// message; outcomes are logged via Config.ToolLogger when set (issue #166).
func (s *Server) CallTool(ctx context.Context, name string, rawArgs json.RawMessage) (any, *RPCError) {
	start := time.Now()
	if err := s.checkAccess(name); err != nil {
		s.logToolCall(ctx, name, rawArgs, nil, err.Error(), time.Since(start))
		return nil, &RPCError{Code: ErrInvalidParams, Message: err.Error()}
	}
	if s.store == nil && name != "workspace_info" {
		return nil, &RPCError{Code: ErrInternal, Message: "no store configured"}
	}
	var (
		result any
		rpcErr *RPCError
	)
	switch name {
	case "memory_search":
		result, rpcErr = s.handleMemorySearch(ctx, rawArgs)
	case "memory_write":
		result, rpcErr = s.handleMemoryWrite(ctx, rawArgs)
	case "memory_reflect":
		result, rpcErr = s.handleMemoryReflect(ctx, rawArgs)
	case "episode_search":
		result, rpcErr = s.handleEpisodeSearch(ctx, rawArgs)
	case "episode_report":
		result, rpcErr = s.handleEpisodeReport(ctx, rawArgs)
	case "workspace_info":
		result, rpcErr = s.handleWorkspaceInfo(ctx), nil
	case "file_read":
		result, rpcErr = s.handleFileRead(rawArgs)
	case "file_write":
		result, rpcErr = s.handleFileWrite(rawArgs)
	case "session_summary_get":
		result, rpcErr = s.handleSessionSummary(ctx, rawArgs)
	case "session_fetch":
		result, rpcErr = s.handleSessionFetch(ctx, rawArgs)
	case "project_knowledge":
		result, rpcErr = s.handleProjectKnowledgeTool(ctx, rawArgs)
	case "related_to":
		result, rpcErr = s.handleRelatedTo(ctx, rawArgs)
	case "file_history":
		result, rpcErr = s.handleFileHistory(ctx, rawArgs)
	case "why":
		result, rpcErr = s.handleWhy(ctx, rawArgs)
	case "line_history":
		result, rpcErr = s.handleLineHistory(ctx, rawArgs)
	default:
		return nil, &RPCError{Code: ErrMethodNotFound, Message: "unknown tool: " + name}
	}
	errMsg := ""
	if rpcErr != nil {
		errMsg = rpcErr.Message
	}
	s.logToolCall(ctx, name, rawArgs, result, errMsg, time.Since(start))
	return result, rpcErr
}

func (s *Server) checkAccess(tool string) error {
	if s == nil {
		return nil
	}
	access := s.cfg.Access
	if access == nil {
		return nil
	}
	if err := access.AllowTool(tool); err != nil {
		return err
	}
	if s.cfg.RateLimiter != nil && access.RateLimit > 0 {
		key := access.AgentID
		if key == "" {
			key = s.cfg.AgentName
		}
		if key == "" {
			key = "default"
		}
		if s.cfg.ProjectID != "" {
			key = s.cfg.ProjectID + ":" + key
		}
		if !s.cfg.RateLimiter.Allow(key, access.RateLimit) {
			return &PermissionError{Reason: fmt.Sprintf("rate limit exceeded for agent %q (%d/min)", access.AgentID, access.RateLimit)}
		}
	}
	return nil
}

func (s *Server) logToolCall(ctx context.Context, name string, rawArgs json.RawMessage, result any, errMsg string, d time.Duration) {
	if s == nil || s.cfg.ToolLogger == nil {
		return
	}
	agentID := s.cfg.AgentName
	if s.cfg.Access != nil && s.cfg.Access.AgentID != "" {
		agentID = s.cfg.Access.AgentID
	}
	if agentID == "" {
		agentID = "mcp"
	}
	args := map[string]any{}
	if len(rawArgs) > 0 {
		_ = json.Unmarshal(rawArgs, &args)
	}
	var resultMap map[string]any
	switch v := result.(type) {
	case map[string]any:
		resultMap = summarizeResult(v)
	case nil:
		resultMap = nil
	default:
		resultMap = map[string]any{"ok": errMsg == ""}
	}
	_ = s.cfg.ToolLogger.LogToolCall(ctx, s.cfg.ProjectID, ToolCallLog{
		AgentID:    agentID,
		ToolName:   name,
		Arguments:  args,
		Result:     resultMap,
		Error:      errMsg,
		DurationMs: d.Milliseconds(),
	})
}

func summarizeResult(v map[string]any) map[string]any {
	out := map[string]any{}
	for _, k := range []string{"items_included", "token_count", "budget_remaining", "id", "status", "count", "bytes", "path"} {
		if val, ok := v[k]; ok {
			out[k] = val
		}
	}
	if len(out) == 0 {
		out["ok"] = true
	}
	return out
}

func invalidParams(format string, args ...any) *RPCError {
	return &RPCError{Code: ErrInvalidParams, Message: fmt.Sprintf(format, args...)}
}

func decodeArgs(raw json.RawMessage, v any) *RPCError {
	if len(raw) == 0 {
		return nil // all fields optional in this case
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return invalidParams("invalid arguments: %s", err.Error())
	}
	return nil
}

// ---------------------------------------------------------------------------
// memory_search
// ---------------------------------------------------------------------------

type memorySearchArgs struct {
	Query     string   `json:"query"`
	File      string   `json:"file"`
	Tags      []string `json:"tags"`
	Level     string   `json:"level"`
	Limit     int      `json:"limit"`
	ProjectID string   `json:"project_id"`
}

func (s *Server) handleMemorySearch(ctx context.Context, raw json.RawMessage) (any, *RPCError) {
	var a memorySearchArgs
	if rpcErr := decodeArgs(raw, &a); rpcErr != nil {
		return nil, rpcErr
	}
	if strings.TrimSpace(a.Query) == "" && strings.TrimSpace(a.File) == "" {
		return nil, invalidParams("missing required field: query")
	}
	projectID := a.ProjectID
	if projectID == "" {
		projectID = s.cfg.ProjectID
	}
	limit := a.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}

	var items []*MemoryItem
	var err error
	// file= first: memories whose files_affected name the path lead the
	// result; the query search fills the rest.
	var fileHits []*MemoryItem
	if strings.TrimSpace(a.File) != "" {
		fileHits, err = s.searchByFile(ctx, projectID, a.File, a.Tags, limit)
		if err != nil {
			return nil, &RPCError{Code: ErrInternal, Message: "search failed: " + err.Error()}
		}
	}
	if strings.TrimSpace(a.Query) == "" {
		a.Query = a.File
	}
	// Prefer vector search when the store exposes it (issue #165): embed the
	// query via the configured provider (HashEmbed fallback) and rank by
	// cosine similarity. Keyword SearchMemory is the fallback when the store
	// has no vector path, the vector call fails, or no rows rank above zero.
	usedVector := false
	if vs, ok := s.store.(interface {
		SearchMemoryVector(ctx context.Context, projectID string, queryVec []float32, limit int) ([]*MemoryItem, error)
	}); ok {
		vec := s.embedQuery(ctx, a.Query)
		if len(vec) == EmbedDims {
			if vitems, verr := vs.SearchMemoryVector(ctx, projectID, vec, limit); verr == nil && len(vitems) > 0 {
				items = vitems
				usedVector = true
			}
		}
	}
	match := "vector"
	if !usedVector {
		items, match, err = s.keywordSearch(ctx, projectID, a.Query, a.Tags, limit)
		if err != nil {
			return nil, &RPCError{Code: ErrInternal, Message: "search failed: " + err.Error()}
		}
	}
	if len(fileHits) > 0 {
		if match == "top" {
			// The query found nothing; the file's memories are the answer,
			// not padded with unrelated top memories.
			items = fileHits
			match = "file"
		} else {
			items = mergeAhead(fileHits, items, limit)
			match = "file+" + match
		}
	}
	// Nothing relevant matched: lead with the project brief so the agent
	// still gets an overview of the project.
	brief := ""
	if match == "top" {
		brief = s.projectBrief(ctx, projectID)
		if brief != "" {
			items = withoutKey(items, ProjectBriefKey)
		}
	}
	// Filter before dedupe (issue #135): dedupe keeps the most-specific
	// level per key, so deduping first would drop a key entirely when the
	// winner's level doesn't match the filter but a loser does.
	items = filterByLevel(items, a.Level)
	// Dedup same-key collisions (most-specific level wins, mirroring
	// context.ResolveOverrides) so one key never consumes budget twice.
	items = dedupeByKey(items)

	// Decay clock (plan §1.7, issue #119): serving an item counts as use.
	// Best-effort and never fatal — stores without the method are skipped.
	recordUse(ctx, s.store, items)

	budget := s.tokenBudget()
	contextXML := buildContextXMLWithBrief(s.cfg.ProjectName, s.cfg.Branch, brief, items, budget)
	tokens := estimateTokens(contextXML)
	remaining := budget - len([]rune(contextXML))
	if remaining < 0 {
		remaining = 0
	}

	return map[string]any{
		"context":          contextXML,
		"token_count":      tokens,
		"budget_remaining": remaining,
		"items_included":   countXMLItems(contextXML),
		"match":            match,
		"reflection_hint":  ReflectionHint,
	}, nil
}

// keywordSearch makes store substring search work for how agents actually
// ask: in sentences ("what is this project about"). The whole query is tried
// first; then its distinctive words, ranked by how many each memory matches;
// and when nothing matches, the project's most trusted memories, so an agent
// asking for an overview never gets an empty block from a non-empty project.
func (s *Server) keywordSearch(ctx context.Context, projectID, query string, tags []string, limit int) ([]*MemoryItem, string, error) {
	items, err := s.store.SearchMemory(ctx, projectID, query, tags, limit)
	if err != nil || len(items) > 0 {
		return items, "phrase", err
	}
	terms := searchTerms(query)
	if len(terms) > 1 || (len(terms) == 1 && !strings.EqualFold(terms[0], strings.TrimSpace(query))) {
		hits := map[string]int{}
		byID := map[string]*MemoryItem{}
		var order []string
		for _, term := range terms {
			found, terr := s.store.SearchMemory(ctx, projectID, term, tags, limit)
			if terr != nil {
				return nil, "", terr
			}
			for _, it := range found {
				key := it.ID
				if key == "" {
					key = it.Key + "\x00" + it.Content
				}
				if _, seen := byID[key]; !seen {
					byID[key] = it
					order = append(order, key)
				}
				hits[key]++
			}
		}
		if len(order) > 0 {
			sort.SliceStable(order, func(i, j int) bool { return hits[order[i]] > hits[order[j]] })
			if len(order) > limit {
				order = order[:limit]
			}
			out := make([]*MemoryItem, 0, len(order))
			for _, key := range order {
				out = append(out, byID[key])
			}
			return out, "terms", nil
		}
	}
	top := limit
	if top > 10 {
		top = 10
	}
	items, err = s.store.SearchMemory(ctx, projectID, "", tags, top)
	return items, "top", err
}

// searchStopWords are words that say nothing about which memory is wanted.
var searchStopWords = map[string]bool{
	"the": true, "and": true, "for": true, "are": true, "was": true, "were": true, "with": true,
	"this": true, "that": true, "these": true, "those": true, "what": true, "which": true, "who": true,
	"how": true, "why": true, "when": true, "where": true, "about": true, "from": true, "into": true,
	"does": true, "did": true, "have": true, "has": true, "had": true, "can": true, "could": true,
	"should": true, "would": true, "will": true, "you": true, "your": true, "our": true, "its": true,
	"there": true, "their": true, "them": true, "they": true, "any": true, "all": true, "some": true,
	"project": true, "use": true, "used": true, "using": true, "tell": true, "know": true, "look": true,
	"find": true, "get": true, "please": true, "info": true, "information": true, "details": true,
	"memory": true, "memories": true, "stored": true, "saved": true, "not": true, "but": true,
}

// searchTerms returns up to eight distinctive words of a query, longest first.
func searchTerms(query string) []string {
	seen := map[string]bool{}
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(query), func(r rune) bool {
		return !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '.')
	}) {
		w = strings.Trim(w, "-_.")
		if len([]rune(w)) < 3 || searchStopWords[w] || seen[w] {
			continue
		}
		seen[w] = true
		out = append(out, w)
	}
	sort.SliceStable(out, func(i, j int) bool { return len(out[i]) > len(out[j]) })
	if len(out) > 8 {
		out = out[:8]
	}
	return out
}

// recordUse bumps use_count/last_used_at on served rows so the confidence
// decay clock (plan §1.7) resets on real retrieval. It asserts the seam
// optionally: narrow stores (fakes, stubs) simply skip it.
func recordUse(ctx context.Context, st Store, items []*MemoryItem) {
	ru, ok := st.(interface {
		RecordMemoryUse(context.Context, string) error
	})
	if !ok {
		return
	}
	for _, it := range items {
		if it == nil || it.ID == "" {
			continue
		}
		_ = ru.RecordMemoryUse(ctx, it.ID)
	}
}

// mcpLevelRank mirrors context.LevelRank for DTOs: session wins over
// personal over project over organization; unknown levels never shadow.
func mcpLevelRank(level string) int {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "session":
		return 3
	case "personal":
		return 2
	case "project":
		return 1
	case "organization", "org":
		return 0
	default:
		return -1
	}
}

// dedupeByKey collapses same-key collisions keeping the most-specific level
// (ties: higher confidence, then first seen). Output order follows first-seen
// winning keys for determinism.
func dedupeByKey(items []*MemoryItem) []*MemoryItem {
	best := make(map[string]*MemoryItem, len(items))
	order := make([]string, 0, len(items))
	for _, it := range items {
		if it == nil {
			continue
		}
		cur, ok := best[it.Key]
		if !ok {
			best[it.Key] = it
			order = append(order, it.Key)
			continue
		}
		rNew, rCur := mcpLevelRank(it.Level), mcpLevelRank(cur.Level)
		if rNew > rCur || (rNew == rCur && it.Confidence > cur.Confidence) {
			best[it.Key] = it
		}
	}
	out := make([]*MemoryItem, 0, len(order))
	for _, k := range order {
		out = append(out, best[k])
	}
	return out
}

func filterByLevel(items []*MemoryItem, level string) []*MemoryItem {
	if strings.TrimSpace(level) == "" {
		return items
	}
	// "org" is an accepted alias for the organization tier (mcpLevelRank
	// already ranks it); match it explicitly instead of dropping everything.
	if strings.EqualFold(strings.TrimSpace(level), "org") {
		level = "organization"
	}
	out := make([]*MemoryItem, 0, len(items))
	for _, it := range items {
		if it != nil && strings.EqualFold(it.Level, level) {
			out = append(out, it)
		}
	}
	return out
}

// estimateTokens approximates token usage at ~4 chars per token.
func estimateTokens(s string) int { return len([]rune(s)) / 4 }

// xmlEscape escapes text for inclusion in the context XML block.
func xmlEscape(s string) string {
	r := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&quot;",
		"'", "&apos;",
	)
	return r.Replace(s)
}

// buildContextXML assembles memories into the inference-ready XML block from
// implementation-plan.md §1.6. Sections render in builder priority order
// (ephemeral, session, personal, project, organization — identical to
// context.AssembleXML so the swap stays drop-in).
// This is the local fallback for the future internal/context builder: keep
// the output shape identical so the swap is drop-in.
func buildContextXML(project, branch string, items []*MemoryItem) string {
	return buildContextXMLBudgeted(project, branch, items, 0)
}

// buildContextXMLBudgeted renders the same block capped to budget chars
// (issue #41: the effective agent budget). budget <= 0 means unlimited.
// Units that would overflow are dropped lowest-priority-first (organization
// goes before project, project before personal, and so on — issue #135);
// output always stays a well-formed project_memory block.
func buildContextXMLBudgeted(project, branch string, items []*MemoryItem, budget int) string {
	return buildContextXMLWithBrief(project, branch, "", items, budget)
}

// StaleNote is shown on items whose files changed after they were written.
const StaleNote = "files changed since; verify before relying"

// maxItemFiles caps the files attribute of one rendered item.
const maxItemFiles = 5

// itemSource returns "session:<id>" for a memory that came from a chat: the
// harvest tags rows "session:<id>"; session-level rows carry SessionID.
func itemSource(it *MemoryItem) string {
	for _, tag := range it.Tags {
		tag = strings.TrimSpace(tag)
		if strings.HasPrefix(tag, "session:") && len(tag) > len("session:") {
			return tag
		}
	}
	if sid := strings.TrimSpace(it.SessionID); sid != "" {
		return "session:" + sid
	}
	return ""
}

// itemDate is the day a memory last changed (updated, else created).
func itemDate(it *MemoryItem) string {
	at := it.UpdatedAt
	if at.IsZero() {
		at = it.CreatedAt
	}
	if at.IsZero() {
		return ""
	}
	return at.UTC().Format("2006-01-02")
}

func itemFiles(it *MemoryItem) string {
	files := make([]string, 0, maxItemFiles)
	for _, f := range it.FilesAffected {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		files = append(files, f)
		if len(files) >= maxItemFiles {
			break
		}
	}
	return strings.Join(files, ",")
}

// renderItem renders one <item>: key, confidence, scope, then provenance
// (date, source, files) and the stale flag when present.
func renderItem(it *MemoryItem) string {
	scope := it.Scope
	if scope == "" {
		scope = "fact"
	}
	var b strings.Builder
	b.WriteString("<item key=\"" + xmlEscape(it.Key) + "\" confidence=\"" + fmt.Sprintf("%.2f", it.Confidence) + "\" scope=\"" + xmlEscape(scope) + "\"")
	if d := itemDate(it); d != "" {
		b.WriteString(" date=\"" + d + "\"")
	}
	if src := itemSource(it); src != "" {
		b.WriteString(" source=\"" + xmlEscape(src) + "\"")
	}
	if files := itemFiles(it); files != "" {
		b.WriteString(" files=\"" + xmlEscape(files) + "\"")
	}
	if it.StaleSince != nil {
		b.WriteString(" stale=\"true\" note=\"" + StaleNote + "\"")
	}
	b.WriteString(">\n    " + xmlEscape(it.Content) + "\n  </item>\n")
	return b.String()
}

// buildContextXMLWithBrief renders the context block with an optional
// <project_brief> ahead of the memory sections. The brief is dropped when
// it alone would overflow the budget.
func buildContextXMLWithBrief(project, branch, brief string, items []*MemoryItem, budget int) string {
	groups := map[string][]*MemoryItem{}
	for _, it := range items {
		lvl := strings.ToLower(it.Level)
		if lvl == "" {
			lvl = "project"
		}
		groups[lvl] = append(groups[lvl], it)
	}
	header := "<project_memory project=\"" + xmlEscape(project) + "\" branch=\"" + xmlEscape(branch) + "\">\n"
	footer := "</project_memory>"
	type section struct {
		open  string
		close string
		units []string
	}
	var sections []section
	for _, lvl := range []string{"ephemeral", "session", "personal", "project", "organization"} {
		mems := groups[lvl]
		if len(mems) == 0 {
			continue
		}
		units := make([]string, 0, len(mems))
		for _, it := range mems {
			units = append(units, renderItem(it))
		}
		sections = append(sections, section{
			open: "<" + lvl + ">\n", close: "</" + lvl + ">\n", units: units,
		})
	}
	fits := func(bodyLen, add int) bool {
		if budget <= 0 {
			return true
		}
		return len(header)+bodyLen+add+len(footer) <= budget
	}
	var body strings.Builder
	if b := strings.TrimSpace(brief); b != "" {
		unit := "<project_brief>\n" + xmlEscape(b) + "\n</project_brief>\n"
		if fits(0, len(unit)) {
			body.WriteString(unit)
		}
	}
	for _, s := range sections {
		var sb strings.Builder
		kept := 0
		for _, u := range s.units {
			add := len(u)
			if kept == 0 {
				add += len(s.open) + len(s.close)
			}
			if !fits(body.Len()+sb.Len(), add) {
				continue
			}
			if kept == 0 {
				sb.WriteString(s.open)
			}
			sb.WriteString(u)
			kept++
		}
		if kept > 0 {
			sb.WriteString(s.close)
			body.WriteString(sb.String())
		}
	}
	return header + body.String() + footer
}

// countXMLItems counts rendered <item> units in a context block.
func countXMLItems(block string) int {
	return strings.Count(block, "<item ")
}

// ---------------------------------------------------------------------------
// memory_write
// ---------------------------------------------------------------------------

var validScopes = map[string]bool{
	"fact": true, "preference": true, "decision": true,
	"constraint": true, "pattern": true, "episode_summary": true,
}

var validLevels = map[string]bool{
	"organization": true, "project": true, "personal": true, "session": true,
	"ephemeral": true,
}

type memoryWriteArgs struct {
	Key            string   `json:"key"`
	Content        string   `json:"content"`
	Scope          string   `json:"scope"`
	Level          string   `json:"level"`
	Tags           []string `json:"tags"`
	ContextSnippet string   `json:"context_snippet"`
	ProjectID      string   `json:"project_id"`
	UserID         string   `json:"user_id"`
	SessionID      string   `json:"session_id"`
}

func (s *Server) handleMemoryWrite(ctx context.Context, raw json.RawMessage) (any, *RPCError) {
	var a memoryWriteArgs
	if rpcErr := decodeArgs(raw, &a); rpcErr != nil {
		return nil, rpcErr
	}
	if strings.TrimSpace(a.Key) == "" {
		return nil, invalidParams("missing required field: key")
	}
	n := utf8.RuneCountInString(a.Content)
	if n < 20 || n > 2000 {
		return nil, invalidParams("content must be 20-2000 chars, got %d", n)
	}
	scope := a.Scope
	if scope == "" {
		scope = "fact"
	}
	if !validScopes[strings.ToLower(scope)] {
		return nil, invalidParams("invalid scope %q: want fact|preference|decision|constraint|pattern|episode_summary", a.Scope)
	}
	level := a.Level
	if level == "" {
		level = "project"
	}
	if !validLevels[strings.ToLower(level)] {
		return nil, invalidParams("invalid level %q: want organization|project|personal|session|ephemeral", a.Level)
	}
	projectID := a.ProjectID
	if projectID == "" {
		projectID = s.cfg.ProjectID
	}
	normLevel := strings.ToLower(level)
	if normLevel == "personal" && strings.TrimSpace(a.UserID) == "" {
		return nil, invalidParams("level \"personal\" requires user_id")
	}
	if normLevel == "session" && strings.TrimSpace(a.SessionID) == "" {
		return nil, invalidParams("level \"session\" requires session_id")
	}

	item := &MemoryItem{
		ProjectID:      projectID,
		UserID:         strings.TrimSpace(a.UserID),
		SessionID:      strings.TrimSpace(a.SessionID),
		Key:            strings.TrimSpace(a.Key),
		Content:        a.Content,
		ContextSnippet: a.ContextSnippet,
		Level:          normLevel,
		Scope:          strings.ToLower(scope),
		Tags:           a.Tags,
		Confidence:     1.0,
		Status:         "PROPOSED",
		Source:         "agent:mcp",
		Embedding:      s.embedForWrite(strings.TrimSpace(a.Key), a.Content),
	}
	if err := s.store.CreateMemoryItem(ctx, item); err != nil {
		return nil, &RPCError{Code: ErrInternal, Message: "write failed: " + err.Error()}
	}
	return map[string]any{"id": item.ID, "status": publicMemoryWord(item.Status)}, nil
}

// ---------------------------------------------------------------------------
// memory_reflect (voluntary)
// ---------------------------------------------------------------------------

type reflectMemory struct {
	Key     string   `json:"key"`
	Content string   `json:"content"`
	Scope   string   `json:"scope"`
	Level   string   `json:"level"`
	Tags    []string `json:"tags"`
}

type memoryReflectArgs struct {
	Summary  string          `json:"summary"`
	Memories []reflectMemory `json:"memories"`
}

func (s *Server) handleMemoryReflect(ctx context.Context, raw json.RawMessage) (any, *RPCError) {
	var a memoryReflectArgs
	if rpcErr := decodeArgs(raw, &a); rpcErr != nil {
		return nil, rpcErr
	}
	recorded, skipped := 0, 0
	for _, m := range a.Memories {
		n := utf8.RuneCountInString(m.Content)
		if strings.TrimSpace(m.Key) == "" || n < 20 || n > 2000 {
			skipped++ // voluntary tool: skip malformed entries, never fail the call
			continue
		}
		scope := m.Scope
		if scope == "" || !validScopes[strings.ToLower(scope)] {
			scope = "fact"
		}
		level := m.Level
		if level == "" || !validLevels[strings.ToLower(level)] {
			level = "session" // reflections default to session scope (plan §1.4)
		}
		item := &MemoryItem{
			ProjectID:  s.cfg.ProjectID,
			Key:        strings.TrimSpace(m.Key),
			Content:    m.Content,
			Level:      strings.ToLower(level),
			Scope:      strings.ToLower(scope),
			Tags:       m.Tags,
			Confidence: 1.0,
			Status:     "PROPOSED",
			Source:     "agent:reflect",
			Embedding:  s.embedForWrite(strings.TrimSpace(m.Key), m.Content),
		}
		if a.Summary != "" {
			item.ContextSnippet = a.Summary
		}
		if err := s.store.CreateMemoryItem(ctx, item); err != nil {
			skipped++
			continue
		}
		recorded++
	}
	msg := fmt.Sprintf("Recorded %d reflection(s).", recorded)
	if recorded == 0 {
		msg = "No takeaways submitted — nothing recorded. Thanks for checking in; the daemon harvests session transcripts automatically."
	}
	return map[string]any{"recorded": recorded, "skipped": skipped, "message": msg}, nil
}

// ---------------------------------------------------------------------------
// episode_search / episode_report
// ---------------------------------------------------------------------------

type episodeSearchArgs struct {
	Query        string `json:"query"`
	ErrorPattern string `json:"error_pattern"`
	File         string `json:"file"`
	Status       string `json:"status"`
	ProjectID    string `json:"project_id"`
	Limit        int    `json:"limit"`
}

func (s *Server) handleEpisodeSearch(ctx context.Context, raw json.RawMessage) (any, *RPCError) {
	var a episodeSearchArgs
	if rpcErr := decodeArgs(raw, &a); rpcErr != nil {
		return nil, rpcErr
	}
	projectID := a.ProjectID
	if projectID == "" {
		projectID = s.cfg.ProjectID
	}
	limit := a.Limit
	if limit <= 0 {
		limit = 5
	}
	if limit > 50 {
		limit = 50
	}
	// Over-fetch before in-memory filtering (issue #156): file/status
	// filters apply in Go after the SQL limit, so querying exactly `limit`
	// rows can discard every row and report count 0 while matches exist
	// past the cap. Fetch up to 10x (bounded), filter, then truncate.
	fetchLimit := limit * 10
	if fetchLimit > 500 {
		fetchLimit = 500
	}
	eps, err := s.store.SearchEpisodes(ctx, projectID, a.ErrorPattern, a.Query, fetchLimit)
	if err != nil {
		return nil, &RPCError{Code: ErrInternal, Message: "episode search failed: " + err.Error()}
	}
	out := make([]map[string]any, 0, len(eps))
	for _, ep := range eps {
		if a.File != "" && !fileInvolved(ep, a.File) {
			continue
		}
		if a.Status != "" && !strings.EqualFold(ep.Status, a.Status) {
			continue
		}
		out = append(out, map[string]any{
			"id": ep.ID, "title": ep.Title, "episode_type": ep.EpisodeType,
			"status": ep.Status, "trigger": ep.Trigger, "root_cause": ep.RootCause,
			"resolution": ep.Resolution, "verification": ep.Verification,
			"files_involved": ep.FilesInvolved, "error_patterns": ep.ErrorPatterns,
		})
		if len(out) >= limit {
			break
		}
	}
	return map[string]any{"episodes": out, "count": len(out)}, nil
}

func fileInvolved(ep *Episode, file string) bool {
	for _, f := range ep.FilesInvolved {
		if strings.Contains(strings.ToLower(f), strings.ToLower(file)) {
			return true
		}
	}
	return false
}

var validEpisodeTypes = map[string]bool{
	"bug_fix": true, "feature": true, "refactor": true,
	"incident": true, "investigation": true, "onboarding": true,
}

type episodeReportArgs struct {
	Title         string   `json:"title"`
	EpisodeType   string   `json:"episode_type"`
	Trigger       string   `json:"trigger"`
	Investigation string   `json:"investigation"`
	Tags          []string `json:"tags"`
	ProjectID     string   `json:"project_id"`
	SessionID     string   `json:"session_id"`
}

func (s *Server) handleEpisodeReport(ctx context.Context, raw json.RawMessage) (any, *RPCError) {
	var a episodeReportArgs
	if rpcErr := decodeArgs(raw, &a); rpcErr != nil {
		return nil, rpcErr
	}
	if strings.TrimSpace(a.Title) == "" {
		return nil, invalidParams("missing required field: title")
	}
	if !validEpisodeTypes[strings.ToLower(a.EpisodeType)] {
		return nil, invalidParams("invalid episode_type %q: want bug_fix|feature|refactor|incident|investigation|onboarding", a.EpisodeType)
	}
	projectID := a.ProjectID
	if projectID == "" {
		projectID = s.cfg.ProjectID
	}
	ep := &Episode{
		ProjectID:     projectID,
		SessionID:     strings.TrimSpace(a.SessionID),
		Title:         strings.TrimSpace(a.Title),
		EpisodeType:   strings.ToLower(a.EpisodeType),
		Trigger:       a.Trigger,
		Investigation: a.Investigation,
		Tags:          a.Tags,
		Status:        "OPEN",
	}
	if err := s.store.CreateEpisode(ctx, ep); err != nil {
		return nil, &RPCError{Code: ErrInternal, Message: "episode report failed: " + err.Error()}
	}
	return map[string]any{"id": ep.ID, "status": ep.Status}, nil
}

// ---------------------------------------------------------------------------
// workspace_info
// ---------------------------------------------------------------------------

// ProjectRef names one project the caller can use (workspace_info lists
// them when no project is selected).
type ProjectRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// WorkspaceProjectResolver is optional: a store that can pick the caller's
// project when the call named none (the cloud adapter picks the project of
// the caller's most recently active workspace) and list the alternatives.
type WorkspaceProjectResolver interface {
	ResolveWorkspaceProject(ctx context.Context) (projectID string, options []ProjectRef, err error)
}

// handleWorkspaceInfo reports the project (name and id) and, when known,
// its branch, commit, dirty flag and path. Fields the server does not know
// are omitted rather than sent as placeholders.
func (s *Server) handleWorkspaceInfo(ctx context.Context) map[string]any {
	out := map[string]any{}
	projectID := s.cfg.ProjectID
	var options []ProjectRef
	if projectID == "" && s.store != nil {
		if r, ok := s.store.(WorkspaceProjectResolver); ok {
			if id, opts, err := r.ResolveWorkspaceProject(ctx); err == nil {
				projectID, options = id, opts
			}
		}
	}
	project := strings.TrimSpace(s.cfg.ProjectName)
	if projectID != s.cfg.ProjectID {
		project = "" // resolved here: the configured name belongs to no project
	}
	branch, commit, path := s.cfg.Branch, s.cfg.CommitSHA, s.cfg.WorkspacePath
	dirty, dirtyKnown := s.cfg.Dirty, s.cfg.Branch != "" || s.cfg.CommitSHA != ""
	if s.store != nil && projectID != "" {
		if ws, err := s.store.GetActiveWorkspace(ctx, projectID); err == nil && ws != nil &&
			(ws.Branch != "" || ws.CommitSHA != "" || ws.Path != "") {
			if ws.Branch != "" {
				branch = ws.Branch
			}
			if ws.CommitSHA != "" {
				commit = ws.CommitSHA
			}
			if ws.Path != "" {
				path = ws.Path
			}
			dirty, dirtyKnown = ws.IsDirty, true
		}
		if p, err := s.store.GetProject(ctx, projectID); err == nil && p != nil {
			if p.DisplayName != "" {
				project = p.DisplayName
			} else if p.FolderName != "" {
				project = p.FolderName
			}
		}
	}
	set := func(k, v string) {
		if v = strings.TrimSpace(v); v != "" {
			out[k] = v
		}
	}
	set("project_id", projectID)
	set("project", project)
	set("branch", branch)
	set("commit", commit)
	set("path", path)
	if dirtyKnown {
		out["is_dirty"] = dirty
	}
	if projectID == "" {
		out["note"] = "no project selected: pass project_id (or the X-Nexus-Project header) for branch, commit and path"
		if len(options) > 0 {
			out["projects"] = options
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// file_read / file_write (sandboxed; daemon proxy seam)
// ---------------------------------------------------------------------------

type filePathArgs struct {
	Path string `json:"path"`
}

type fileWriteArgs struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

func (s *Server) handleFileRead(raw json.RawMessage) (any, *RPCError) {
	var a filePathArgs
	if rpcErr := decodeArgs(raw, &a); rpcErr != nil {
		return nil, rpcErr
	}
	abs, err := secureJoin(s.cfg.WorkspacePath, a.Path)
	if err != nil {
		return nil, invalidParams("%s", err.Error())
	}
	if containsSecret(a.Path, nil) {
		return nil, invalidParams("file %q matches secret pattern", a.Path)
	}
	st, err := os.Stat(abs)
	if err != nil {
		return nil, &RPCError{Code: ErrInternal, Message: "read failed: " + err.Error()}
	}
	if st.Size() > maxFileBytes {
		return nil, invalidParams("file exceeds 1MB limit: %s", a.Path)
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return nil, &RPCError{Code: ErrInternal, Message: "read failed: " + err.Error()}
	}
	if containsSecret(a.Path, data) {
		return nil, invalidParams("file %q matches secret pattern", a.Path)
	}
	s.logFileAccess("read", a.Path, len(data))
	return map[string]any{"path": a.Path, "size": len(data), "content": string(data)}, nil
}

func (s *Server) handleFileWrite(raw json.RawMessage) (any, *RPCError) {
	var a fileWriteArgs
	if rpcErr := decodeArgs(raw, &a); rpcErr != nil {
		return nil, rpcErr
	}
	abs, err := secureJoin(s.cfg.WorkspacePath, a.Path)
	if err != nil {
		return nil, invalidParams("%s", err.Error())
	}
	if len(a.Content) > maxFileBytes {
		return nil, invalidParams("content exceeds 1MB limit: %s", a.Path)
	}
	if containsSecret(a.Path, []byte(a.Content)) {
		return nil, invalidParams("file %q matches secret pattern", a.Path)
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return nil, &RPCError{Code: ErrInternal, Message: "write failed: " + err.Error()}
	}
	if err := os.WriteFile(abs, []byte(a.Content), 0o644); err != nil {
		return nil, &RPCError{Code: ErrInternal, Message: "write failed: " + err.Error()}
	}
	s.logFileAccess("write", a.Path, len(a.Content))
	return map[string]any{"path": a.Path, "bytes_written": len(a.Content)}, nil
}
