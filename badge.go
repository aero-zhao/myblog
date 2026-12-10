package main

import (
	"bytes"
	_ "embed"
	"net/http"
	"time"
)

// unionBadgeName 是内置联盟标识在 /static/ 下的文件名。
// 图片编进二进制，无论部署包或备份恢复有没有带上 static 目录，页脚都不会出现裂图。
const unionBadgeName = "union-badge.png"

//go:embed static/union-badge.png
var unionBadgePNG []byte

// 固定修改时间，让浏览器和 CDN 能正常做 304 协商缓存。
var unionBadgeModTime = time.Date(2026, time.December, 10, 0, 0, 0, 0, time.UTC)

// serveUnionBadge 输出内置标识图。
func serveUnionBadge(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	http.ServeContent(w, &http.Request{}, unionBadgeName, unionBadgeModTime, bytes.NewReader(unionBadgePNG))
}
