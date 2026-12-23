Applies to: **Go 2.20.0** (2026-12-23) | Site: https://aerozhao.com

For site owners and operators. Targets CentOS 7 / 2C2G single-node servers, and also works on other Linux hosts that can run a static Go binary. Visitor, editor and public features are in the **User Manual**; admin accounts, permissions, review and backups are in the **Admin Manual**.

Since 2.1.0 the service runs as **root**. One binary supports two deployment modes:

| Mode | Public entry | Go listen | Use case |
|---|---|---|---|
| Direct Go | Go listens on 80 or a custom port | `0.0.0.0:port` | Fewer layers; port can be changed in admin |
| Nginx reverse proxy | Nginx listens on 80/443 | `127.0.0.1:8080` | HTTPS, ACME, multiple sites |

> Root is required so the admin can run `systemctl restart`, `growpart/resize2fs`, change the Nginx `listen` and reload. Deploy trusted code only, and change the initial administrator password immediately.

## Contents

1. Pre-flight checks
2. Build a release package
3. First installation
4. Upgrade, rollback and manual updates
5. Launch checks
6. Nginx and HTTPS
7. Security groups and firewall
8. Admin system and logs
9. Backup and restore
10. Troubleshooting

## 1. Pre-flight checks

```bash
cat /etc/redhat-release
free -m
ss -lntp | grep -E ':80|:443|:8080'
```

- Back up the database first: `cp -a /opt/myblog/data/blog.db /opt/myblog/backup/blog-$(date +%F-%H%M).db`.
- A domain used on a mainland China server must have ICP filing.
- Nginx mode: confirm 80/443 are free. Direct mode: confirm the target port is free.
- The server must be able to reach the release download URL. Go is not needed after installation.

## 2. Build a release package

Cross-compile on the development machine; the server does not need Go. Put deployment settings in the repository root `.env`:

```bash
cp .env.example .env
vi .env
```

`.env` holds the GitHub repository, server address, SSH key and runtime settings. It is git-ignored; never commit it.

Build and publish to GitHub Release:

```bash
bash deploy/publish-release.sh
```

The script reads `.env` and `VERSION`, builds the Linux package and `.sha256`, and creates or updates the release for the tag. Pushing a `v*` tag also runs the same build and upload in GitHub Actions; see `.github/workflows/release.yml`.

Build a local package only:

```bash
bash deploy/package-linux.sh dist
```

Output:

```text
dist/
  myblog-<version>-linux.tar.gz
  myblog-<version>-linux.tar.gz.sha256
```

The package always contains:

```text
myblog-linux-amd64
static/style.css
static/themes.css
static/uploads/.gitkeep
MANUAL.md
MANUAL.en.md
ADMIN_MANUAL.md
ADMIN_MANUAL.en.md
DEPLOY.md
DEPLOY.en.md
README.md
VERSION
.env.example
deploy/
```

The three pairs of Markdown files provide the User, Admin and Deployment manuals in Chinese and English. They are read only from **Help → Manual Center** at `/admin/manual`; the public site has no manual entry, and `/manual` redirects to the home page. The release package must carry all six, or the corresponding manual will remain at its old content.

## 3. First installation

Prepare `.env` in the repository root; the installer reads it automatically:

```bash
cp .env.example .env
vi .env
sudo bash deploy/install-nginx.sh
```

Key variables:

| Variable | Description |
|---|---|
| `MYBLOG_DIR` | Install directory, default `/opt/myblog` |
| `MYBLOG_DOMAIN` | Public domain or IP, added to the Host allow-list |
| `MYBLOG_PUBLIC_PORT` | Public port for Nginx or direct mode |
| `MYBLOG_APP_PORT` | Go listen port in Nginx mode |
| `MYBLOG_MODE` / `MYBLOG_INSTALL_MODE` | `nginx` or `direct` |

### 3.1 Direct Go

```bash
sudo bash deploy/install-direct.sh
```

The script installs `/opt/myblog/myblog`, static assets, all manuals and `VERSION`; writes `/opt/myblog/.env`; installs a root systemd unit; stops and disables Nginx if it is holding the port; then starts the service and prints status.

