#!/usr/bin/env bash
set -euo pipefail

# 2.2.x 原地升级（也适用于 2.1 -> 2.2）：替换二进制、静态样式、手册与 VERSION，
# 保留数据库、.env、systemd 与 Nginx 配置。
# 用法：cp .env.example .env && vi .env && sudo bash deploy/upgrade-2.2.sh
REPO="$(cd "$(dirname "$0")/.." && pwd)"
# shellcheck source=env.sh
source "$REPO/deploy/env.sh"
load_env_file "${MYBLOG_LOCAL_ENV:-$REPO/.env}"

DIR="${MYBLOG_DIR:-/opt/myblog}"
BIN_SRC="${MYBLOG_BIN:-$REPO/myblog-linux-amd64}"
if [[ ! -f "$BIN_SRC" && -f "$REPO/myblog" ]]; then
  BIN_SRC="$REPO/myblog"
fi

if [[ $EUID -ne 0 ]]; then
  echo "请用 root 执行" >&2
  exit 1
fi
if [[ ! -f "$BIN_SRC" ]]; then
  echo "找不到 Linux 二进制：$BIN_SRC" >&2
  exit 1
fi
if [[ ! -f "$DIR/data/blog.db" ]]; then
  echo "找不到数据库：$DIR/data/blog.db" >&2
  exit 1
fi

STAMP="$(date +%Y-%m-%d-%H%M%S)"
OLD_VERSION="$(tr -d '[:space:]' < "$DIR/VERSION" 2>/dev/null || true)"
OLD_VERSION="${OLD_VERSION:-old}"
install -d -m 755 "$DIR/backup"

# 旧安装只有 myblog.env；首次升级时迁移为 .env。
if [[ ! -f "$DIR/.env" && -f "$DIR/myblog.env" ]]; then
  cp -a "$DIR/myblog.env" "$DIR/.env"
  chmod 600 "$DIR/.env"
fi
if [[ ! -f "$DIR/.env" ]]; then
  echo "缺少运行配置：$DIR/.env（可从仓库 .env.example 复制后修改）" >&2
  exit 1
fi

tar czf "$DIR/backup/myblog-before-$OLD_VERSION-$STAMP.tar.gz" -C "$DIR" data logs .env myblog.env MANUAL.md MANUAL.en.md ADMIN_MANUAL.md ADMIN_MANUAL.en.md DEPLOY.md DEPLOY.en.md VERSION 2>/dev/null || true
link_legacy_env "$DIR"
point_env_file "$DIR"
if [[ -f "$DIR/myblog" ]]; then
  cp -a "$DIR/myblog" "$DIR/myblog.bak-$STAMP"
fi

install -m 755 "$BIN_SRC" "$DIR/myblog"
install -m 644 "$REPO/static/style.css" "$DIR/static/style.css"
[[ -f "$REPO/static/themes.css" ]] && install -m 644 "$REPO/static/themes.css" "$DIR/static/themes.css"
install -m 644 "$REPO/MANUAL.md" "$DIR/MANUAL.md"
install -m 644 "$REPO/MANUAL.en.md" "$DIR/MANUAL.en.md"
install -m 644 "$REPO/ADMIN_MANUAL.md" "$DIR/ADMIN_MANUAL.md"
install -m 644 "$REPO/ADMIN_MANUAL.en.md" "$DIR/ADMIN_MANUAL.en.md"
install -m 644 "$REPO/DEPLOY.md" "$DIR/DEPLOY.md"
install -m 644 "$REPO/DEPLOY.en.md" "$DIR/DEPLOY.en.md"
install -m 644 "$REPO/VERSION" "$DIR/VERSION"

if [[ -f "$REPO/deploy/myblog.service" ]]; then
  install -m 644 "$REPO/deploy/myblog.service" /etc/systemd/system/myblog.service
  systemctl daemon-reload
fi

systemctl restart myblog
if systemctl is-active --quiet nginx; then
  nginx -t && systemctl reload nginx
fi

sleep 2
systemctl --no-pager --full status myblog | sed -n '1,12p' || true
HEALTH_ADDR="${MYBLOG_ADDR:-127.0.0.1:8080}"
HEALTH_ADDR="${HEALTH_ADDR/0.0.0.0/127.0.0.1}"
curl -fsS "http://$HEALTH_ADDR/healthz" >/dev/null && echo "健康检查通过：/healthz"
echo "升级完成：$DIR；数据库迁移与索引会在首次启动时自动执行。"
echo "回滚：cp -a $DIR/myblog.bak-$STAMP $DIR/myblog && systemctl restart myblog"
echo "备份：$DIR/backup/myblog-before-$OLD_VERSION-$STAMP.tar.gz"
