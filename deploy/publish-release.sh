#!/usr/bin/env bash
set -euo pipefail

# 读取仓库根目录 .env，构建当前 VERSION 的 Linux 二进制包并发布到 GitHub Release。
# 用法：
#   cp .env.example .env && vi .env
#   bash deploy/publish-release.sh --dry-run
#   bash deploy/publish-release.sh
# 前置：VERSION 已更新、tag 已推送、gh 已登录且对仓库有写权限。
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

DRY_RUN=0
if [[ "${1:-}" == "--dry-run" ]]; then
  DRY_RUN=1
fi

# shellcheck source=env.sh
source "$ROOT/deploy/env.sh"
load_env_file "${MYBLOG_LOCAL_ENV:-$ROOT/.env}"

VERSION="$(tr -d '[:space:]' < VERSION)"
TAG="v$VERSION"
REPO="${MYBLOG_GITHUB_REPO:-}"
OUT_DIR="${MYBLOG_RELEASE_DIR:-$ROOT/dist}"

if [[ -z "$VERSION" ]]; then
  echo "VERSION 为空" >&2
  exit 1
fi
if [[ -z "$REPO" ]]; then
  REPO="$(git remote get-url origin | sed -E 's#(git@github.com:|https://github.com/)##; s#\.git$##')"
fi
if ! command -v gh >/dev/null 2>&1; then
  echo "未找到 gh，请先安装 GitHub CLI 并执行 gh auth login" >&2
  exit 1
fi

echo "版本：$VERSION"
echo "仓库：$REPO"
echo "输出：$OUT_DIR"

bash "$ROOT/deploy/package-linux.sh" "$OUT_DIR"

ARCHIVE="$OUT_DIR/myblog-$VERSION-linux.tar.gz"
CHECKSUM="$ARCHIVE.sha256"
if [[ ! -f "$ARCHIVE" ]]; then
  echo "发布包不存在：$ARCHIVE" >&2
  exit 1
fi

(
  cd "$OUT_DIR"
  sha256sum "$(basename "$ARCHIVE")" > "$(basename "$CHECKSUM")"
)
echo "校验文件：$CHECKSUM"
if [[ "$DRY_RUN" == "1" ]]; then
  echo "dry-run：不创建 Release、不上传资产"
  exit 0
fi

if gh release view "$TAG" --repo "$REPO" >/dev/null 2>&1; then
  echo "Release $TAG 已存在，覆盖上传资产"
  gh release upload "$TAG" "$ARCHIVE" "$CHECKSUM" --repo "$REPO" --clobber
else
  echo "创建 Release $TAG"
  gh release create "$TAG" "$ARCHIVE" "$CHECKSUM" \
    --repo "$REPO" --title "$TAG" --generate-notes
fi

echo "发布完成：https://github.com/$REPO/releases/tag/$TAG"