The admin **System & services** page can change the Go listen port. It writes `data/port.conf`, effective after restart.

### 3.2 Nginx reverse proxy

```bash
sudo bash deploy/install-nginx.sh
```

The script installs the binary, static assets and manuals; writes `/opt/myblog/.env`; installs or updates Nginx (backing up the existing `/etc/nginx/conf.d/myblog.conf`); makes Go listen on `127.0.0.1:8080`; installs the root systemd unit and starts it.

Port changes in the admin modify the first Nginx `listen`, run `nginx -t` and reload; the config is backed up first.

### 3.3 Migrating from Python 1.0

`deploy/migrate-1.0-to-2.0.sh` migrates old data to 2.x. Then upgrade to the current release with section 4, or install with 3.1/3.2 and keep the existing `data/blog.db`.

**`DOMAIN` is required**, otherwise the public IP will be rejected by the Host allow-list.

## 4. Upgrade, rollback and manual updates

### 4.1 Generic upgrade

For in-place upgrades between 2.2.x releases:

```bash
set -e
TS=$(date +%Y%m%d-%H%M%S)
systemctl stop myblog
mkdir -p /opt/myblog/backup/$TS
cp -a /opt/myblog/myblog /opt/myblog/backup/$TS/myblog
cp -a /opt/myblog/static /opt/myblog/backup/$TS/static
cp -a /opt/myblog/MANUAL.md /opt/myblog/backup/$TS/MANUAL.md
cp -a /opt/myblog/MANUAL.en.md /opt/myblog/backup/$TS/MANUAL.en.md
cp -a /opt/myblog/ADMIN_MANUAL.md /opt/myblog/backup/$TS/ADMIN_MANUAL.md
cp -a /opt/myblog/ADMIN_MANUAL.en.md /opt/myblog/backup/$TS/ADMIN_MANUAL.en.md
cp -a /opt/myblog/DEPLOY.md /opt/myblog/backup/$TS/DEPLOY.md
cp -a /opt/myblog/DEPLOY.en.md /opt/myblog/backup/$TS/DEPLOY.en.md
cp -a /opt/myblog/VERSION /opt/myblog/backup/$TS/VERSION
cp -a /tmp/myblog-<version>-stage/myblog-linux-amd64 /opt/myblog/myblog
cp -a /tmp/myblog-<version>-stage/static/. /opt/myblog/static/
cp -a /tmp/myblog-<version>-stage/MANUAL.md /opt/myblog/MANUAL.md
cp -a /tmp/myblog-<version>-stage/MANUAL.en.md /opt/myblog/MANUAL.en.md
cp -a /tmp/myblog-<version>-stage/ADMIN_MANUAL.md /opt/myblog/ADMIN_MANUAL.md
cp -a /tmp/myblog-<version>-stage/ADMIN_MANUAL.en.md /opt/myblog/ADMIN_MANUAL.en.md
cp -a /tmp/myblog-<version>-stage/DEPLOY.md /opt/myblog/DEPLOY.md
cp -a /tmp/myblog-<version>-stage/DEPLOY.en.md /opt/myblog/DEPLOY.en.md
cp -a /tmp/myblog-<version>-stage/VERSION /opt/myblog/VERSION
systemctl start myblog
curl -fsS http://127.0.0.1:8080/healthz
```

The database, `/opt/myblog/.env`, systemd unit and Nginx configuration are not part of the upgrade package; do not overwrite them.

### 4.2 One-click deploy from GitHub Release

For an existing server, the release script performs download, verification, backup, replacement, health check and rollback:

```bash
# Deploy the tag in .env (MYBLOG_RELEASE_TAG)
bash deploy/deploy-release.sh

# Show what will be downloaded and which server will be used
bash deploy/deploy-release.sh --dry-run

# Override the tag
bash deploy/deploy-release.sh --tag v<version>
```

Behaviour:

- Downloads the package and `.sha256` from `https://github.com/<repo>/releases/download/<tag>/myblog-<version>-linux.tar.gz`.
- Verifies SHA256, checks the tar is readable and uploads it.
- Backs up the binary, `.env`, database and manuals on the server before replacing them.
- Restores the previous binary automatically if startup fails.
- Always uses `/opt/myblog/.env`; legacy `myblog.env` is migrated and kept as a symlink.
- Keeps the server's existing `.env` by default; set `MYBLOG_REPLACE_ENV=1` to overwrite it from local `.env`.

