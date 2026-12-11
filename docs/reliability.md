# Reliability: API reachability, MCP disconnects, logs

Users reported that the API was "unreachable at times" and that agents,
OpenCode especially, kept losing the Nexus MCP server. This page records what
was found (December 2026), what changed, how to read the logs, and an on-call
checklist.

## What was wrong

Ranked by likely effect on users.

1. **OpenCode gave Nexus 5 seconds.** OpenCode's remote MCP `timeout`
   (initialize + tools/list) defaults to 5000 ms, and the entry Nexus wrote
   had none. When that budget is missed (a cold connection through
   Cloudflare costs ~0.7-2 s per request from India before the server does
   any work, and the box swaps), OpenCode marks the server *failed* for the
   whole session and never retries. That reads as "Nexus disconnected".
2. **Every deploy refused connections for 6-10 s.** Port 80 belonged to the
   API container, and a deploy recreates it (`docker compose up
   --force-recreate server`): in the 2026-11-27 deploy the switch started at
   17:44:40 and `/healthz` answered at 17:44:49. Cloudflare returns 502/521
   during that gap. There were 17 deploys on 2026-11-22 alone. Worse, the
   server's shutdown did not wait: `ListenAndServe` returned as soon as
   `Shutdown` was called, `run()` returned with it and the process exited,
   cutting off in-flight requests (MCP tool calls included).
3. **Memory pressure on the 1 GB box.** The kernel OOM-killed
   `central-server` on 2026-11-25 01:47 UTC at ~500 MB RSS. On 2026-12-01 the
   box had 106 MB available and 663 MB of swap in use; `dockerd` alone held
   ~300 MB RSS, and the server's json-file log had no rotation (36.7 MB and
   growing). Containers had no memory limits and Go no soft limit.
4. **One client hammered the API.** A single desktop polled
   `POST /v1/desktop/devices/{id}/claim` every 2 s with an agent/API token
   that the endpoint always refuses (403): 50,474 refused requests out of
   ~84,000 log lines in 72 h. Wasted CPU, DB lookups (token hash + user +
   last-used write per request) and log volume on a box with no headroom.
5. **The stdio MCP proxy gave up badly** (`nexus mcp-proxy`,
   `nexus-mcp-proxy`, used by Antigravity): no retry, a 30 s total timeout,
   one request at a time (a slow tool blocked everything), and on failure it
   answered with `"id": null` — the host cannot match that to its request,
   so the call hung until the host's own timeout. It also answered
   notifications with errors, which the protocol forbids.
6. **Keep-alive mismatch.** The API closed idle connections after 2 min while
   Cloudflare reuses origin connections for up to 900 s; a request sent into
   a connection the origin is closing becomes a sporadic 502.
7. **No usable logs.** Plain-text access lines without user, client, route
   or size; MCP calls logged as `POST /v1/agent/mcp -> 200` with no method,
   tool or error; `/healthz` probes were 1/3 of all lines; nothing on disk
   from the stdio proxy at all.

### What was *not* the cause

* No server restarts or panics since 2026-11-27 (restart count 0), and CPU
  is ~98 % idle.
* The cloud MCP endpoint is stateless (no `Mcp-Session-Id`), so a server
  restart does not invalidate MCP sessions; `GET /v1/agent/mcp` answers 405,
  which MCP clients treat as "no server stream" (correct).
* The incident of **2026-11-30 12:33 IST (07:03 UTC)**: no deploy ran that
  day, the server was healthy (Docker health checks every 30 s answered),
  CPU 98 % idle, swap activity ~0, and between 06:45 and 07:20 UTC the
  server received **no external requests at all** except one scanner at
  07:08 (`sar`: ~0.3 packets/s on ens5). The requests never reached the
  origin, so the failure was on the path *before* it: the client's network
  or DNS (desktop logs on 11-29 show `lookup api-nexus.pratyushes.dev: no
  such host`), or Cloudflare. The desktop on this PC wrote no log that day.
  On 2026-11-28 01:10-01:30 UTC the same pattern appears: server healthy,
  zero inbound traffic, clients logging `server unreachable`.

## What changed

