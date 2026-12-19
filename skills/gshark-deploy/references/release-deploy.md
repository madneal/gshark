# Release Package + Nginx + MySQL Deployment & Upgrade Reference

Use this reference for non-Docker deployments using prebuilt GitHub release archives (`gshark_<os>_<arch>.zip`) on Linux (`amd64`) or macOS (`amd64` / `arm64`).

## 1. Platform & Prerequisite Check

```bash
uname -sm
command -v curl jq unzip nginx mysql
sudo nginx -t
ss -tlnp 2>/dev/null | grep -E ':(80|8080|8888|3306)\b' || lsof -iTCP -sTCP:LISTEN -P -n | grep -E ':(80|8080|8888|3306)\b' || true
```

- Supported release zips: `linux_amd64`, `darwin_amd64`, `darwin_arm64`, `windows_amd64`.
- If the host is `linux/arm64`, do **not** attempt `quick-release.sh` — use Docker Compose or build from source with Go 1.25+ and Node 20+.
- Requires MySQL **8.0+** already running.

## 2. Fresh Deployment

### Case A: Dedicated Single-Site Host (No Existing Nginx Sites)
Only when `nginx -T` confirms no other sites rely on the main `nginx.conf`, you may use `scripts/quick-release.sh`:

```bash
./scripts/quick-release.sh \
  --admin-user myadmin \
  --admin-password '<STRONG_PASSWORD>'
```

Useful options/env vars:
- `--file ./gshark_linux_amd64.zip` (offline / pre-downloaded archive)
- `GSHARK_WORK_DIR=/opt/gshark` (default is `/tmp/gshark-quick-release`, which does not survive reboot — set a persistent directory for long-lived servers)
- `GSHARK_FRONTEND_PORT=8080`, `GSHARK_BACKEND_PORT=8888`, `GSHARK_HTML_ROOT=/var/www/gshark`

### Case B: Shared Nginx Host or Production Server (Recommended)
**Do NOT run `scripts/quick-release.sh`** — it overwrites the entire main `nginx.conf` (dropping existing `sites-enabled/*` / `conf.d/*` includes) and wipes `$WORK_DIR/gshark_*`. Deploy cleanly instead:

1. **Download and extract into a persistent directory** (set `HTTP_PROXY`/`HTTPS_PROXY` and `NO_PROXY=127.0.0.1,localhost,::1` first if behind a proxy):
   ```bash
   TARGET_TAG="vX.Y.Z"   # or resolve from GitHub releases/latest
   ARCH="linux_amd64"    # or darwin_amd64 / darwin_arm64
   curl -fL -o "/tmp/gshark_${ARCH}.zip" \
     "https://github.com/madneal/gshark/releases/download/${TARGET_TAG}/gshark_${ARCH}.zip"

   sudo mkdir -p /opt/gshark /var/www/gshark
   rm -rf /tmp/gshark-stage && mkdir -p /tmp/gshark-stage
   unzip -o -q "/tmp/gshark_${ARCH}.zip" -d /tmp/gshark-stage
   sudo cp -a "/tmp/gshark-stage/gshark_${ARCH}/." /opt/gshark/
   sudo chmod +x /opt/gshark/gshark /opt/gshark/gshark-cli
   sudo cp -R /opt/gshark/dist/. /var/www/gshark/
   rm -rf /tmp/gshark-stage "/tmp/gshark_${ARCH}.zip"
   ```

2. **Add an isolated Nginx virtual host** (leaves existing port-80 sites untouched). Place in `/etc/nginx/conf.d/gshark.conf` or `/etc/nginx/sites-available/gshark.conf` (symlinked into `sites-enabled/`):
   ```nginx
   server {
       listen 8080;
       server_name _;

       location / {
           root /var/www/gshark;
           index index.html index.htm;
           add_header Cache-Control 'no-store, no-cache, must-revalidate, proxy-revalidate, max-age=0';
           try_files $uri $uri/ /index.html;
       }

       location /api/ {
           rewrite ^/api/(.*)$ /$1 break;
           proxy_pass http://127.0.0.1:8888;
           proxy_set_header Host $http_host;
           proxy_set_header X-Real-IP $remote_addr;
           proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
           proxy_set_header X-Forwarded-Proto $scheme;
       }
   }
   ```
   Validate and reload Nginx:
   ```bash
   sudo nginx -t && sudo systemctl reload nginx   # or: brew services restart nginx
   ```

