# Docker Compose Deployment & Upgrade Reference

Use this reference for Docker-based GShark deployments (`docker-compose.yaml` and `scripts/quick-docker.sh`).

## 1. Fresh Deployment

### Preflight
```bash
docker info >/dev/null
docker compose version
df -h .
ss -tlnp 2>/dev/null | grep -E ':(8080|8888|13306)\b' || true
```

### Standard Fresh Install
Clone the repository (or check out a specific release tag such as `git checkout vX.Y.Z`) and run `scripts/quick-docker.sh`:

```bash
# Recommended: set a non-default admin password on non-local hosts
./scripts/quick-docker.sh \
  --admin-user myadmin \
  --admin-password '<STRONG_PASSWORD>'

# Optional: also start the scanner container after DB init succeeds
./scripts/quick-docker.sh \
  --admin-user myadmin \
  --admin-password '<STRONG_PASSWORD>' \
  --with-scan
```

Key behaviors of `scripts/quick-docker.sh`:
- Builds `server`, `web`, and `scan`, starts `mysql`, then starts `server` and `web`.
- Runs `docker exec gshark-server ./gshark init ...` once MySQL is healthy:
  - Exit `0`: initialized and restarts `server` to reconnect.
  - Exit `2`: database already initialized (credentials unchanged).
  - Exit `1`: failed — inspect `docker compose logs server mysql` before continuing.
- Without `--with-scan`, sign in at `http://<host>:8080`, configure provider tokens and rules, then run `docker compose up -d scan`.

## 2. Safe Upgrade (Existing Docker Deployment)

### Step A: Inspect & Back Up
```bash
docker compose ps
docker stats --no-stream gshark-mysql gshark-server gshark-scanner gshark-web 2>/dev/null || true
git status --short

# Back up customized config and compose files (never delete ./mysql)
cp -a docker-compose.yaml "docker-compose.yaml.bak.$(date +%Y%m%d_%H%M%S)"
cp -a server/config.docker.yaml "server/config.docker.yaml.bak.$(date +%Y%m%d_%H%M%S)"
```

Recommended before any schema migration: take a logical dump of MySQL without stopping it (pass credentials via `-e MYSQL_PWD` rather than `-p<password>` on the command line, and never print them in logs).

### Step B: Audit `sql.md` Across the Full Version Span
```bash
git fetch origin --tags
git log --oneline <current_tag>..<target_tag>
git diff --name-only <current_tag>..<target_tag> -- '*sql*' '*SQL*'
```
- If `sql.md` changed, read **only** the version sections strictly newer than `<current_tag>` up through `<target_tag>`.
- Show those exact statements to the user and get confirmation before executing them against MySQL.
- Model column/index additions are applied automatically by GORM `AutoMigrate` on `server` startup.

### Step C: Stage Target Version & Build BEFORE Stopping Running Services
Option 1 — **Zero-downtime staging with `git archive`** (safest when working tree has local edits or custom compose):
```bash
TARGET_TAG="vX.Y.Z"
mkdir -p "releases/${TARGET_TAG}"
git archive --format=tar "${TARGET_TAG}" | tar -xf - -C "releases/${TARGET_TAG}"

# Build versioned images while current containers keep serving
docker build -f "releases/${TARGET_TAG}/server/deploy/serve/Dockerfile" -t "gshark-${TARGET_TAG}-server:latest" "releases/${TARGET_TAG}/server"
docker build -f "releases/${TARGET_TAG}/server/deploy/scan/Dockerfile"  -t "gshark-${TARGET_TAG}-scan:latest"   "releases/${TARGET_TAG}/server"
docker build -f "releases/${TARGET_TAG}/web/Dockerfile"                -t "gshark-${TARGET_TAG}-web:latest"    "releases/${TARGET_TAG}/web"
```
Update the `image:` fields for `server`, `scan`, and `web` in your compose file (or override file) to the newly built versioned tags.

Option 2 — **In-place checkout** (when `docker-compose.yaml` and `server/config.docker.yaml` have no conflicting local edits, or after backing them up and merging custom values back):
```bash
git checkout "${TARGET_TAG}"
# Re-apply any backed-up custom settings in server/config.docker.yaml / docker-compose.yaml
docker compose build server web scan
```

