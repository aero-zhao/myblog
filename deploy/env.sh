#!/usr/bin/env bash
# 统一的 .env 读取函数：只导出变量，不执行业务逻辑。
# 用法：source deploy/env.sh; load_env_file "$REPO/.env"

load_env_file() {
  local file="${1:-}"
  if [[ -z "$file" || ! -f "$file" ]]; then
    return 0
  fi
  set -a
  # shellcheck disable=SC1090
  . "$file"
  set +a
}

# 以 .env 为唯一运行配置，同时保留旧的 myblog.env 路径（符号链接）。
link_legacy_env() {
  local dir="${1:-/opt/myblog}"
  local stamp
  stamp="$(date +%Y%m%d-%H%M%S)"
  if [[ -e "$dir/myblog.env" && ! -L "$dir/myblog.env" ]]; then
    cp -a "$dir/myblog.env" "$dir/myblog.env.bak-$stamp"
  fi
  ln -sfn .env "$dir/myblog.env"
}

# 把 .env 里的 MYBLOG_ENV_FILE 指向新的 .env。
point_env_file() {
  local dir="${1:-/opt/myblog}"
  local file="$dir/.env"
  [[ -f "$file" ]] || return 0
  if grep -q '^MYBLOG_ENV_FILE=' "$file"; then
    sed -i "s#^MYBLOG_ENV_FILE=.*#MYBLOG_ENV_FILE=$file#" "$file"
  else
    printf 'MYBLOG_ENV_FILE=%s\n' "$file" >> "$file"
  fi
}