### 4.3 Repository upgrade scripts

- `deploy/upgrade-2.1.sh`: 2.0 → 2.1.
- `deploy/upgrade-2.2.sh`: 2.1 → 2.2, adds new environment variables while preserving the database, `.env`, systemd and Nginx.
- For minor 2.2.x upgrades without a dedicated script, use the generic steps in 4.1.

### 4.4 Manual-only update

Manuals are Markdown files read at runtime; no rebuild is needed:

```bash
install -m 644 MANUAL.md /opt/myblog/MANUAL.md
install -m 644 MANUAL.en.md /opt/myblog/MANUAL.en.md
install -m 644 ADMIN_MANUAL.md /opt/myblog/ADMIN_MANUAL.md
install -m 644 ADMIN_MANUAL.en.md /opt/myblog/ADMIN_MANUAL.en.md
install -m 644 DEPLOY.md /opt/myblog/DEPLOY.md
install -m 644 DEPLOY.en.md /opt/myblog/DEPLOY.en.md
```

Refresh `/admin/manual`; no restart is required. The Manual Center is available only in the admin area; the public site no longer shows a manual entry, and the old `/manual` URL redirects to the home page. If the version also changed, update `VERSION` and the binary.

### 4.5 Rollback

```bash
systemctl stop myblog
cp -a /opt/myblog/backup/<timestamp>/myblog /opt/myblog/myblog
systemctl start myblog
```

Back up `data/blog.db` before rolling back; both versions share the same SQLite database. An older version may not understand new tables or columns, so copy the database before a major-version rollback.

## 5. Launch checks

```bash
systemctl --no-pager --full status myblog
curl -fsS http://127.0.0.1:8080/healthz   # Nginx mode
curl -fsS http://127.0.0.1/healthz       # Direct mode on port 80
journalctl -u myblog -n 50 --no-pager
```

Admin entry `/admin`; system `/admin/system`; logs `/admin/logs`; analytics `/admin/access`; permissions `/admin/perms`.

Also verify:

```bash
sha256sum /opt/myblog/myblog /opt/myblog/static/style.css /opt/myblog/static/themes.css
cat /opt/myblog/VERSION
curl -s http://127.0.0.1/ | grep -o 'style.css?v=[^" ]*' | head -1
```

The `style.css?v=` string should change with each release. If it is still old, check that static files were replaced and Nginx is not caching them.

## 6. Nginx and HTTPS

CentOS 7's default repository does not provide an Nginx version supporting `ssl_reject_handshake`; add the official repository:

```bash
sudo yum install -y yum-utils
sudo yum-config-manager --add-repo https://nginx.org/packages/centos/7/x86_64/
sudo yum install -y nginx
sudo systemctl enable nginx
```

First certificate issuance:

```bash
sudo DOMAIN=blog.example.com EMAIL=you@example.com bash deploy/ssl/issue-cert.sh
```

Key behaviour:

- `listen 80 default_server; server_name _; return 444;` rejects IP and unknown-domain requests.
- The configured domain only allows `/.well-known/acme-challenge/`; everything else gets a 301 to HTTPS.
- `listen 443 ssl http2 default_server; ssl_reject_handshake on;` rejects unknown SNI.
- `acme.sh --install-cert --reloadcmd "nginx -t && systemctl reload nginx"` reloads after renewal.

If Nginx is older than 1.19, remove `ssl_reject_handshake` or upgrade from nginx.org.

If 443 is not yet allowed in the security group, obtain the certificate first with `SKIP_HTTPS=1` and keep serving over HTTP; switch to the HTTPS config once the port is open:

```bash
sudo SKIP_HTTPS=1 DOMAIN=blog.example.com EMAIL=you@example.com bash deploy/ssl/issue-cert.sh
# after allowing 443/TCP
sed "s/__DOMAIN__/blog.example.com/g" deploy/nginx/myblog-https.conf > /etc/nginx/conf.d/myblog.conf
nginx -t && systemctl reload nginx
```