| Area | Change | Where |
|---|---|---|
| OpenCode | Nexus entry now has `"timeout": 30000`; a longer user value is kept | `internal/agentsetup/install.go` |
| Deploys | Caddy front proxy owns ports 80/8080 and holds requests (dial retries for 30 s) while the API container restarts | `deploy/Caddyfile`, `deploy/docker-compose.lightsail.yml`, `deploy/lightsail-remote.sh` |
| Shutdown | SIGTERM → `/readyz` 503 → 2 s drain delay → `Shutdown` waits up to 20 s for in-flight requests → exit; Docker `stop_grace_period: 30s` | `cmd/server/lifecycle.go` |
| Timeouts | `ReadHeaderTimeout` 10 s, `ReadTimeout` 2 m, **no `WriteTimeout`** (long MCP calls, /ws), `IdleTimeout` 16 m (> Cloudflare 900 s), Caddy upstream keepalive 5 m | `cmd/server/main.go` |
| Readiness | `/readyz` pings Postgres (2 s cap) and reports draining; `/healthz` stays dependency-free | `cmd/server` |
| Memory | `GOMEMLIMIT=300MiB`, server `mem_limit: 450m`, proxy 96 m, json-file logs capped at 5 × 20 MB per container | compose |
| Claim loop | 401/403 stops claiming and re-registers every 5 min; transient errors back off 4 s → 60 s | `internal/desktopworker/worker.go` |
| Desktop cloud client | GET/HEAD retried twice (0.5 s, 1.5 s) on network errors, 429, 502/503/504, Cloudflare 52x; writes never repeated | `internal/core/http_cloud.go` |
| stdio MCP proxy | Retries with jittered backoff for 30 s (writes only when the request surely never arrived: dial error, 429, 503, CF 521-523/530); errors carry the request's id and a plain message with the server's ref; notifications never get replies; `ping` answered locally; 8 requests in parallel; 2 m per attempt; stdout is only compact JSON | `internal/mcpproxy/proxy.go` |
| Logs | Structured server logs, MCP records, proxy log files, problem reports include them | see below |

## Reading the logs

### Server (production)

JSON lines on stderr, one object per event (`log/slog`). Levels: `LOG_LEVEL`
(`debug` | `info` default | `warn` | `error`); `LOG_FORMAT=text` for local
runs; `LOG_SLOW_MS` (default 2000) marks slow requests.

```json
{"time":"2026-12-01T16:35:25Z","level":"INFO","msg":"http_request","request_id":"6NCTS1TQPXFF","method":"POST","route":"POST /v1/agent/mcp","path":"/v1/agent/mcp","status":200,"duration_ms":41,"bytes":812,"user_id":"…","agent_id":"opencode","client":"opencode"}
{"time":"…","level":"WARN","msg":"mcp_request","request_id":"6NCTS1TQPXFF","rpc_method":"tools/call","status":200,"duration_ms":41,"rpc_id":"7","tool":"memory_search","user_id":"…","agent":"opencode","client":"opencode","project_source":"none","tool_error":"project not found"}
```

