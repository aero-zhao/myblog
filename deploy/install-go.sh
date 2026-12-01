#!/usr/bin/env bash
set -euo pipefail

# 2.1.0 起安装入口按模式分流，保留旧文件名兼容已有文档。
#   cp .env.example .env && vi .env && sudo bash deploy/install-go.sh
#   sudo MODE=direct bash deploy/install-go.sh
REPO="$(cd "$(dirname "$0")" && pwd)/.."
# shellcheck source=env.sh
source "$REPO/deploy/env.sh"
load_env_file "${MYBLOG_LOCAL_ENV:-$REPO/.env}"

MODE="${MYBLOG_INSTALL_MODE:-${MODE:-nginx}}"

case "$MODE" in
  direct)
    exec bash "$(cd "$(dirname "$0")" && pwd)/install-direct.sh"
    ;;
  nginx)
    exec bash "$(cd "$(dirname "$0")" && pwd)/install-nginx.sh"
    ;;
  *)
    echo "未知 MODE=$MODE，只支持 direct 或 nginx" >&2
    exit 1
    ;;
esac
