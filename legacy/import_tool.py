# -*- coding: utf-8 -*-
"""从站点归档页抓取文章列表并批量导入到本地博客。

用法（在服务器上）：
  python3 import_tool.py --list-only
  python3 import_tool.py --keyword AI,Dify,LangBot,大模型
  python3 import_tool.py --all --limit 30
"""
import sys, os, re, time, html as htmllib

sys.path.insert(0, "/opt/myblog")
import app  # noqa

BASE = "https://songxwn.com"
MAX_PAGES = 17
UA = {"User-Agent": "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 Chrome/120 Safari/537.36"}
SKIP_PREFIX = ("tags/", "categories/", "archives/", "images/", "about", "atom", "page/",
               "css/", "js/", "assets/", "search")


def fetch(u):
    try:
        return app.fetch_remote(u)
    except Exception as e:
        print("  ! 抓取失败 %s (%s)" % (u, e))
        return ""


def crawl():
    posts = {}
    for i in range(1, MAX_PAGES + 1):
        u = BASE + "/archives/" if i == 1 else BASE + "/archives/page/%d/" % i
        page = fetch(u)
        if not page:
            continue
        for m in re.finditer(r'<a[^>]+href="(/[^"]+?)"[^>]*>([^<]{2,90})</a>', page):
            path, title = m.group(1), htmllib.unescape(m.group(2)).strip()
            if any(path.lstrip("/").startswith(p) for p in SKIP_PREFIX):
                continue
            if path.count("/") != 2:      # 只保留 /slug/ 形式
                continue
            if len(title) < 4:
                continue
            posts[BASE + path] = title
    return posts


def main():
    args = sys.argv[1:]
    limit = 0
    keywords = []
    list_only = "--list-only" in args
    do_all = "--all" in args
    for a in args:
        if a.startswith("--limit"):
            limit = int(a.split("=", 1)[1]) if "=" in a else 0
        if a.startswith("--keyword"):
            v = a.split("=", 1)[1] if "=" in a else ""
            keywords = [k.strip().lower() for k in re.split(r"[,，]", v) if k.strip()]
    if "--limit" in args:
        idx = args.index("--limit")
        if idx + 1 < len(args) and args[idx + 1].isdigit():
            limit = int(args[idx + 1])

    manual = []
    for a in args:
        if a.startswith("--urls="):
            manual = [x.strip() for x in a.split("=", 1)[1].split(",") if x.strip()]
    if manual:
        print("手工指定 %d 条链接" % len(manual))
        c = app.conn()
        ok = 0
        for u in manual:
            good, msg = app.import_from_url(u, "AI", 1, c)
            print(("  OK  " if good else "  SKIP ") + u + " -> " + msg)
            if good:
                ok += 1
            time.sleep(0.3)
        c.close()
        app.log("INFO", "手工导入完成：成功 %d / 共 %d" % (ok, len(manual)))
        print("完成：成功 %d / 共 %d" % (ok, len(manual)))
        return

    posts = crawl()
    print("归档页共解析到 %d 篇文章" % len(posts))
    picked = []
    for u, t in posts.items():
        if do_all:
            picked.append((u, t))
        elif keywords and any(k in (t + " " + u).lower() for k in keywords):
            picked.append((u, t))
    print("命中 %d 篇" % len(picked))
    for u, t in picked:
        print("  - %s  %s" % (t, u))
    if list_only:
        return
    if limit:
        picked = picked[:limit]
    if not picked:
        print("没有命中文章，检查 --keyword 或加 --all")
        return

    c = app.conn()
    ok = 0
    for u, t in picked:
        try:
            good, msg = app.import_from_url(u, "AI", 1, c)
        except Exception as e:
            good, msg = False, "异常 %s" % e
        print(("  OK  " if good else "  SKIP ") + t + " -> " + msg)
        if good:
            ok += 1
        time.sleep(0.5)
    c.close()
    app.log("INFO", "批量导入完成：成功 %d / 共 %d" % (ok, len(picked)))
    print("完成：成功 %d / 共 %d" % (ok, len(picked)))


if __name__ == "__main__":
    main()
