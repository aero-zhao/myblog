#!/usr/bin/env bash
set -euo pipefail

# 读取仓库根目录 .env，从 GitHub Release 下载 Linux 二进制包并部署到服务器。
# 服务器上的运行时配置固定为 /opt/myblog/.env（可用 MYBLOG_DIR 改目录）。
# 用法：
#   cp .env.example .env && vi .env
#   bash deploy/deploy-release.sh --dry-run
#   bash deploy/deploy-release.sh
#   bash deploy/deploy-release.sh --tag v2.3.0
#
# 说明：
#   - 默认保留服务器已有 .env；只有 MYBLOG_REPLACE_ENV=1 才用本地 .env 覆盖。
#   - 首次从旧版 myblog.env 迁移时，会自动复制为 .env 并保留旧文件备份。
#   - 启动失败会自动恢复上一版二进制。
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

# shellcheck source=env.sh
source "$ROOT/deploy/env.sh"
load_env_file "${MYBLOG_LOCAL_ENV:-$ROOT/.env}"

DRY_RUN=0
while [[ $# -gt 0 ]]; do
  case "$1" in
    --dry-run) DRY_RUN=1; shift ;;
    --tag) MYBLOG_RELEASE_TAG="${2:?--tag 需要版本，例如 v2.3.0}"; shift 2 ;;
    -h|--help)
      sed -n '2,18p' "$0"
      exit 0
      ;;
    *)
      echo "未知参数：$1" >&2
      exit 1
      ;;
  esac
done

HOST="${MYBLOG_DEPLOY_HOST:-}"
USER_NAME="${MYBLOG_DEPLOY_USER:-root}"
PORT="${MYBLOG_DEPLOY_PORT:-22}"
SSH_KEY="${MYBLOG_SSH_KEY:-$HOME/.ssh/id_site}"
DIR="${MYBLOG_DIR:-/opt/myblog}"
SERVICE="${MYBLOG_SERVICE_NAME:-myblog}"
REPLACE_ENV="${MYBLOG_REPLACE_ENV:-0}"
TAG="${MYBLOG_RELEASE_TAG:-latest}"
REPO="${MYBLOG_GITHUB_REPO:-}"
OUT_DIR="${MYBLOG_DOWNLOAD_DIR:-$ROOT/dist}"

case "$SSH_KEY" in
  "~/"*) SSH_KEY="$HOME/${SSH_KEY#\~/}" ;;
esac

if [[ -z "$HOST" ]]; then
  echo "缺少 MYBLOG_DEPLOY_HOST，请在 .env 中设置服务器地址" >&2
  exit 1
fi
if [[ -z "$REPO" ]]; then
  REPO="$(git remote get-url origin | sed -E 's#(git@github.com:|https://github.com/)##; s#\.git$##')"
fi

resolve_tag() {
  if [[ "$TAG" != "latest" ]]; then
    return 0
  fi
  if command -v gh >/dev/null 2>&1; then
    TAG="$(gh release view --repo "$REPO" --json tagName -q .tagName)"
  else
    TAG="$(curl -fsSL "https://api.github.com/repos/$REPO/releases/latest" \
      | grep -o '"tag_name": *"[^"]*"' | head -1 \
      | sed -E 's/.*"([^"]+)"$/\1/')"
  fi
  if [[ -z "$TAG" ]]; then
    echo "无法解析最新 Release，请在 .env 设置 MYBLOG_RELEASE_TAG=v2.3.0" >&2
    exit 1
  fi
}

resolve_tag
if [[ "$TAG" != v* ]]; then
  echo "TAG 必须形如 v2.3.0，当前：$TAG" >&2
  exit 1
fi

VERSION="${TAG#v}"
ASSET="${MYBLOG_RELEASE_ASSET:-myblog-$VERSION-linux.tar.gz}"
URL="https://github.com/$REPO/releases/download/$TAG/$ASSET"
HEALTH_ADDR="${MYBLOG_ADDR:-127.0.0.1:8080}"
HEALTH_ADDR="${HEALTH_ADDR/0.0.0.0/127.0.0.1}"

echo "仓库：$REPO"
echo "版本：$TAG"
echo "资产：$ASSET"
echo "服务器：$USER_NAME@$HOST:$PORT"
echo "目录：$DIR"
echo "配置：$DIR/.env（保留已有配置=$([[ "$REPLACE_ENV" == "1" ]] && echo 否 || echo 是)）"
echo "下载：$URL"

if [[ "$DRY_RUN" == "1" ]]; then
  echo "dry-run：不下载、不连接服务器"
  exit 0
fi

if [[ ! -f "$SSH_KEY" ]]; then
  echo "SSH 私钥不存在：$SSH_KEY" >&2
  exit 1
fi

TMP="$OUT_DIR/$TAG"
mkdir -p "$TMP"
echo "下载发布包..."
curl -fL --retry 3 --connect-timeout 10 -o "$TMP/$ASSET" "$URL"
curl -fL --retry 3 --connect-timeout 10 -o "$TMP/$ASSET.sha256" "$URL.sha256"
(
  cd "$TMP"
  sha256sum -c "$ASSET.sha256"
)
tar -tzf "$TMP/$ASSET" >/dev/null