Changing only Nginx without `.env` produces "403 on the domain, fine on the IP": `MYBLOG_ALLOWED_HOSTS` still lists the old IP. Restart the service after editing `.env`.

After enabling HTTPS, set in `/opt/myblog/.env`:

```bash
MYBLOG_PUBLIC_URL=https://blog.example.com
MYBLOG_BEHIND_PROXY=1
```

Otherwise sitemap, RSS and robots use HTTP URLs, and Secure-cookie detection is wrong. In Nginx mode, a port change edits only the first `listen`; when one server block has both 80 and 443, confirm which one to change.

## 7. Security groups and firewall

Open only the public ports actually used (normally 80/443). In Nginx mode, 8080 listens on loopback only and must not be exposed.

```bash
firewall-cmd --permanent --add-service=http
firewall-cmd --permanent --add-service=https
firewall-cmd --reload
```

Cloud security groups should also allow only 80/443.

## 8. Admin system and logs

`/admin/system` provides:

- Mode (direct/nginx), public URL, listen address, PID, RSS and uptime.
- systemd status (`systemctl is-active/is-enabled`).
- Database, log directory and disk usage.
- Port changes (direct writes `data/port.conf`; Nginx edits `listen` and reloads).
- Service restart (`systemctl restart <MYBLOG_SERVICE_NAME>`).
- Root partition expansion (`growpart` + `resize2fs`/`xfs_growfs`; expand the cloud disk first).

`/admin/logs` provides level, maximum file size, rotation count, retention, cleanup interval, file list and the last 300 lines.

> The log level is stored as configuration only; the standard library `log` still writes every line. Level filtering is not implemented.

### 8.1 IP database updates

Since 2.2.27 the IP database supports hot updates:

| Purpose | Path |
|---|---|
| External database (loaded first) | `/opt/myblog/data/ipdb/ip2region_v4.xdb` |
| Pre-replacement backups | `/opt/myblog/data/ipdb/backup/`, up to 8 copies |
| Built-in fallback | Compiled into the binary; restoring it deletes the external file |

**Site → IP database** configures an HTTPS source, periodic checks, check now, `.xdb` upload, rollback and built-in restore. Checks run every 24 hours by default, first one minute after start. Online updates download to a temp file, validate and test IPv4 lookups, back up the old database, rename atomically and hot-swap the reader without restarting.

Diagnostics:

```bash
ls -lh /opt/myblog/data/ipdb /opt/myblog/data/ipdb/backup
curl -s http://127.0.0.1:8080/healthz
journalctl -u myblog -n 50 --no-pager | grep -i ipdb
```

Notes:

- Sources must use HTTPS, contain no URL credentials and cannot be localhost or literal private IPs; DNS results are not blocked to avoid breaking proxies or CDNs.
- Download, validation or disk-write failures keep the old database and do not interrupt queries; the reason appears in the admin “last result”.
- The external database and backup directory must be writable by the service; running as root creates `data/ipdb` automatically.
- The release still embeds `data/ip2region_v4.xdb`; do not remove it. First installation needs no extra download.
- For a manual replacement, stop the service, place the new file at `data/ipdb/ip2region_v4.xdb`, start it and check source, SHA256 and test IP in `/admin/ipdb`. Do not overwrite the live file directly.

## 9. Backup and restore

Admin **Backup & migration**:

