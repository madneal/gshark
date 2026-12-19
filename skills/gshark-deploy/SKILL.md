---
name: gshark-deploy
description: Use when deploying GShark for the first time, upgrading or updating an existing GShark instance to a newer release, configuring Docker Compose or release-package installations behind proxies or shared Nginx hosts, or troubleshooting GShark startup and scanner health (部署、更新部署、升级 GShark).
---

# GShark Deploy & Upgrade

Safely deploy a new GShark instance or upgrade an existing one with zero data loss and verified post-start health.

## Quick Decision Matrix

| Situation | Path to Load |
|---|---|
| Docker Compose fresh install or upgrade (default) | [references/docker-deploy.md](references/docker-deploy.md) |
| Release package + Nginx + MySQL fresh install or upgrade | [references/release-deploy.md](references/release-deploy.md) |

## Workflow

1. **Preflight (inspect before changing anything)**
   - Detect mode: **fresh install** vs **upgrade** (check `docker ps`, running `gshark` processes, existing install dir, MySQL data path, and current deployed version/tag).
   - Check host OS/arch (`uname -sm`), disk space (`df -h`), ports (`80`, `8080`, `8888`, `3306`/`13306`), existing Nginx sites, and whether outbound traffic needs an HTTP/HTTPS proxy.
   - Note: official release zips cover `linux_amd64`, `darwin_amd64`, `darwin_arm64`, and `windows_amd64`. On `linux/arm64`, use Docker Compose or build from source.
2. **Audit SQL & config changes (upgrades only)**
   - Determine the full upgrade range `<current_version>..<target_version>` (not just the newest tag).
   - Check `git diff --name-only <current>..<target> -- '*sql*' '*SQL*'` (or release notes across every skipped version) and read the matching version sections in `sql.md`.
   - **Never execute all of `sql.md`** — it contains historical destructive statements. Present only the required version-specific SQL statements to the user and get explicit confirmation before applying them.
   - Back up any customized `config*.yaml`, `docker-compose*.yaml`, or Nginx site configs before modifying or checking out a new tag.
3. **Execute deployment or upgrade**
   - Load the matching reference file above and follow its exact sequence.
   - For upgrades, **build or stage the new version BEFORE stopping/recreating running app containers** to avoid extended downtime if a build or download fails.
   - Start `server` (and let GORM `AutoMigrate` / `gshark init` finish) **before** starting `scan`.
4. **Verify after startup (required before reporting success)**
   - Confirm MySQL is healthy and untouched (existing data preserved on upgrades).
   - Verify frontend returns HTTP `200` and the Nginx `/api/` reverse proxy reaches `server` (use `curl --noproxy '*'` on proxied hosts):
     - `GET http://<host>:<web_port>/` → `200`
     - `POST http://<host>:<web_port>/api/init/checkdb` → `needInit: false` (after init) or `POST /api/base/captcha` → `code: 0`
   - Check `server` logs for `register table success` and `server run success`.
   - Handle `scan` verification based on actual state:
     - **Fresh install without `scan` enabled (default)**: do not start `scan` just to test it; verify `mysql`, `server`, and `web` only, and tell the user to configure provider tokens & rules before starting `scan`.
     - **`scan` running, no provider tokens/rules configured yet**: verify **runtime liveness only** (wait 15–20s, confirm `RestartCount == 0` / process alive, `register table success`, no DB/config/panic errors, and resource guardrails active in Docker). Explicitly report that **actual provider scanning cannot be verified until tokens and enabled rules are configured** (skipped-provider logs are expected).
     - **`scan` running with existing tokens/rules (e.g., upgrades)**: verify runtime liveness plus active scan activity for configured providers with no DB/proxy/connection failures (missing-token skips on unused providers remain expected).
5. **Report cleanly**
   - Include: mode (fresh vs upgrade), deployed version/tag, access URL, component statuses, SQL migration status (explicitly state when none was needed), preserved data/config paths, scanner verification scope (liveness-only vs active scan vs not yet started), and any warnings.
   - Remind non-local deployments to change default admin credentials (`gshark / gshark`) and default `jwt.signing-key` (`qmPlus`), and remind users to configure provider tokens & rules before expecting scan findings.

## Hard Rules

- **Never delete, wipe, or reinitialize existing MySQL data directories or volumes** (`./mysql`, `/var/lib/mysql`) during an upgrade.
- **Never run `scripts/quick-release.sh` on a host with existing Nginx sites or during an in-place upgrade** — it overwrites the main `nginx.conf` and wipes its working directory.
- **Never overwrite user `config.yaml` or custom compose files without a backup.**
- **Never print database passwords, JWT signing keys, provider tokens, or proxy credentials** in user-facing replies or command summaries.
- **Never claim success before verifying HTTP, `/api/` proxy, logs, and (when `scan` is running) scanner stability; never claim end-to-end scanning works when no provider tokens/rules are configured.** If any check fails, stop and report the exact failing check without silently deleting data.