| Field | Meaning |
|---|---|
| `request_id` | Same as the `X-Request-ID` response header and `error.request_id`; clients show it as "ref ABC123". An inbound `X-Request-ID` (8-64 of `[A-Za-z0-9._-]`) is kept. |
| `route` | The matched pattern (`GET /projects/{id}`), `unmatched` for 404s on unknown paths. |
| `client` | From `X-Nexus-Agent` or the User-Agent: `opencode`, `claude-code`, `codex`, `cursor`, `gemini`, `kimi`, `nexus-mcp-proxy`, `browser`, `go` … |
| `slow` / `stream` / `panic` | Slow request (WARN); /ws or SSE (never "slow"); handler panicked (ERROR, plus a `panic` record with `stack`). |
| `rpc_method`, `tool`, `mcp_client`, `mcp_client_version`, `protocol_version` | From the JSON-RPC frame; client name/version come from `initialize`. |
| `project_source` | How the MCP call named its project: `header` (`X-Nexus-Project`), `arguments` (`project_id`), or `none` (server falls back to the caller's only project). Pair with `status`/`err`/`tool_error` to diagnose "MCP returns 404 in a folder that is not a Nexus project". |
| `rpc_error_code`, `rpc_error`, `tool_error`, `err` | Why it failed (redacted, 300 chars max). |

Never logged: bodies, query strings, tokens, IPs, emails (error text passes
through `diagnostics.Redact`). `/healthz` and `/readyz` successes log at
DEBUG only. Lifecycle records: `listening`, `shutdown_start`,
`shutdown_done`, `shutdown_timeout`. Legacy `log.Printf` lines arrive as
`{"level":"INFO","msg":"…"}`.

Queries on the box (`ssh ubuntu@13.205.221.207`; keep `--since` short, the
box has little memory):

```sh
# Everything failing in the last hour
docker logs --since 1h nexus-server 2>&1 | grep -E '"level":"(WARN|ERROR)"'
# One request a user quoted ("ref 7K3M9QW2HX4D")
docker logs --since 24h nexus-server 2>&1 | grep 7K3M9QW2HX4D
# MCP failures by tool and error (needs jq: sudo apt install jq)
docker logs --since 6h nexus-server 2>&1 | jq -c 'select(.msg=="mcp_request" and .level!="INFO") | {time,client,tool,status,project_source,err,rpc_error,tool_error}'
# Which agents connect, and with what client versions
docker logs --since 24h nexus-server 2>&1 | jq -r 'select(.rpc_method=="initialize") | "\(.mcp_client) \(.mcp_client_version)"' | sort | uniq -c
# Slow routes
docker logs --since 6h nexus-server 2>&1 | jq -r 'select(.slow) | "\(.duration_ms) \(.route)"' | sort -n | tail
# Status mix per route
docker logs --since 1h nexus-server 2>&1 | jq -r 'select(.msg=="http_request") | "\(.status) \(.route)"' | sort | uniq -c | sort -rn | head
# Did shutdowns drain cleanly?
docker logs --since 7d nexus-server 2>&1 | grep -E 'shutdown_(start|done|timeout)'
# The front proxy (upstream dial errors while the API restarts are expected)
docker logs --since 1h nexus-proxy 2>&1 | tail
```

### Desktop and stdio MCP proxy (users' machines)

Folder: `%LOCALAPPDATA%\Nexus\logs` on Windows, `~/.nexus/logs` elsewhere.

| File | Writer |
|---|---|
| `nexus-YYYYMMDD.log` | desktop app (C#) |
| `core-YYYYMMDD.log` | Go core inside the app (cloud calls, retries: `cloud: GET … attempt 1 failed …`) |
| `mcp-YYYYMMDD.log` | `nexus-mcp-proxy` / `nexus mcp-proxy` (stdio agents such as Antigravity) |

All share one line format, already redacted:

```
2026-12-01T16:35:25.123Z WARN [mcp] mcp-proxy: upstream unreachable: mcp-proxy: connection refused (server restarting?)
2026-12-01T16:35:31.884Z INFO [mcp] mcp-proxy: upstream reachable again after 6.761s
2026-12-01T16:35:31.885Z INFO [mcp] mcp-proxy: tools/call memory_search ok in 6.9s attempts=4 bytes=812
```

Files roll at 2 MiB or a new UTC day, 5 kept per prefix. The proxy never
writes logs to stdout (that is the JSON-RPC channel). `NEXUS_MCP_LOG=off`
disables its log; `NEXUS_MCP_LOG_DIR` moves it. "Report a problem" in the
desktop now attaches the newest lines of all three files.

Remote-HTTP agents (Claude Code, Codex, Cursor, OpenCode, Gemini, Kimi) talk
to the API directly; their side of a failure is in the agent's own logs, and
the server side is the `mcp_request` record (match by time and `client`).

## On-call checklist

1. **Is it up from outside?**
   `curl --ssl-no-revoke -sS -w ' %{http_code} %{time_total}s\n' https://api-nexus.pratyushes.dev/healthz`
   (the JSON names the running `commit`). Then `/readyz` (503 = DB down or
   draining).
2. **Is it up on the box?** `docker ps` (nexus-server, nexus-proxy,
   nexus-postgres all `healthy`), `curl -s 127.0.0.1:8081/readyz` (API
   directly), `curl -s 127.0.0.1/healthz` (through the proxy).
3. **Restarts / OOM?**
   `docker inspect -f '{{.RestartCount}} {{.State.OOMKilled}} {{.State.StartedAt}}' nexus-server`,
   `sudo dmesg -T | grep -i 'killed process'`, `free -m`.
4. **Was there a deploy?** GitHub Actions "Deploy to Amazon ECR & ECS"
   (`gh run list --workflow 361371435`). With the proxy, a deploy should
   show as a few seconds of latency, not errors.
5. **Did traffic reach the origin?** If clients report failures but the
   server log shows no requests from them in that window (only
   `http_request` at DEBUG for probes), the problem is before the origin:
   client network/DNS or Cloudflare. Check Cloudflare → Analytics → HTTP
   status codes (52x = Cloudflare could not reach the origin) and
   `sar -n DEV -f /var/log/sysstat/saDD` on the box.
6. **Errors and slowness:** the `jq` queries above; group by `route`,
   `client`, `tool`.
7. **One user's report:** take the "ref" from their message or problem
   report and grep it.
8. **Memory:** `docker stats --no-stream`; if the API grows toward 450 MB it
   is restarted by its cgroup limit — find the route that drove it
   (`slow`, large `bytes`) before raising limits.
9. **Rollback:** see `deploy/README.md` (`nexus-server:rollback`).

## Edge: no Cloudflare proxy for Nexus (2026-12)

Users in India (Airtel AS45609, Jio) reported the portal and the login page
not loading for minutes (for example 2026-12-11 15:45-16:40 IST). AWS was
healthy the whole time: the API logged **no** requests in that window and no
errors, origin answered in ~80 ms. The cause was the path to Cloudflare:
Cloudflare's free plan served those networks from **Paris (CDG)** instead of
Chennai/Mumbai — ~300 ms round trips, up to 20 % packet loss, 0.7-5 s TLS
handshakes, `499` (client gave up) and `520` at Cloudflare. The same PC
reached `www.cloudflare.com` via Chennai in 35 ms.

Nexus therefore no longer goes through the Cloudflare proxy (Cloudflare
stays the DNS provider; other `pratyushes.dev` sites are unchanged):

| Host | Served by | TLS |
|---|---|---|
| `api-nexus.pratyushes.dev` | Lightsail (Mumbai) directly, DNS-only `A` record to the static IP | Caddy, Let's Encrypt (HTTP-01), certs in the `caddy_data` volume |
| `nexus.pratyushes.dev` (target) | CloudFront (`PriceClass_200`, India edges) → S3 website bucket `nexus.pratyushes.dev` | ACM (us-east-1) |
| `nexus.pratyushes.dev` (**interim**, while AWS verifies the account for CloudFront — support case 179658622300352) | Lightsail directly: Caddy serves the build from `/opt/central-memory/web/current` (`deploy/deploy-web-lightsail.sh`, CI job "Deploy PWA to Lightsail"). Visitors never touch S3. | Caddy, Let's Encrypt |

* Redirects that were Cloudflare rules (`/download`, `/install`,
  `/install.ps1`) are the CloudFront Function `nexus-web-redirects`
  (`deploy/cloudfront/redirects.js`), attached only to those three paths.
* CloudFront config: `deploy/cloudfront/distribution.json`. The deploy
  invalidates it when the repo variable `FRONTEND_CLOUDFRONT_ID` is set.
* Cost: inside CloudFront's always-free tier (1 TB, 10 M requests, 2 M
  function invocations a month); no logging, WAF or Origin Shield.
* Lost with Cloudflare: its DDoS shield and bot challenge. The API keeps its
  own rate limits; the front proxy trusts `X-Forwarded-For` only from
  Cloudflare's ranges, so clients cannot spoof their address.
* **Per-IP limits** (`deploy/ip-limits.sh`, applied every deploy and at
  boot): on ports 80/443, more than 200 open connections or 50 new
  connections a second (bursts of 300) from one address are refused.
  Cloudflare's ranges are exempt. Generous on purpose: Jio/Airtel put many
  users behind one address. Check with `sudo iptables -L NEXUS-LIMIT -v -n`.
* **Cost while the site is on the box:** transfer comes out of the
  Lightsail plan's 1 TB/month (the whole site is ~19 MB); S3 is not read by
  visitors.
* **Rollback:** turn the Cloudflare proxy (orange cloud) back on for the
  record; port 80 still serves plain HTTP for Cloudflare's Flexible mode.

## Owner actions outside this repo

* **Cloudflare:** DNS only for the Nexus hosts (see "Edge" above). Other
  sites on the zone are still proxied.
* **Box size:** 1 GB RAM running Postgres, Docker, the API and now a 20 MB
  proxy is tight. Moving to the 2 GB plan removes the swap pressure behind
  the OOM kill.
* **OpenCode users:** re-run "Connect agents" in the desktop (or add
  `"timeout": 30000` to the `nexus` entry in `opencode.json`) to pick up the
  longer timeout; existing configs are not changed until then.
* **The device polling `/claim` with an agent token** keeps doing so until it
  updates to a build with this change; signing that desktop in with the
  account (not an API token) stops it immediately.