# 生成服务器运行时 .env；不包含 SSH、GitHub 等部署侧变量。
RUNTIME_ENV="$TMP/runtime.env"
DOMAIN="${MYBLOG_DOMAIN:-$HOST}"
ALLOWED="${MYBLOG_ALLOWED_HOSTS:-$DOMAIN}"
ADDR="${MYBLOG_ADDR:-127.0.0.1:8080}"
MODE="${MYBLOG_MODE:-nginx}"
if [[ "$MODE" == "direct" && -z "${MYBLOG_ADDR:-}" ]]; then
  ADDR="0.0.0.0:${MYBLOG_PUBLIC_PORT:-80}"
fi
if [[ -n "${MYBLOG_BEHIND_PROXY:-}" ]]; then
  BEHIND_PROXY="$MYBLOG_BEHIND_PROXY"
elif [[ "$MODE" == "direct" ]]; then
  BEHIND_PROXY=0
else
  BEHIND_PROXY=1
fi
cat > "$RUNTIME_ENV" <<EOF
MYBLOG_MODE=$MODE
MYBLOG_ADDR=$ADDR
MYBLOG_BASE_DIR=$DIR
MYBLOG_DOMAIN=$DOMAIN
MYBLOG_ALLOWED_HOSTS=$ALLOWED
MYBLOG_BEHIND_PROXY=$BEHIND_PROXY
MYBLOG_DB=$DIR/data/blog.db
MYBLOG_STATIC=$DIR/static
MYBLOG_UPLOADS=$DIR/static/uploads
MYBLOG_LOG_DIR=$DIR/logs
MYBLOG_BACKUP_DIR=$DIR/backup
MYBLOG_SERVICE_NAME=$SERVICE
MYBLOG_ENV_FILE=$DIR/.env
MYBLOG_NGINX_CONF=${MYBLOG_NGINX_CONF:-/etc/nginx/conf.d/myblog.conf}
MYBLOG_PUBLIC_URL=${MYBLOG_PUBLIC_URL:-}
MYBLOG_TLS_CERT=${MYBLOG_TLS_CERT:-}
MYBLOG_TLS_KEY=${MYBLOG_TLS_KEY:-}
MYBLOG_AUTOTLS=${MYBLOG_AUTOTLS:-0}
EOF
chmod 600 "$RUNTIME_ENV"

SSH_OPTS=(-i "$SSH_KEY" -p "$PORT" -o BatchMode=yes -o StrictHostKeyChecking=accept-new -o ConnectTimeout=10)
SCP_OPTS=(-i "$SSH_KEY" -P "$PORT" -o BatchMode=yes -o StrictHostKeyChecking=accept-new -o ConnectTimeout=10)
REMOTE_TMP="/tmp/myblog-release-$TAG"

echo "上传到服务器临时目录..."
ssh "${SSH_OPTS[@]}" "$USER_NAME@$HOST" "rm -rf '$REMOTE_TMP' && mkdir -p '$REMOTE_TMP'"
scp "${SCP_OPTS[@]}" "$TMP/$ASSET" "$TMP/$ASSET.sha256" "$RUNTIME_ENV" \
  "$USER_NAME@$HOST:$REMOTE_TMP/"

echo "远端安装..."
ssh "${SSH_OPTS[@]}" "$USER_NAME@$HOST" bash -s -- \
  "$DIR" "$SERVICE" "$TAG" "$REMOTE_TMP/$ASSET" "$REMOTE_TMP/runtime.env" "$REPLACE_ENV" "$HEALTH_ADDR" <<'REMOTE'
set -euo pipefail
DIR="$1"
SERVICE="$2"
TAG="$3"
ASSET="$4"
RUNTIME_ENV="$5"
REPLACE_ENV="$6"
HEALTH_ADDR="$7"

STAMP="$(date +%Y-%m-%d-%H%M%S)"
STAGE="$DIR/.deploy-$TAG-$STAMP"
BACKUP="$DIR/backup/deploy-$TAG-$STAMP"
mkdir -p "$STAGE" "$BACKUP" "$DIR/backup" "$DIR/data" "$DIR/logs" "$DIR/static/uploads" "$DIR/themes"

if [[ ! -f "$ASSET" ]]; then
  echo "发布包不存在：$ASSET" >&2
  exit 1
fi
tar -xzf "$ASSET" -C "$STAGE"

echo "停止服务..."
systemctl stop "$SERVICE" 2>/dev/null || true

echo "备份当前版本到 $BACKUP"
for f in myblog .env myblog.env MANUAL.md MANUAL.en.md ADMIN_MANUAL.md ADMIN_MANUAL.en.md DEPLOY.md DEPLOY.en.md VERSION; do
  [[ -e "$DIR/$f" ]] && cp -a "$DIR/$f" "$BACKUP/"
done
for f in style.css themes.css backgrounds.css skins.css kb.css; do
  [[ -f "$DIR/static/$f" ]] && cp -a "$DIR/static/$f" "$BACKUP/"
