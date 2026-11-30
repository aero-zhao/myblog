#!/usr/bin/env bash
set -euo pipefail

# 2.1.0 起安装入口按模式分流，保留旧文件名兼容已有文档。
#   sudo MODE=direct PUBLIC_PORT=80 bash deploy/install-go.sh
#   sudo MODE=nginx  PUBLIC_PORT=80 APP_PORT=8080 bash deploy/install-go.sh
MODE="${MODE:-nginx}"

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
