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
install -d -m 755 "$STAGE/static/uploads" "$STAGE/deploy"

CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  go build -trimpath -ldflags "-s -w" -o "$STAGE/myblog-linux-amd64" .

install -m 644 static/style.css "$STAGE/static/style.css"
install -m 644 static/themes.css "$STAGE/static/themes.css"
[[ -f static/backgrounds.css ]] && install -m 644 static/backgrounds.css "$STAGE/static/backgrounds.css"
[[ -f static/skins.css ]] && install -m 644 static/skins.css "$STAGE/static/skins.css"
install -m 644 static/kb.css "$STAGE/static/kb.css"
if [[ -d static/bg ]]; then
  install -d -m 755 "$STAGE/static/bg"
  for f in static/bg/*.jpg; do [[ -f "$f" ]] && install -m 644 "$f" "$STAGE/static/bg/"; done
fi
if [[ -d static/music ]]; then
  install -d -m 755 "$STAGE/static/music"
  for f in static/music/*; do [[ -f "$f" ]] && install -m 644 "$f" "$STAGE/static/music/"; done
fi
[[ -f static/uploads/.gitkeep ]] && install -m 644 static/uploads/.gitkeep "$STAGE/static/uploads/.gitkeep"
install -m 644 MANUAL.md "$STAGE/MANUAL.md"
install -m 644 MANUAL.en.md "$STAGE/MANUAL.en.md"
install -m 644 ADMIN_MANUAL.md "$STAGE/ADMIN_MANUAL.md"
install -m 644 ADMIN_MANUAL.en.md "$STAGE/ADMIN_MANUAL.en.md"
install -m 644 DEPLOY.md "$STAGE/DEPLOY.md"
install -m 644 DEPLOY.en.md "$STAGE/DEPLOY.en.md"
[[ -f THEME.md ]] && install -m 644 THEME.md "$STAGE/THEME.md"
[[ -f THEME.en.md ]] && install -m 644 THEME.en.md "$STAGE/THEME.en.md"
install -m 644 README.md "$STAGE/README.md"
install -m 644 VERSION "$STAGE/VERSION"
install -m 644 .env.example "$STAGE/.env.example"

install -m 755 deploy/env.sh "$STAGE/deploy/env.sh"
install -m 755 deploy/install-go.sh "$STAGE/deploy/install-go.sh"
install -m 755 deploy/install-nginx.sh "$STAGE/deploy/install-nginx.sh"
install -m 755 deploy/install-direct.sh "$STAGE/deploy/install-direct.sh"
install -m 755 deploy/upgrade-2.2.sh "$STAGE/deploy/upgrade-2.2.sh"
install -m 644 deploy/myblog.service "$STAGE/deploy/myblog.service"

tar -czf "$ARCHIVE" -C "$STAGE" \
  myblog-linux-amd64 static MANUAL.md MANUAL.en.md ADMIN_MANUAL.md ADMIN_MANUAL.en.md DEPLOY.md DEPLOY.en.md THEME.md THEME.en.md README.md VERSION .env.example deploy

echo "发布包：$ARCHIVE"
sha256sum "$ARCHIVE"
tar -tzf "$ARCHIVE"
