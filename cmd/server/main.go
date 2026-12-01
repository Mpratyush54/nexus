// Command server — local-dev entrypoint for the central API server
// (issue #39, plan target tree).
//
// Env-configured, thin wiring only. Canonical env contract (single source of
// truth: deploy/secrets-notes.md + docs/decisions/ADR-045-deploy-env-contract):
//
//	DATABASE_URL                        primary Postgres DSN (migrate.sh + ECS prod)
//	DB_HOST/DB_PORT/DB_NAME/DB_USER/DB_PASSWORD + DB_SSLMODE
//	                                    fallback: assembled into a DSN when
//	                                    DATABASE_URL is unset (ECS discrete secrets;
//	                                    DB_SSLMODE=require in prod, disable only for local dev)
//	JWT_SECRET                          canonical signing key (CENTRAL_MEMORY_JWT_KEY
//	                                    accepted as a legacy fallback)
//	PORT (default 8080), MIGRATIONS_DIR (default /migrations)
//	CENTRAL_MEMORY_LOCAL_DEV=1          local bypass for the /readyz sslmode=require
//	                                    gate (compose sets this with sslmode=disable)
//	CENTRAL_EMBEDDING_PROVIDER          openrouter | openai | ollama | local | hash (default hash; issue #165)
//	CENTRAL_EMBEDDING_API_KEY           API key (openrouter falls back to OPENROUTER_API_KEY)
//	CENTRAL_EMBEDDING_MODEL             openrouter default nvidia/nemotron-3-embed-1b:free
//	CENTRAL_EMBEDDING_ENDPOINT          optional API base (openrouter: OPENROUTER_BASE_URL)
//	CENTRAL_EMBEDDING_DIMS              Matryoshka width to keep (Nemotron default 1024)
//	CENTRAL_EMBEDDING_TIMEOUT           per-call timeout (default 30s remote, 5s local)
//	CENTRAL_EMBEDDING_MIN_SIMILARITY    vector-search cosine floor, 0<v<1 (default
//	                                    per model: 0.2 hash, 0.3 Nemotron, 0.6 bge)
//	CENTRAL_EMBEDDING_DATA_COLLECTION   openrouter provider.data_collection allow|deny
//	CENTRAL_EMBEDDING_BACKFILL_ON_START 1 = run the reembed backfill in the background
//	                                    after boot and every _BACKFILL_INTERVAL (default 15m)
//	CENTRAL_EMBEDDING_BACKFILL_RPM      backfill requests/minute (default 10; free tier 20)
//	OPENROUTER_API_KEY                  server-side memory extraction (never sent to clients)
//	OPENROUTER_MODEL                    default nvidia/nemotron-3.5-lightning:free
//	OPENROUTER_BASE_URL                 optional OpenRouter API base
//	OPENROUTER_HTTP_REFERER / OPENROUTER_APP_TITLE  optional OpenRouter headers
//
// One-off admin command (same env; exits when done) that re-embeds every
// live memory whose vector is missing or came from another model (HashEmbed
// rows, writes made while the provider was down or rate limited):
//
//	central-server reembed [-rpm 10] [-max 0] [-dry-run]
//
// Boot-migration bootstrap is deploy/migrate.sh (the container ENTRYPOINT),
// not a Go bootstrap binary: it assembles the same DSN from the same env and
// applies migrations/*.up.sql before exec'ing this binary. /healthz is
// liveness (no auth, no DB); /readyz is readiness (config + sslmode gate).
//
// Data-route persistence: with DATABASE_URL set, run() wires PostgresStore
// (versioned migrations via the Go runner when MIGRATIONS_DIR exists,
// password login via users). Without a DSN the stubStore stays and data
// routes fail closed. /auth/login fails closed too when no Users source is
// wired; /healthz and /readyz are live. Nothing silently pretends to persist.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"central-memory/internal/buildinfo"
	memctx "central-memory/internal/context"
	"central-memory/internal/desktopbridge"
	"central-memory/internal/extract"
	"central-memory/internal/mail"
	"central-memory/internal/server"
	"central-memory/internal/store"
)

// errStorePending fails closed on every data route until the Postgres-backed
// server.Store adapter lands.
var errStorePending = errors.New("central-memory: postgres store adapter pending (local cmd/server ships boot+serve; data routes land with the adapter follow-up)")

