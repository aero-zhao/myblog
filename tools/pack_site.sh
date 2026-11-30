#!/bin/bash
# 整站打包（复用 app.py 的 build_backup，数据库在线快照，不需要停服务）
# 用法：bash /opt/myblog/tools/pack_site.sh
set -e

SRC="${MYBLOG_DIR:-/opt/myblog}"
OUT="$SRC/backup"
mkdir -p "$OUT"
cd "$SRC"

python3 - "$OUT" <<'PY'
import os, sys
sys.path.insert(0, os.getcwd())
import app
data, name = app.build_backup()
out = os.path.join(sys.argv[1], name)
with open(out, "wb") as f:
    f.write(data)
print("打包完成：%s（%d 字节，%d 篇文章）" % (out, len(data), app.backup_counts()["posts"]))
PY

ls -lh "$OUT"/*.tar.gz | tail -1
