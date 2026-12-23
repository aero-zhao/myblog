package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRenderHTTPSConfHTTPOnly(t *testing.T) {
	conf := renderHTTPSConf("aerozhao.com", 8080, "/etc/nginx/ssl", false, false)
	for _, want := range []string{
		"listen 80 default_server",
		"server_name aerozhao.com www.aerozhao.com",
		"proxy_pass http://127.0.0.1:8080",
		"/.well-known/acme-challenge/",
	} {
		if !strings.Contains(conf, want) {
			t.Fatalf("HTTP 配置缺少 %q", want)
		}
	}
	if strings.Contains(conf, "listen 443") {
		t.Fatal("HTTP-only 配置不应包含 443")
	}
	if strings.Contains(conf, "return 301 https://") {
		t.Fatal("HTTP-only 配置不应包含跳转")
	}
}

func TestRenderHTTPSConfEnabledNotForced(t *testing.T) {
	conf := renderHTTPSConf("www.aerozhao.com", 9000, "/etc/nginx/ssl", false, true)
	if !strings.Contains(conf, "listen 443 ssl http2 default_server") {
		t.Fatal("缺少 443 默认拒绝段")
	}
	if !strings.Contains(conf, "ssl_certificate     /etc/nginx/ssl/aerozhao.com/fullchain.pem") {
		t.Fatal("证书路径应按去掉 www 的域名生成")
	}
	if !strings.Contains(conf, "proxy_pass http://127.0.0.1:9000") {
		t.Fatal("未使用应用实际端口")
	}
	if strings.Contains(conf, "return 301 https://aerozhao.com$request_uri;\n    }\n}\n\nserver {\n    listen 443") {
		t.Fatal("未开启强制跳转时 80 不应 301")
	}
	if strings.Count(conf, "location / {\n        proxy_pass http://127.0.0.1:9000;") != 2 {
		t.Fatal("80 与 443 的普通请求都应反代到应用端口")
	}
}

func TestRenderHTTPSConfForced(t *testing.T) {
	conf := renderHTTPSConf("aerozhao.com", 8080, "/etc/nginx/ssl", true, true)
	if !strings.Contains(conf, "return 301 https://aerozhao.com$request_uri") {
		t.Fatal("强制模式缺少 301 跳转")
	}
	if strings.Count(conf, "location / {\n        proxy_pass http://127.0.0.1:8080;") != 1 {
		t.Fatal("强制模式下只有 443 的普通请求应反代到应用端口")
	}
	if !strings.Contains(conf, "server_name www.aerozhao.com") {
		t.Fatal("缺少 www 跳转段")
	}
}

func writeTestCert(t *testing.T, path string, days int) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "aerozhao.com"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Duration(days) * 24 * time.Hour),
		DNSNames:     []string{"aerozhao.com", "www.aerozhao.com"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := pem.Encode(f, &pem.Block{Type: "CERTIFICATE", Bytes: der}); err != nil {
		t.Fatal(err)
	}
}

func TestParseLeafCert(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "fullchain.pem")
	writeTestCert(t, path, 60)
	info, err := parseLeafCert(path)
	if err != nil {
		t.Fatalf("解析证书失败：%v", err)
	}
	if !info.Exists || info.Subject != "aerozhao.com" {
		t.Fatalf("证书信息不正确：%+v", info)
	}
	if info.DaysLeft < 58 || info.DaysLeft > 60 {
		t.Fatalf("剩余天数计算异常：%d", info.DaysLeft)
	}
	if len(info.DNS) != 2 {
		t.Fatalf("域名列表不正确：%v", info.DNS)
	}
}

func TestParseLeafCertMissing(t *testing.T) {
	info, err := parseLeafCert(filepath.Join(t.TempDir(), "none.pem"))
	if err == nil {
		t.Fatal("不存在的证书应返回错误")
	}
	if info.Exists {
		t.Fatal("不存在的证书不应标记为存在")
	}
}

func TestSyncEnvPublicURL(t *testing.T) {
	dir := t.TempDir()
	env := filepath.Join(dir, ".env")
	body := "MYBLOG_ADDR=127.0.0.1:8080\nMYBLOG_PUBLIC_URL=http://aerozhao.com\nMYBLOG_DOMAIN=aerozhao.com\n"
	if err := os.WriteFile(env, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := syncEnvPublicURL(env, "https://aerozhao.com"); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(env)
	text := string(raw)
	if !strings.Contains(text, "MYBLOG_PUBLIC_URL=https://aerozhao.com") {
		t.Fatalf("PUBLIC_URL 未更新：%s", text)
	}
	if strings.Count(text, "MYBLOG_PUBLIC_URL=") != 1 {
		t.Fatalf("PUBLIC_URL 行重复：%s", text)
	}
	if !strings.Contains(text, "MYBLOG_ADDR=127.0.0.1:8080") {
		t.Fatal("其它配置行被破坏")
	}
}

func TestSyncEnvPublicURLAppends(t *testing.T) {
	dir := t.TempDir()
	env := filepath.Join(dir, ".env")
	if err := os.WriteFile(env, []byte("MYBLOG_DOMAIN=aerozhao.com"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := syncEnvPublicURL(env, "https://aerozhao.com"); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(env)
	if !strings.Contains(string(raw), "MYBLOG_PUBLIC_URL=https://aerozhao.com") {
		t.Fatalf("缺少追加的 PUBLIC_URL：%s", string(raw))
	}
}

func TestProbePortText(t *testing.T) {
	if got := probePort("127.0.0.1", 1); got != "不可达" && got != "可连接" {
		t.Fatalf("探测返回值异常：%q", got)
	}
}