// stubStore satisfies server.Store with explicit failures. It exists only so
// the local server boots and serves health probes today.
type stubStore struct{}

func (stubStore) ResolveProject(ctx context.Context, canonicalURL, rootCommit, folderName string) (*store.Project, error) {
	return nil, errStorePending
}
func (stubStore) GetProject(ctx context.Context, id string) (*store.Project, error) {
	return nil, errStorePending
}
func (stubStore) ListProjectsForUser(ctx context.Context, userID string) ([]*store.Project, error) {
	return nil, errStorePending
}
func (stubStore) RegisterWorkspace(ctx context.Context, ws *store.Workspace) error {
	return errStorePending
}
func (stubStore) Heartbeat(ctx context.Context, workspaceID, branch, commitSHA string, isDirty bool) error {
	return errStorePending
}
func (stubStore) GetActiveWorkspace(ctx context.Context, projectID string) (*store.Workspace, error) {
	return nil, errStorePending
}
func (stubStore) CreateMemoryItem(ctx context.Context, item *store.MemoryItem) error {
	return errStorePending
}
func (stubStore) GetMemoryItem(ctx context.Context, id string) (*store.MemoryItem, error) {
	return nil, errStorePending
}
func (stubStore) SearchMemory(ctx context.Context, projectID, query string, tags []string, limit int) ([]*store.MemoryItem, error) {
	return nil, errStorePending
}
func (stubStore) ConfirmMemory(ctx context.Context, id, confirmedBy string) error {
	return errStorePending
}
func (stubStore) CreateEpisode(ctx context.Context, ep *store.Episode) error {
	return errStorePending
}
func (stubStore) GetEpisode(ctx context.Context, id string) (*store.Episode, error) {
	return nil, errStorePending
}
func (stubStore) SearchEpisodes(ctx context.Context, projectID, errorPattern, query string, limit int) ([]*store.Episode, error) {
	return nil, errStorePending
}
func (stubStore) ResolveEpisode(ctx context.Context, id, resolution, verification, resolvedBy string) error {
	return errStorePending
}
func (stubStore) AppendEvent(ctx context.Context, ev *store.Event) error {
	return errStorePending
}
func (stubStore) ListEvents(ctx context.Context, projectID string, sinceID int64, limit int) ([]*store.Event, error) {
	return nil, errStorePending
}
func (stubStore) Subscribe(ctx context.Context, projectID string) (<-chan *store.Event, func(), error) {
	return nil, nil, errStorePending
}
func (stubStore) IsProjectMember(ctx context.Context, userID, projectID string) (bool, error) {
	return false, errStorePending
}
func (stubStore) ClaimProject(ctx context.Context, projectID, userID string) (bool, error) {
	return false, errStorePending
}
func (stubStore) GrantMember(ctx context.Context, projectID, userID, grantedBy string) error {
	return errStorePending
}
func (stubStore) RevokeMember(ctx context.Context, projectID, userID string) error {
	return errStorePending
}
func (stubStore) ListMembers(ctx context.Context, projectID string) ([]string, error) {
	return nil, errStorePending
}
func (stubStore) GetWorkspace(ctx context.Context, id string) (*store.Workspace, error) {
	return nil, errStorePending
}

// Compile-time proof the stub satisfies the server seam.
var _ store.Store = stubStore{}

// serverConfig is the resolved boot configuration. resolveConfig prefers
// DATABASE_URL and assembles a DSN from discrete DB_* parts otherwise, so
// the Go entrypoint and deploy/migrate.sh agree by construction.
type serverConfig struct {
	port           string
	databaseURL    string
	databaseSource string // "DATABASE_URL" | "DB_* (assembled)" | ""
	sslMode        string
	jwtSecret      string
	jwtSource      string // "JWT_SECRET" | "CENTRAL_MEMORY_JWT_KEY" | "dev-default"
	migrationsDir  string
	localDev       bool
}

