# deploy/ — AWS production deployment templates

For nexus issue #20 ([Phase 6] AWS Cloud Infrastructure & Production
Deployment). Templates and notes only — no `terraform apply`, no live
infrastructure changes.

## GitHub Actions (push → master)

| Workflow | Trigger | What it does |
|---|---|---|
| `.github/workflows/deploy.yml` | push `master` | ECR image build; optional ECS roll (skipped when no task def); frontend S3 sync (`deploy-frontend.sh`); optional Lightsail API deploy |
| `.github/workflows/release-desktop.yml` | push `master` / tags `v*` `desktop-v*` / `workflow_dispatch` | Build desktop (Fyne, CGO, per-OS runners) + cross-compile daemon/CLI → S3; **`latest.json` promoted only on tags / explicit version** (not master SHA builds) |
| `.github/workflows/ci.yml` | push / PR | build, vet, gofmt, tests |

Auth for AWS jobs uses OIDC role `GitHubActions-CentralMemory-Deploy` (no long-lived AWS keys in Actions).

### Secrets / variables to set (Settings → Secrets and variables → Actions)

| Name | Type | Required | Purpose |
|---|---|---|---|
| `LIGHTSAIL_SSH_KEY` | secret | for Lightsail job | PEM private key contents (same as local `~/.ssh/central-memory-key.pem`) |
| `LIGHTSAIL_HOST` | secret | optional | default `13.205.221.207` |
| `LIGHTSAIL_USER` | secret | optional | default `ubuntu` |
| `DEPLOY_LIGHTSAIL` | variable | set to `true` to enable | gates the Lightsail job |
| `FRONTEND_S3_BUCKET` | variable | optional | override mirror bucket |
| `FRONTEND_LIVE_S3_BUCKET` | variable | optional | default `nexus.pratyushes.dev` |
| `FRONTEND_CLOUDFRONT_ID` | variable | optional | only if a CF distribution exists (portal is normally Cloudflare → S3) |
| `RELEASES_S3_BUCKET` | variable | optional | default `central-memory-releases` |

Never commit keys. Seed Lightsail SSH from a trusted machine:

```bash
gh secret set LIGHTSAIL_SSH_KEY < ~/.ssh/central-memory-key.pem
gh variable set DEPLOY_LIGHTSAIL --body true
```

### Lightsail API deploy (pull, never build on the box)

The box (Lightsail `micro_3_1`, 1 GB RAM, x86_64, also runs Postgres) does
not build the Go image: building there swapped for 30+ minutes and the job
died. The flow is now:

1. `build-and-push` builds `deploy/Dockerfile.server` for linux/amd64 on
   GitHub's runner and pushes `central-memory-server:<sha>` and `:latest` to
   ECR. Its `digest` output is the exact image.
2. `deploy-lightsail` (`needs: build-and-push`, 20 min job timeout) assumes
   the same OIDC role, gets an ECR token (`aws ecr get-login-password`,
   masked) and runs `deploy/deploy-lightsail.sh`, which:
   - runs `sync-secrets.py` (unchanged: rewrites `/opt/central-memory/repo/.env`,
     keeps existing values when a Secrets Manager fetch fails, keeps
     `CENTRAL_EMBEDDING_*` overrides);
   - uploads `docker-compose.lightsail.yml` to
     `/opt/central-memory/deploy/docker-compose.lightsail.yml`;
   - pipes the token over SSH stdin to `docker login --password-stdin`;
   - streams `deploy/lightsail-remote.sh` to the box, which pulls
     `<registry>/central-memory-server@sha256:<digest>`, logs out of ECR,
     tags the running image `nexus-server:rollback`, recreates **only** the
     `server` container (`up -d --no-build --no-deps`; Postgres is never
     touched), and waits up to ~4 min for `/healthz` to report the new commit.
     If it never gets healthy it recreates the server on
     `nexus-server:rollback` and exits non-zero (the job fails). On success it
     writes `/opt/central-memory/deploy/current-image`, removes older server
     images (keeping the running one and the rollback one) and prunes
     dangling images and build cache.

The box needs no git pull, Go toolchain or build. `/opt/central-memory/repo`
is kept only because `.env` lives there. Migrations are baked into the image
(`/migrations`) and run on container boot (`migrate.sh`).

Manual deploy of a specific image from a trusted machine:

```bash
export ECR_TOKEN=$(aws ecr get-login-password --region ap-south-1)
export NEXUS_SERVER_IMAGE=833291393451.dkr.ecr.ap-south-1.amazonaws.com/central-memory-server:<git-sha>
export EXPECT_COMMIT=<git-sha>   # optional
bash deploy/deploy-lightsail.sh
```

Manual rollback on the box (previous image is kept as `nexus-server:rollback`):

```bash
ssh -i ~/.ssh/central-memory-key.pem ubuntu@13.205.221.207
cd /opt/central-memory
NEXUS_SERVER_IMAGE=nexus-server:rollback docker compose -p repo \
  --env-file repo/.env -f deploy/docker-compose.lightsail.yml \
  up -d --no-build --no-deps --force-recreate server
curl -fsS http://127.0.0.1:8081/healthz   # the API directly (loopback only)
curl -fsS http://127.0.0.1/healthz        # through the front proxy
```

