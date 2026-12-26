# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What this is

GShark is a sensitive-information detection platform: a Go backend (`server/`) and a Vue 3 frontend (`web/`) in one repo. One Go binary provides three cobra subcommands: `serve` (web API), `scan` (scanner daemon), and `init` (DB init + admin seed; exit codes: 0 applied, 1 error, 2 already initialized).

## Commands

### Backend (from `server/`)

```bash
cp config-temp.yaml config.yaml   # then set the MySQL connection — required before anything runs
go build -o gshark .
go run main.go serve              # API server on :8888
go run main.go scan               # scanner (needs tokens + rules configured first)
go test ./...                     # all tests
go test ./search/githubsearch -run TestName   # single test
```

On macOS ARM, use `CGO_ENABLED=1` if CPU-usage percentages on the server-info page matter.

### Frontend (from `web/`)

```bash
npm install
npm run serve        # Vite dev server (proxies /api/ to backend :8888)
npm run build        # outputs web/dist
npm run test:login   # Playwright smoke tests; need Chrome and a running frontend
npm run test:pages   # env: FE_TEST_URL (default http://localhost:8081/), CHROME_PATH
```

The Playwright tests (`web/tests/`) forge a JWT locally in `tests/auth.mjs` — they don't log in through the API.

### Docker / release

```bash
./scripts/quick-docker.sh [--with-scan] [--admin-user U --admin-password P] [--skip-init]
docker compose up -d scan       # start scanner after tokens/rules are configured
./scripts/quick-release.sh      # release-package deployment (MySQL + Nginx)
./build.sh                      # cross-platform release zips into releases/
```

## Architecture

The backend follows the gin-vue-admin scaffold layering. A request flows: `router/` (route registration) → `api/v1/` (handlers) → `service/` (business logic) → `model/` (GORM models; `model/request`, `model/response` for DTOs).

- **Global singletons** in `global/`: `GVA_DB` (GORM/MySQL), `GVA_LOG` (zap), `GVA_CONFIG`, `GVA_VP` (viper). They're bootstrapped in `main.go`'s `init()` via `initialize/` (viper → zap → gorm). **`GVA_DB` may be nil** on first run (before DB init) — `serve` tolerates this so the web-based init flow works; `scan` refuses to start.
- **Auth**: routes split into a public group (login/captcha, DB init) and a private group behind `middleware.JWTAuth()` + `middleware.CasbinHandler()` (Casbin RBAC, roles/menus/APIs stored in DB).
- **Scanner** (`search/`): `ScanTask()` loops on a 15-minute interval, running provider tasks — `githubsearch` (code/issues/gist surfaces), `gitlabsearch` (global search with fallback to per-project crawl), `sourcegraphsearch` (Stream API; also picks up legacy `searchcode` rules), `postman`, `gobuster` (subdomains). Each provider run is wrapped in a scan-log lifecycle (start/heartbeat/finish, interrupted-run marking) recorded via `service/scan_log.go`. Results pass through filters (`service/filter.go`), built-in read-only key validation (`service/key_validation.go`), Tier-0 local noise pre-filtering, and optional AI pre-ingest analysis (`service/ai.go`, OpenAI-compatible endpoints, fail-open on provider error) before persisting to `search_result` page by page.
- **Frontend** (`web/src/`): Vue 3 + Element Plus + Vuex + vue-router; dynamic menus/routes come from the backend permission system. API clients in `src/api/`, pages in `src/view/`.
- **Agent Skill & CLI**: Management CLI lives in `server/cmd/gshark-cli` + `server/cli/`; agent triage instructions live in `skills/gshark-triage/SKILL.md`.

## Database migrations

GORM auto-migrates schema *additions* at startup (`initialize.MysqlTables`). Version-specific manual statements live in `sql.md` — run only those the release notes call for, never the whole file.

## Config notes

- `server/config.yaml` is the live config (gitignored content varies); `config-temp.yaml` is the template; `config.docker.yaml` is used in the Docker image.
- Scanner behavior knobs are under `search.` (e.g. `gitlab-discover-pages`, `gitlab-batch-size`, `sourcegraph-url`/`sourcegraph-token`, `hackerone-username`/`hackerone-token`); AI filtering and `notify_verified_only` under `system.`.

## Known Pitfalls & Guardrails

- **New API endpoints need 3 permission registrations**: register every new private route in `server/source/api.go`, `server/source/casbin.go`, AND `ensureExtraAPIPermissions()` in `server/initialize/gorm.go` so upgraded deployments automatically get Casbin access.
- **Docker single-file config mount**: in Docker Compose, `config.docker.yaml` is bind-mounted into both `gshark-server` and `gshark-scanner`; saving settings in Web UI does not fire `fsnotify` in `gshark-scanner`, so restart `gshark-scanner` after changing AI/notification settings.
- **Avoid broad domain + generic secret rules**: rules like `"elastic.co" password` or `"ela.st" secret` match thousands of test fixtures and substrings; prefer `org:` scopes, specific prefixes, or `matchPattern` RE2 regexes (Go `regexp` does not support PCRE lookarounds).
- **No `plain` button overrides in `main.scss`**: solid `.el-button--primary/--success/--danger` background rules must always carry `:not(.is-plain):not(.is-link):not(.is-text)` so plain buttons keep readable contrast.
- **Background polling in Vue views**: pass `donNotShowLoading: true` and `hideErrorMessage: true` for silent periodic polling, and pause timers on `document.hidden`, `deactivated`, and `beforeUnmount`.
- **Keep `GVA_DB == nil` safe**: code called during startup or unit tests must tolerate a nil `global.GVA_DB` and nil `global.GVA_LOG`.
- **Use `Model(&model.X{})` for GORM updates**: avoid raw `Table("...")` updates where `updated_at` and soft-delete scoping matter, and never silently discard DB update errors.
- **GitHub release notes**: use `gh release create --notes-file <file>` rather than inline `--notes "..."` with backticks so the shell never evaluates command substitutions.