3. **Configure `/opt/gshark/config.yaml` and initialize the database**:
   ```bash
   cd /opt/gshark
   cp -n config-temp.yaml config.yaml
   # Update mysql.path, mysql.username, mysql.password, mysql.db-name,
   # and change jwt.signing-key from the default value before starting.
   ```
   Run `gshark init` **before** starting `serve` or `scan`:
   ```bash
   cd /opt/gshark
   ./gshark init \
     --host 127.0.0.1 --port 3306 \
     --user '<MYSQL_USER>' --password '<MYSQL_PASSWORD>' --db gshark \
     --admin-user myadmin --admin-password '<STRONG_PASSWORD>'
   ```
   Expected exit code: `0` (initialized) or `2` (already initialized).

4. **Start `gshark serve` (and optionally `gshark scan`)** with working directory set to `/opt/gshark` so `./config.yaml` and `./resource/` resolve. Prefer `systemd` units on Linux (with `WorkingDirectory=/opt/gshark` and proxy env vars on `serve`/`scan` if needed). Wait for `serve` to finish startup (`AutoMigrate`) before starting `scan`.

## 3. Safe In-Place Upgrade (Existing Release Deployment)

**Never run `scripts/quick-release.sh` during an upgrade.**

1. **Inspect current deployment & audit `sql.md`**:
   - Locate install directory (e.g. `/opt/gshark`), web root (e.g. `/var/www/gshark`), running PIDs/systemd units (`gshark serve`, `gshark scan`), and current version.
   - Check release notes and `sql.md` for every version between `<current>` and `<target>`. Present any required SQL statements to the user and get confirmation before applying.
2. **Download & stage target archive first** (before stopping running services):
   ```bash
   rm -rf /tmp/gshark-upgrade && mkdir -p /tmp/gshark-upgrade
   curl -fL -o "/tmp/gshark_${ARCH}.zip" \
     "https://github.com/madneal/gshark/releases/download/${TARGET_TAG}/gshark_${ARCH}.zip"
   unzip -o -q "/tmp/gshark_${ARCH}.zip" -d /tmp/gshark-upgrade
   ```
3. **Back up current binaries, frontend, and `config.yaml`**:
   ```bash
   TS="$(date +%Y%m%d_%H%M%S)"
   cp -a /opt/gshark/config.yaml "/opt/gshark/config.yaml.bak.${TS}"
   cp -a /opt/gshark/gshark "/opt/gshark/gshark.bak.${TS}"
   cp -a /var/www/gshark "/var/www/gshark.bak.${TS}"
   ```
   Compare `/opt/gshark/config.yaml` against `/tmp/gshark-upgrade/gshark_${ARCH}/config-temp.yaml` to see if new optional keys were added, while **preserving all user values**.
4. **Stop processes cleanly, swap artifacts, restart**:
   - Stop `gshark scan` first, then `gshark serve` (`systemctl stop ...` or `kill <pid>`).
   - Replace `gshark`, `gshark-cli`, and `resource/` in `/opt/gshark/` (never overwrite `config.yaml`).
   - Replace `/var/www/gshark/` with the new `dist/` contents.
   - Run `sudo nginx -t` and reload Nginx.
   - Start `gshark serve` first, wait for `register table success` and HTTP `200`, then start `gshark scan` (if previously running).
   - Clean up `/tmp/gshark-upgrade` and the downloaded zip.

## 4. Verification Checklist

```bash
# 1. Verify processes & listening ports
pgrep -af 'gshark (serve|scan)'
ss -tlnp 2>/dev/null | grep -E ':(8080|8888)\b' || lsof -iTCP -sTCP:LISTEN -P -n | grep -E ':(8080|8888)\b'

# 2. Verify frontend & /api/ reverse proxy (bypass proxy for local checks)
curl --noproxy '*' -fsS -o /dev/null -w "web=%{http_code}\n" http://127.0.0.1:8080/
curl --noproxy '*' -fsS -X POST http://127.0.0.1:8080/api/init/checkdb
curl --noproxy '*' -fsS -X POST http://127.0.0.1:8080/api/base/captcha | head -c 200; echo

# 3. On shared Nginx hosts, verify existing site on port 80 still responds
curl --noproxy '*' -fsSI http://127.0.0.1:80/ | head -n 5

# 4. Check recent logs after waiting 15–20s
tail -n 30 /opt/gshark/serve.log 2>/dev/null || journalctl -u gshark-serve -n 30 --no-pager
tail -n 30 /opt/gshark/scan.log  2>/dev/null || journalctl -u gshark-scan -n 30 --no-pager
```

Note on `gshark scan`: on a fresh deployment without configured provider tokens and enabled rules, `scan` skips unconfigured providers and sleeps 15 minutes — verify only process liveness and DB startup (`register table success`, no DB/config/panic errors), and state explicitly that end-to-end provider scanning is not yet verifiable until tokens and rules are configured.
