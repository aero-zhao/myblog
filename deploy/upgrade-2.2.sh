#!/usr/bin/env bash
set -euo pipefail

# 2.1 -> 2.2 原地升级：只替换二进制与静态样式，保留数据库、env、systemd 与 Nginx 配置。
# 用法：sudo bash deploy/upgrade-2.2.sh
DIR="${MYBLOG_DIR:-/opt/myblog}"
REPO="$(cd "$(dirname "$0")/.." && pwd)"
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
install -d -m 755 "$DIR/backup"
tar czf "$DIR/backup/myblog-before-2.2.0-$STAMP.tar.gz" -C "$DIR" data logs myblog.env 2>/dev/null || true
if [[ -f "$DIR/myblog" ]]; then
  cp -a "$DIR/myblog" "$DIR/myblog.bak-$STAMP"
fi

install -m 755 "$BIN_SRC" "$DIR/myblog"
install -m 644 "$REPO/static/style.css" "$DIR/static/style.css"
[[ -f "$REPO/static/themes.css" ]] && install -m 644 "$REPO/static/themes.css" "$DIR/static/themes.css"

systemctl restart myblog
if systemctl is-active --quiet nginx; then
  nginx -t && systemctl reload nginx
fi

sleep 2
systemctl --no-pager --full status myblog | sed -n '1,12p' || true
curl -fsS http://127.0.0.1:8080/healthz >/dev/null && echo "健康检查通过：/healthz"
echo "升级完成：$DIR；数据库迁移与索引会在首次启动时自动执行。"
echo "回滚：cp -a $DIR/myblog.bak-$STAMP $DIR/myblog && systemctl restart myblog"
echo "备份：$DIR/backup/myblog-before-2.2.0-$STAMP.tar.gz"