### Front proxy (zero-error deploys)

Ports 80/8080 belong to `nexus-proxy` (Caddy, `deploy/Caddyfile`), not to the
API container. The API is published on `127.0.0.1:8081` only. While a deploy
recreates the API (~6-10 s) the proxy holds each request and retries the
dial for up to 30 s, so clients see a pause instead of Cloudflare 502/521.
The API drains on SIGTERM (`/readyz` 503, in-flight requests finish, up to
20 s; `stop_grace_period: 30s`). `deploy-lightsail.sh` uploads the Caddyfile
next to the compose file; `lightsail-remote.sh` starts the proxy on the first
deploy that has it and restarts it only when the Caddyfile changes. Logs,
queries and the on-call checklist: `docs/reliability.md`.

Other compose commands on the box need the image too, e.g.
`NEXUS_SERVER_IMAGE=$(cat deploy/current-image) docker compose -p repo --env-file repo/.env -f deploy/docker-compose.lightsail.yml ps`.
Rolling back the binary does not roll back migrations (forward-only); a
release whose migration the old binary cannot run against needs a fix-forward.

Desktop clients discover updates via in-app **Check for updates** / silent notify, reading
`https://central-memory-releases.s3.ap-south-1.amazonaws.com/desktop/latest.json`
(S3 is source of truth; `/platform/releases/latest?app=desktop` often 404 until registered).
Native UI: Fyne shell (`docs/decisions/ADR-050-native-desktop-fyne.md`).

## Contents

| File                | Purpose |
|---------------------|---------|
| `Dockerfile.server` | Production image for `central-server` (`./cmd/server`; multi-stage Go 1.26 → alpine 3.21 with `sh`+`psql`+`wget`, non-root, `*.up.sql` only) |
| `Dockerfile.daemon` | Image for `workspace-daemon` (`./cmd/daemon`; single port 7687, `WORKDIR /workspace`, `CENTRAL_SERVER_URL`/`CENTRAL_USER_ID` env) |
| `migrate.sh`        | Container ENTRYPOINT: resolves the DSN (`DATABASE_URL` or assembled from `DB_*`), enforces `sslmode=require` outside local-dev, applies `migrations/*.up.sql` via `psql`, then `exec`s the server. Forward-only: never touches `*.down.sql` |
| `ecs-task.json`     | SAMPLE Fargate task definition (fill in `ACCOUNT`/`REGION`/secret ARNs before registering; mirrors `infra/terraform`) |
| `rds-notes.md`      | Aurora Serverless v2 + pgvector enable/verify steps incl. master bootstrap + reboot note |
| `secrets-notes.md`  | Secrets Manager layout + ECS wiring + the canonical env contract |

## Build

Both entrypoints exist (`cmd/server/main.go`, `cmd/daemon/main.go` — the
"#74 missing binaries" gap is closed):

```bash
# From repo root:
docker build -f deploy/Dockerfile.server -t central-server:dev .
docker build -f deploy/Dockerfile.daemon -t workspace-daemon:dev .
# Compose smoke (build only; full up needs the daemon bind-flag fix, #126):
docker compose -f deploy/docker-compose.yml build
```

## Env contract (canonical — duplicated from `secrets-notes.md`)

- `DATABASE_URL` primary; discrete `DB_HOST`/`DB_PORT`/`DB_NAME`/`DB_USER`/`DB_PASSWORD` + `DB_SSLMODE` fallback assembled **identically** by `migrate.sh` and `cmd/server` (`resolveDatabaseURL`). Prod pins `sslmode=require` (Aurora `rds.force_ssl=1`); local compose uses `sslmode=disable` + `CENTRAL_MEMORY_LOCAL_DEV=1`.
- `JWT_SECRET` canonical signing key (`CENTRAL_MEMORY_JWT_KEY` still accepted as legacy fallback — `internal/server/auth.go` reads it).
- `MIGRATIONS_DIR` default `/migrations` (image path, compose, ECS, `/readyz` all agree).
- Ports: server `8080`, daemon `7687` (single port everywhere; `DAEMON_ADDR`/`DAEMON_PORT` are dead and unset).

## Boot order (server)

1. ECS injects `DB_*` (+ `DB_SSLMODE=require`) and `JWT_SECRET` from Secrets Manager.
2. `migrate.sh` resolves the DSN, refuses non-`require` sslmode outside local-dev, applies `migrations/*.up.sql` in order (001 enables `pgcrypto` + `vector` — needs the master bootstrap in `rds-notes.md` first).
3. Server starts: `/healthz` = liveness (ALB target), `/readyz` = readiness (ECS container check; DSN + sslmode gate).

## Decisions

Rationale (why Aurora Serverless v2, S3 cold archive, Secrets Manager,
ECS/Fargate, Docker): `docs/decisions/2026-09-17-aws-deploy.md`.
Env-contract decisions: `docs/decisions/ADR-045-deploy-env-contract.md`.