done
[[ -f "$DIR/data/blog.db" ]] && cp -a "$DIR/data/blog.db" "$BACKUP/blog.db"

STARTED=0
restore_old() {
  if [[ "$STARTED" != "1" ]]; then
    echo "部署失败，恢复旧二进制..." >&2
    [[ -f "$BACKUP/myblog" ]] && cp -a "$BACKUP/myblog" "$DIR/myblog"
    systemctl start "$SERVICE" 2>/dev/null || true
  fi
}
trap restore_old EXIT

install -m 755 "$STAGE/myblog-linux-amd64" "$DIR/myblog"
install -m 644 "$STAGE/static/style.css" "$DIR/static/style.css"
[[ -f "$STAGE/static/themes.css" ]] && install -m 644 "$STAGE/static/themes.css" "$DIR/static/themes.css"
[[ -f "$STAGE/static/backgrounds.css" ]] && install -m 644 "$STAGE/static/backgrounds.css" "$DIR/static/backgrounds.css"
[[ -f "$STAGE/static/skins.css" ]] && install -m 644 "$STAGE/static/skins.css" "$DIR/static/skins.css"
install -m 644 "$STAGE/static/kb.css" "$DIR/static/kb.css"
if [[ -d "$STAGE/static/bg" ]]; then
  mkdir -p "$DIR/static/bg"
  install -m 644 "$STAGE"/static/bg/*.jpg "$DIR/static/bg/"
fi
if [[ -d "$STAGE/static/music" ]]; then
  mkdir -p "$DIR/static/music"
  install -m 644 "$STAGE"/static/music/* "$DIR/static/music/"
fi
install -m 644 "$STAGE/MANUAL.md" "$DIR/MANUAL.md"
install -m 644 "$STAGE/MANUAL.en.md" "$DIR/MANUAL.en.md"
install -m 644 "$STAGE/ADMIN_MANUAL.md" "$DIR/ADMIN_MANUAL.md"
install -m 644 "$STAGE/ADMIN_MANUAL.en.md" "$DIR/ADMIN_MANUAL.en.md"
install -m 644 "$STAGE/DEPLOY.md" "$DIR/DEPLOY.md"
install -m 644 "$STAGE/DEPLOY.en.md" "$DIR/DEPLOY.en.md"
[[ -f "$STAGE/THEME.md" ]] && install -m 644 "$STAGE/THEME.md" "$DIR/THEME.md"
[[ -f "$STAGE/THEME.en.md" ]] && install -m 644 "$STAGE/THEME.en.md" "$DIR/THEME.en.md"
install -m 644 "$STAGE/VERSION" "$DIR/VERSION"

if [[ ! -f "$DIR/.env" ]]; then
  if [[ -f "$DIR/myblog.env" && ! -L "$DIR/myblog.env" ]]; then
    echo "迁移旧配置：myblog.env -> .env"
    cp -a "$DIR/myblog.env" "$DIR/.env"
  else
    echo "写入新的 .env"
    install -m 600 "$RUNTIME_ENV" "$DIR/.env"
  fi
elif [[ "$REPLACE_ENV" == "1" ]]; then
  echo "按 MYBLOG_REPLACE_ENV=1 覆盖 .env（旧文件已备份）"
  install -m 600 "$RUNTIME_ENV" "$DIR/.env"
else
  echo "保留服务器现有 .env"
fi
chmod 600 "$DIR/.env"
if [[ -e "$DIR/myblog.env" && ! -L "$DIR/myblog.env" ]]; then
  cp -a "$DIR/myblog.env" "$BACKUP/myblog.env.legacy"
  rm -f "$DIR/myblog.env"
fi
ln -sfn .env "$DIR/myblog.env"

if grep -q '^MYBLOG_ENV_FILE=' "$DIR/.env"; then
  sed -i "s#^MYBLOG_ENV_FILE=.*#MYBLOG_ENV_FILE=$DIR/.env#" "$DIR/.env"
else
  printf 'MYBLOG_ENV_FILE=%s\n' "$DIR/.env" >> "$DIR/.env"
fi

if [[ -f "$STAGE/deploy/myblog.service" ]]; then
  install -m 644 "$STAGE/deploy/myblog.service" /etc/systemd/system/myblog.service
fi
systemctl daemon-reload
systemctl enable "$SERVICE" >/dev/null 2>&1 || true

echo "启动服务..."
systemctl restart "$SERVICE"
sleep 3
if ! curl -fsS "http://$HEALTH_ADDR/healthz" >/dev/null; then
  echo "健康检查失败：http://$HEALTH_ADDR/healthz" >&2
  systemctl --no-pager --full status "$SERVICE" | sed -n '1,20p' >&2 || true
  exit 1
fi

STARTED=1
trap - EXIT
echo "健康检查通过：$TAG"
echo "备份：$BACKUP"
systemctl --no-pager --full status "$SERVICE" | sed -n '1,8p' || true
REMOTE

echo "部署完成：https://github.com/$REPO/releases/tag/$TAG"
echo "站点：http://$HOST/"