// resolveJWTSecret returns the signing key. JWT_SECRET is canonical;
// CENTRAL_MEMORY_JWT_KEY is a legacy fallback (internal/server/auth.go reads
// it); empty means the insecure dev default (local use only).
func resolveJWTSecret(get func(string) string) (secret, source string) {
	if v := strings.TrimSpace(get("JWT_SECRET")); v != "" {
		return v, "JWT_SECRET"
	}
	if v := strings.TrimSpace(get("CENTRAL_MEMORY_JWT_KEY")); v != "" {
		return v, "CENTRAL_MEMORY_JWT_KEY"
	}
	return "central-memory-dev-secret-do-not-use-in-prod", "dev-default"
}

// buildDatabaseURLFromParts assembles a Postgres DSN from discrete parts.
// sslMode defaults to "require" (prod); pass "disable" only for local dev.
// Returns "" when the required parts are absent.
func buildDatabaseURLFromParts(host, port, name, user, password, sslMode string) string {
	host = strings.TrimSpace(host)
	name = strings.TrimSpace(name)
	user = strings.TrimSpace(user)
	if host == "" || name == "" || user == "" {
		return ""
	}
	if strings.TrimSpace(port) == "" {
		port = "5432"
	}
	if strings.TrimSpace(sslMode) == "" {
		sslMode = "require"
	}
	u := &url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(user, password),
		Host:   host + ":" + strings.TrimSpace(port),
		Path:   "/" + name,
	}
	q := u.Query()
	q.Set("sslmode", strings.TrimSpace(sslMode))
	u.RawQuery = q.Encode()
	return u.String()
}

// resolveDatabaseURL returns the effective DSN: DATABASE_URL verbatim, else
// assembled from DB_* parts. The second return is the source label.
func resolveDatabaseURL(get func(string) string) (dsn, source string) {
	if v := strings.TrimSpace(get("DATABASE_URL")); v != "" {
		return v, "DATABASE_URL"
	}
	dsn = buildDatabaseURLFromParts(
		get("DB_HOST"), get("DB_PORT"), get("DB_NAME"),
		get("DB_USER"), get("DB_PASSWORD"), get("DB_SSLMODE"),
	)
	if dsn != "" {
		return dsn, "DB_* (assembled)"
	}
	return "", ""
}

// sslModeOf extracts ?sslmode= from a DSN ("" when absent/unparseable).
func sslModeOf(dsn string) string {
	u, err := url.Parse(strings.TrimSpace(dsn))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(u.Query().Get("sslmode"))
}

// resolveConfig reads the process environment into a serverConfig.
func resolveConfig() serverConfig {
	get := os.Getenv
	dsn, src := resolveDatabaseURL(get)
	secret, jwtSrc := resolveJWTSecret(get)
	migrationsDir := strings.TrimSpace(get("MIGRATIONS_DIR"))
	if migrationsDir == "" {
		migrationsDir = "/migrations"
	}
	return serverConfig{
		port:           getenv("PORT", "8080"),
		databaseURL:    dsn,
		databaseSource: src,
		sslMode:        sslModeOf(dsn),
		jwtSecret:      secret,
		jwtSource:      jwtSrc,
		migrationsDir:  migrationsDir,
		localDev:       strings.TrimSpace(get("CENTRAL_MEMORY_LOCAL_DEV")) == "1",
	}
}

