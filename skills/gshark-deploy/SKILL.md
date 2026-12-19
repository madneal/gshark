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
   - If `scan` is enabled: wait at least 15–20 seconds, confirm `RestartCount == 0` (or process stays up), inspect recent `scan` logs for normal provider activity (missing provider token messages are expected until configured; connection/DB/proxy errors are failures), and verify resource guardrails (`512m` memory, `1` CPU, `GOMEMLIMIT=384MiB` in Docker).
5. **Report cleanly**
   - Include: mode (fresh vs upgrade), deployed version/tag, access URL, component statuses, SQL migration status (explicitly state when none was needed), preserved data/config paths, and any warnings.
   - Remind non-local deployments to change default admin credentials (`gshark / gshark`) and default `jwt.signing-key` (`qmPlus`), and remind users to configure provider tokens & rules before expecting scan findings.

## Hard Rules

- **Never delete, wipe, or reinitialize existing MySQL data directories or volumes** (`./mysql`, `/var/lib/mysql`) during an upgrade.
- **Never run `scripts/quick-release.sh` on a host with existing Nginx sites or during an in-place upgrade** — it overwrites the main `nginx.conf` and wipes its working directory.
- **Never overwrite user `config.yaml` or custom compose files without a backup.**
- **Never print database passwords, JWT signing keys, provider tokens, or proxy credentials** in user-facing replies or command summaries.
- **Never claim success before verifying HTTP, `/api/` proxy, logs, and scanner stability.** If any check fails, stop and report the exact failing check without silently deleting data.