### Step D: Recreate ONLY Application Containers (Keep MySQL Untouched)
```bash
# Never recreate mysql during an app upgrade; start server & web first so AutoMigrate completes
docker compose up -d --no-build --no-deps server web

# Wait until server responds before starting scanner (prevents concurrent AutoMigrate)
for i in $(seq 1 30); do
  curl --noproxy '*' -fsS -X POST http://127.0.0.1:8888/init/checkdb >/dev/null 2>&1 && break
  sleep 1
done

# Start scanner only if it was running previously or the user requested it
docker compose up -d --no-build --no-deps scan
```

## 3. Environment Adaptations

### Outbound HTTP/HTTPS Proxy
Add proxy variables to `server` and `scan` (in a compose override file so upstream `docker-compose.yaml` stays clean):
```yaml
services:
  server:
    environment:
      - HTTP_PROXY=http://<proxy-host>:<proxy-port>
      - HTTPS_PROXY=http://<proxy-host>:<proxy-port>
      - NO_PROXY=mysql,localhost,127.0.0.1,::1,177.7.0.0/16
  scan:
    environment:
      - HTTP_PROXY=http://<proxy-host>:<proxy-port>
      - HTTPS_PROXY=http://<proxy-host>:<proxy-port>
      - NO_PROXY=mysql,localhost,127.0.0.1,::1,177.7.0.0/16
```
Also pass `--network=host` (and `--build-arg HTTP_PROXY=...` if required) to `docker build` when bridge networking blocks build-time downloads.

### Host Networking Fallback (When Docker Bridge Fails)
Some Linux hosts/routers block container-to-container or container-to-host IPv4 traffic on custom Docker bridges (`177.7.0.0/16`). In that case:
1. Run `mysql`, `server`, `scan`, and `web` with `network_mode: host`.
2. Mount a host-specific server config via `GSHARK_CONFIG=config.host.yaml` pointing `mysql.path` to `127.0.0.1:3306`.
3. Mount a custom Nginx site config (`/etc/nginx/conf.d/my.conf:ro`) listening on `8080` with `proxy_pass http://127.0.0.1:8888;` (instead of `177.7.0.12:8888`).
4. Remove the base Nginx port-80 default site on container startup so it does not collide with host port `80`:
   ```yaml
   command: ["/bin/sh", "-c", "rm -f /etc/nginx/conf.d/default.conf && exec nginx -g 'daemon off;'"]
   ```

### Scanner Resource Guardrails
Preserve these guardrails on `scan` (from `docker-compose.yaml`):
- `mem_limit: 512m`, `mem_reservation: 256m`, `cpus: "1.0"`, `pids_limit: 128`
- `GOMEMLIMIT=384MiB`, `GOGC=75`, `GOMAXPROCS=1`

## 4. Verification Checklist

Run after waiting 15–20 seconds so any crash/restart loop surfaces:
```bash
docker ps --filter "name=gshark-" --format "table {{.Names}}\t{{.Image}}\t{{.Status}}"
docker inspect --format '{{.Name}}: status={{.State.Status}} restarts={{.RestartCount}} mem={{.HostConfig.Memory}}' \
  gshark-mysql gshark-server gshark-scanner gshark-web 2>/dev/null || true
docker stats --no-stream gshark-mysql gshark-server gshark-scanner gshark-web 2>/dev/null || true

# Verify frontend and Nginx -> server /api/ proxy
curl --noproxy '*' -fsS -o /dev/null -w "web=%{http_code}\n" http://127.0.0.1:8080/
curl --noproxy '*' -fsS -X POST http://127.0.0.1:8080/api/init/checkdb
curl --noproxy '*' -fsS -X POST http://127.0.0.1:8080/api/base/captcha | head -c 200; echo

# Check recent logs for errors
docker logs --tail 30 gshark-server
docker logs --tail 30 gshark-scanner 2>/dev/null || true
docker logs --tail 15 gshark-web
```

Confirm:
- `gshark-mysql` is `healthy` with existing data intact.
- `restarts=0` for `server`, `web`, and (if enabled) `scan`.
- `server` logs show `register table success` and `server run success on :8888`.
- `web` returns `200` and `/api/init/checkdb` returns `needInit: false`.
- `scan` (if running): stays up with `register table success` and no DB/config/proxy errors. If no provider tokens/rules are configured yet, note that only runtime liveness was verified and actual scanning requires configuring tokens and rules in the Web UI first.