// readyStatus evaluates readiness: a DSN must be configured and, unless this
// is an explicit local-dev boot, it must pin sslmode=require (prod Aurora
// runs with rds.force_ssl=1). Pure over cfg (+ a migrations-dir existence
// probe by the caller) so tests cover the gate without I/O.
func readyStatus(cfg serverConfig, migrationsDirOK bool) (ok bool, reason string) {
	if cfg.databaseURL == "" {
		return false, "DATABASE_URL (or DB_* parts) is not configured"
	}
	if !cfg.localDev && !strings.EqualFold(cfg.sslMode, "require") {
		return false, "DSN sslmode must be require in non-local boots (set CENTRAL_MEMORY_LOCAL_DEV=1 for local dev with sslmode=disable)"
	}
	if !migrationsDirOK {
		return false, "MIGRATIONS_DIR not found: " + cfg.migrationsDir
	}
	return true, "ready"
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func newServer(secret string) *server.Server {
	srv := server.NewServer(stubStore{})
	srv.Auth = server.NewAuthenticator([]byte(secret))
	srv.AttachHub(server.NewHub())
	// NOTE (#40): the store→hub bridge (Server.StartBridge) starts once the
	// Postgres adapter lands (#37). stubStore has no projects to bridge, so
	// launching it here would only error-loop.
	return srv
}

func newHandler(secret string, cfg serverConfig) http.Handler {
	return buildMux(newServer(secret), cfg)
}

func buildMux(srv *server.Server, cfg serverConfig) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /auth/login", func(w http.ResponseWriter, r *http.Request) {
		if srv != nil && srv.Users != nil {
			srv.Handler().ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":{"code":503,"message":"authentication unavailable: user store adapter pending"}}`))
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		dirOK := true
		if fi, err := os.Stat(cfg.migrationsDir); err != nil || !fi.IsDir() {
			// Local `go test` runs have no /migrations dir; only enforce when
			// a DSN is configured (container boots) or the dir was explicitly set.
			if cfg.databaseURL != "" || strings.TrimSpace(os.Getenv("MIGRATIONS_DIR")) != "" {
				dirOK = false
			}
		}
		ok, reason := readyStatus(cfg, dirOK)
		// Live checks: not draining, database answers (cheap SELECT 1 via
		// pool ping, 2s cap). /healthz stays dependency-free for liveness.
		dbState := "not checked"
		if ok {
			state, err := readinessCheck(r.Context(), readyDB)
			dbState = state
			if err != nil {
				ok, reason = false, state
			}
		}
		status := http.StatusOK
		if !ok {
			status = http.StatusServiceUnavailable
		}
		writeJSON(w, status, map[string]any{
			"ok":                ok,
			"reason":            reason,
			"database":          dbState,
			"database_source":   cfg.databaseSource,
			"sslmode":           cfg.sslMode,
			"migrations_dir":    cfg.migrationsDir,
			"migrations_dir_ok": dirOK,
			"store":             storeKind(readyDB),
		})
	})
	mux.Handle("/", srv.Handler())
	return mux
}

