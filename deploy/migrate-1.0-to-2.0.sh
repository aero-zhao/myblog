#!/usr/bin/env bash
set -euo pipefail

# 1.0（Python）→ 2.0（Go）迁移脚本。
# 只做应用层切换，不安装 Nginx、不签发证书；域名/SSL 按 deploy/ssl/README.md 再做。
#
# 用法：
#   cp .env.example .env && vi .env
#   sudo bash deploy/migrate-1.0-to-2.0.sh
#   sudo DOMAIN=blog.example.com MYBLOG_DIR=/data/myblog bash deploy/migrate-1.0-to-2.0.sh

REPO="$(cd "$(dirname "$0")/.." && pwd)"
# shellcheck source=env.sh
source "$REPO/deploy/env.sh"
load_env_file "${MYBLOG_LOCAL_ENV:-$REPO/.env}"

DIR="${MYBLOG_DIR:-/opt/myblog}"
DOMAIN="${MYBLOG_DOMAIN:-${DOMAIN:-}}"
ALLOWED="${MYBLOG_ALLOWED_HOSTS:-$DOMAIN}"
BIN_SRC="${MYBLOG_BIN:-$REPO/myblog-linux-amd64}"
STAMP="$(date +%F-%H%M%S)"

if [[ $EUID -ne 0 ]]; then
  echo "请用 root 执行：sudo DOMAIN=你的域名 bash $0" >&2
  exit 1
fi
if [[ -z "$DOMAIN" ]]; then
  echo "必须设置 DOMAIN：sudo DOMAIN=你的域名 bash $0" >&2
  echo "没有域名时不要切 Go 版；应用只信任白名单 Host，公网 IP 会 403。" >&2
  exit 1
fi
if [[ ! -x "$BIN_SRC" ]]; then
  echo "找不到 Linux 二进制：$BIN_SRC" >&2
  exit 1
fi
if [[ ! -f "$DIR/data/blog.db" ]]; then
  echo "$DIR/data/blog.db 不存在，拒绝迁移。" >&2
  exit 1
fi

echo "[1/7] 备份 1.0（数据库 + 程序 + 样式 + systemd 单元）"
mkdir -p "$DIR/backup" "$DIR/legacy"
tar czf "$DIR/backup/myblog-prepython-$STAMP.tar.gz" \
  -C "$DIR" \
  data/blog.db app.py static/style.css static/themes.css 2>/dev/null || \
  tar czf "$DIR/backup/myblog-prepython-$STAMP.tar.gz" -C "$DIR" data/blog.db static/style.css 2>/dev/null || true
if [[ -f /etc/systemd/system/myblog.service ]]; then
  cp -a /etc/systemd/system/myblog.service "$DIR/backup/myblog.service.python-$STAMP"
fi
cp -a "$DIR/data/blog.db" "$DIR/backup/blog-prepython-$STAMP.db"

echo "[2/7] 停止 1.0 服务"
systemctl stop myblog 2>/dev/null || true
id myblog >/dev/null 2>&1 || useradd --system --home "$DIR" --shell /usr/sbin/nologin myblog

echo "[3/7] 安装 2.0 二进制"
install -m 755 "$BIN_SRC" "$DIR/myblog"

echo "[4/7] 归档 Python 入口"
if [[ -f "$DIR/app.py" && ! -f "$DIR/legacy/app.py" ]]; then
  mv "$DIR/app.py" "$DIR/legacy/app.py"
fi
[[ -f "$DIR/install.sh" && ! -f "$DIR/legacy/install-python.sh" ]] && mv "$DIR/install.sh" "$DIR/legacy/install-python.sh" || true
[[ -f "$DIR/deploy.sh" && ! -f "$DIR/legacy/deploy-python.sh" ]] && mv "$DIR/deploy.sh" "$DIR/legacy/deploy-python.sh" || true
[[ -f "$DIR/requirements.txt" && ! -f "$DIR/legacy/requirements.txt" ]] && mv "$DIR/requirements.txt" "$DIR/legacy/requirements.txt" || true

echo "[5/7] 修正属主与目录"
install -d -o myblog -g myblog -m 755 "$DIR/data" "$DIR/logs" "$DIR/backup" "$DIR/static" "$DIR/static/uploads"
chown -R myblog:myblog "$DIR/data" "$DIR/logs" "$DIR/backup" "$DIR/static"
chmod 600 "$DIR/data/blog.db" || true

echo "[6/7] 写环境变量并注册 systemd"
if [[ ! -f "$DIR/.env" ]]; then
  if [[ -f "$DIR/myblog.env" ]]; then
    cp -a "$DIR/myblog.env" "$DIR/.env"
  else
    cat > "$DIR/.env" <<EOF
MYBLOG_MODE=nginx
MYBLOG_ADDR=127.0.0.1:8080
MYBLOG_BASE_DIR=$DIR
MYBLOG_DOMAIN=$DOMAIN
MYBLOG_ALLOWED_HOSTS=$ALLOWED
MYBLOG_BEHIND_PROXY=1
MYBLOG_DB=$DIR/data/blog.db
MYBLOG_STATIC=$DIR/static
MYBLOG_UPLOADS=$DIR/static/uploads
MYBLOG_LOG_DIR=$DIR/logs
MYBLOG_BACKUP_DIR=$DIR/backup
MYBLOG_SERVICE_NAME=myblog
MYBLOG_ENV_FILE=$DIR/.env
EOF
  fi
  chown myblog:myblog "$DIR/.env"
  chmod 600 "$DIR/.env"
fi
link_legacy_env "$DIR"
point_env_file "$DIR"
install -m 644 "$REPO/deploy/myblog.service" /etc/systemd/system/myblog.service
systemctl daemon-reload
systemctl enable myblog
systemctl restart myblog
sleep 2

echo "[7/7] 健康检查"
if curl -fsS -H "Host: $DOMAIN" http://127.0.0.1:8080/healthz >/dev/null; then
  echo "切换成功：Go 2.0 已在 127.0.0.1:8080 运行"
  echo "下一步：配置 Nginx 与证书，见 deploy/ssl/README.md"
else
  echo "健康检查失败，查看 journalctl -u myblog -n 80 --no-pager" >&2
  echo "数据库备份：$DIR/backup/blog-prepython-$STAMP.db" >&2
  echo "回滚：恢复 $DIR/backup/myblog.service.python-$STAMP 并 systemctl daemon-reload && systemctl restart myblog" >&2
  exit 1
fi