- **Download full-site package** bundles a consistent SQLite snapshot, uploads, theme CSS, `.env`, port file, Nginx, systemd and TLS configuration. Access records are part of the database. Runtime log files and old backups are excluded. `backup.json` records the version, creation time, configuration list and file checksums.
- **Automatic backup** is off by default; choose daily / every 3 days / weekly and 3/7/14/30 copies. Cleanup removes only `myblog-auto-*.tar.gz` generated by this app.
- **Restore** checks archive paths, gzip integrity, SQLite `quick_check` and core tables. New backups also have per-file checksums. Uploading only stages the package. **Restart and restore** backs up the current site and schedules replacement at startup. Unconfirmed tasks wait for confirmation or cancellation. Use a maintenance window to avoid concurrent writes.
- Automatic backups create the database snapshot in the backup directory. Manual downloads use the system temporary directory for the snapshot and archive. Check space on both volumes. Monitoring history lives in `data/metrics.json`, thumbnails in `data/thumbs` and media trash in `data/media-trash`. Back up trashed media separately if you need to keep it.
- Server configuration is not overwritten by default. Tick **Also restore server configuration** to overwrite `.env`, port file, Nginx, systemd and TLS; the system validates path consistency, port range, `nginx -t`, systemd `Restart=always` and certificate/key matching, and rolls back on failure.
- After a successful configuration restore the service restarts again to load the new `.env`. If the systemd unit is not `Restart=always`, it will not auto-restart and the page asks for a manual restart.
- Accounts, passwords, site settings and automatic-backup settings come from the package database; confirm the administrator password before restoring.
- The package `config/` directory is for manual review during migration or disaster recovery and **never overwrites** the live `.env`, port, Nginx, systemd or TLS files automatically.
- **Initialise data** clears posts (including Trash), downloads, messages, link requests, feedback and access logs while keeping users, groups, site settings, categories, friend links and IP rules. Uploads are optional and kept by default. A pre-initialise backup is created automatically.
- **Export posts JSON** is for post-level migration or archiving; **Import posts JSON** merges by title and creation time without duplicates.

Production daily backup example:

```bash
0 3 * * * cp -a /opt/myblog/data/blog.db /opt/myblog/backup/blog-$(date +\%F).db
```

Keep the last 7 days and never place backups in a web-accessible path.

For a manual restore, extract the package to a temporary directory, stop the service, replace `data/blog.db`, `static/uploads` and the needed configuration, then start and check `/healthz`. Back up the current database first. The admin restore feature requires systemd `Restart=always`; otherwise “Restart and restore” cannot bring the service back automatically.

## 10. Troubleshooting

Update the binary and `static/style.css` together. The binary includes the editor script and templates. On shutdown the service waits up to 120 seconds for HTTP requests to finish, then waits for workers and flushes logs. For systemd deployments, merge `TimeoutStopSec=150s` from `deploy/myblog.service` and run `systemctl daemon-reload` after editing the unit.

Authenticated large transfers get a 20-minute read deadline and a 22-minute write deadline. The Nginx templates set `proxy_read_timeout 22m` for uploads and backups. Other requests keep their original timeouts.

For an **HTTP 413** response, check the file size first. The limits are 12 MiB for article images, 300 MiB for video, 512 MiB for site restores, 20 MiB for music, 64 MiB for the IP database and 50 MiB for JSON post imports.

The Nginx templates keep the default request limit at `20m` and allow space for multipart form fields on five upload routes. Images and videos share one route. Updating the Go binary leaves an existing proxy configuration unchanged. Regenerate it under **Domain & HTTPS** or merge the shared proxy settings and upload locations from the matching template in `deploy/nginx/`, preserving the application port and any custom settings. After manual edits, run `nginx -t`. If it succeeds, run `systemctl reload nginx`.

| Symptom | Check |
|---|---|
| 403 `forbidden host` | `MYBLOG_ALLOWED_HOSTS` is missing the current domain/IP, or Nginx is not passing `Host` |
| 502 | Go is not running or not listening on 8080; check `journalctl -u myblog` |
| Direct mode cannot bind 80 | Nginx still owns 80; run `systemctl stop nginx && systemctl disable nginx` |
| System page shows unknown status / unreadable disk | Normal on Windows without systemctl/findmnt; full data appears on Linux |
| Site unreachable after a port change | Firewall or security group blocks the port; Nginx mode also run `nginx -t` |
| Certificate issuance fails | Security group blocks 80, or the domain is unresolved/unfiled |
| Upload fails | Check `client_max_body_size` and `MYBLOG_UPLOADS` permissions |
| Signed out immediately after login | With `MYBLOG_BEHIND_PROXY=1`, pass `X-Forwarded-Proto`; Secure cookies require HTTPS |
| Manual content is stale | `MANUAL*.md`, `ADMIN_MANUAL*.md` or `DEPLOY*.md` were not replaced, or browser cache; hard-refresh the public page |
| Analytics is empty | Analytics is disabled in site settings, or log retention is too short |
