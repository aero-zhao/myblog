#!/bin/bash
# 兼容旧入口：实际执行同目录 install.sh
set -e
cd "$(dirname "$0")"
exec bash ./install.sh "$@"