func getenv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "reembed" {
		if err := runReembed(os.Args[2:]); err != nil {
			log.Fatalf("reembed: %v", err)
		}
		return
	}
	if err := run(); err != nil {
		log.Fatalf("server: %v", err)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	// Structured JSON logs on stderr (LOG_LEVEL, LOG_FORMAT; see
	// docs/reliability.md). slog.SetDefault also routes log.Printf here.
	logger := server.NewLogger(os.Stderr, os.Getenv)
	slog.SetDefault(logger)

	cfg := resolveConfig()
	if cfg.jwtSource == "dev-default" && !cfg.localDev && os.Getenv("ALLOW_DEV_JWT") != "1" {
		// Fail closed (issue #85): a predictable default signing key
		// permits token forgery if a deployment omits the secret. Local
		// dev opts in via CENTRAL_MEMORY_LOCAL_DEV=1 (or ALLOW_DEV_JWT=1).
		return fmt.Errorf("server: JWT_SECRET unset and not a local-dev boot — set JWT_SECRET or CENTRAL_MEMORY_LOCAL_DEV=1")
	}
	if cfg.jwtSource == "dev-default" {
		log.Print("server: JWT_SECRET unset — using insecure dev default (local use only)")
	} else {
		log.Printf("server: JWT key from %s", cfg.jwtSource)
	}
	if cfg.databaseSource == "" {
		log.Print("server: no DATABASE_URL/DB_* configured — /readyz will report not-ready; data routes fail closed")
	} else {
		log.Printf("server: database from %s (sslmode=%q)", cfg.databaseSource, cfg.sslMode)
	}

	srv := newServer(cfg.jwtSecret)
	srv.Logger = logger
	// Legacy log.Printf call sites (s.Log and the log package) flow through
	// the same JSON handler so production logs are one format.
	srv.Log = slog.NewLogLogger(logger.Handler(), slog.LevelInfo)
	srv.EmbedProvider = memctx.ProviderFromEnv()
	srv.Embedder = srv.EmbedProvider.Embedder()
	log.Printf("server: embeddings model %s", srv.EmbedProvider.Model())
	// Sign-up and password-reset codes need this; say plainly at boot whether
	// it can work (host, port and whether a login is set; never the secret).
	srv.Mail = mail.FromEnv()
	log.Printf("server: %s", mail.Describe(srv.Mail))
	srv.Extractor = extract.NewService(extract.ConfigFromEnv())
	if srv.Extractor.HasAPIKey() {
		log.Print("server: OpenRouter memory extraction enabled")
	} else {
		log.Print("server: OPENROUTER_API_KEY unset — /memory/extract uses heuristic fallback")
	}
	// Postgres wiring (issues #37, #150): with a DSN configured, boot the
	// real store, apply pending migrations through the versioned Go runner
	// (same ledger migrate.sh now shares), and enable password login via
	// the users table. Without a DSN the stub stays (fail-closed data
	// routes). Migration dir missing (local `go run`) skips RunMigrations
	// — migrate.sh covers container boots.
	if cfg.databaseURL != "" {
		pg, err := store.NewPostgresStore(ctx, cfg.databaseURL)
		if err != nil {
			return fmt.Errorf("server: postgres: %w", err)
		}
		defer pg.Close()
		if fi, serr := os.Stat(cfg.migrationsDir); serr == nil && fi.IsDir() {
			if err := pg.RunMigrations(ctx, cfg.migrationsDir); err != nil {
				return fmt.Errorf("server: migrations: %w", err)
			}
			log.Print("server: migrations current")
		} else {
			log.Print("server: migrations dir missing, skipping Go-runner migrations (migrate.sh path)")
		}
		srv.Store = pg
		readyDB = pg
		// NewServer ran with the stub store, so wire the durable desktop
		// execution queue (/v1/desktop/*) to the same database here.
		srv.Desktop = desktopbridge.NewPostgres(pg.DB())
		users := store.NewUserStore(pg.DB())
		srv.Users = server.NewUserLookup(users)
		srv.Accounts = users
		srv.Tokens = store.NewAPITokenStore(pg.DB())
		srv.Harvest = store.NewPostgresHarvestQueue(pg.Pool())
		srv.HarvestSQS = server.NewSQSHarvestNotifierFromEnv()
		srv.StartHarvestWorker(ctx)
		if os.Getenv("CENTRAL_EMBEDDING_BACKFILL_ON_START") == "1" && !srv.EmbedProvider.IsHash() {
			go startupReembed(ctx, srv.EmbedProvider, pg)
		}
		log.Print("server: postgres store + user login + api tokens + harvest queue wired")
	}
	// Lifecycle tick (issue #119 box 4): no-op-idle on stubStore (it
	// supports no sweep seams); starts sweeping once the Postgres adapter
	// lands. Stopped via the run context.
	stopSweeps := server.StartLifecycleSweeper(ctx, srv.Store, 0)
	defer stopSweeps()
	stopSnap := server.StartSnapshotRetention(ctx, srv.Store, 0)
	defer stopSnap()
	stopDiag := server.StartDiagnosticsRetention(ctx, srv.Store, 0)
	defer stopDiag()
	httpSrv := newHTTPServer(":"+cfg.port, buildMux(srv, cfg))
	ln, err := net.Listen("tcp", httpSrv.Addr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	logger.Info("listening", "addr", httpSrv.Addr, "commit", buildinfo.Commit, "version", buildinfo.Version)
	if err := serveGracefully(ctx, httpSrv, ln, shutdownConfigFromEnv(), logger); err != nil {
		return fmt.Errorf("serve: %w", err)
	}
	return nil
}

// readyDB is the database /readyz pings (nil without a DSN).
var readyDB dbPinger

func storeKind(db dbPinger) string {
	if db == nil {
		return "stub (fail-closed data routes pending adapter)"
	}
	return "postgres"
}

// newHTTPServer sets the listener's limits.
//
//   - ReadHeaderTimeout bounds slowloris-style header trickles.
//   - ReadTimeout bounds reading one whole request (bodies up to a few MB).
//   - WriteTimeout is deliberately 0: it would cut long MCP tool calls,
//     /ws and streamed answers mid-response. Handlers bound their own work.
//   - IdleTimeout is longer than every hop in front of us keeps an idle
//     keep-alive connection open (Caddy 5m upstream keepalive; Cloudflare
//     reuses origin connections for up to 900s): if the origin closes first,
//     the proxy can send a request into a connection that is being closed
//     and the client sees a sporadic 502.
func newHTTPServer(addr string, h http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       2 * time.Minute,
		WriteTimeout:      0,
		IdleTimeout:       16 * time.Minute,
		MaxHeaderBytes:    64 << 10,
	}
}
