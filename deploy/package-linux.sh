#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

VERSION="$(tr -d '[:space:]' < VERSION)"
OUT_DIR="${1:-dist}"
STAGE="$OUT_DIR/myblog-$VERSION-linux"
ARCHIVE="$OUT_DIR/myblog-$VERSION-linux.tar.gz"

if [[ -z "$VERSION" ]]; then
  echo "VERSION 为空" >&2
  exit 1
fi

rm -rf "$STAGE"
install -d -m 755 "$STAGE/static/uploads"

CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  go build -trimpath -ldflags "-s -w" -o "$STAGE/myblog-linux-amd64" .

install -m 644 static/style.css "$STAGE/static/style.css"
install -m 644 static/themes.css "$STAGE/static/themes.css"
[[ -f static/uploads/.gitkeep ]] && install -m 644 static/uploads/.gitkeep "$STAGE/static/uploads/.gitkeep"
install -m 644 MANUAL.md "$STAGE/MANUAL.md"
install -m 644 DEPLOY.md "$STAGE/DEPLOY.md"
install -m 644 VERSION "$STAGE/VERSION"

tar -czf "$ARCHIVE" -C "$STAGE" \
  myblog-linux-amd64 static MANUAL.md DEPLOY.md VERSION

echo "发布包：$ARCHIVE"
sha256sum "$ARCHIVE"
tar -tzf "$ARCHIVE"
