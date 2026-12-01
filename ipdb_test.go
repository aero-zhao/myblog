package main

import (
	"path/filepath"
	"testing"
)

func TestIPDBEmbeddedValidation(t *testing.T) {
	if err := validateIPDB(ip2regionV4Data); err != nil {
		t.Fatalf("embedded IP database should be valid: %v", err)
	}
	if got := ipdbSHA256(ip2regionV4Data); got == "" || len(got) != 64 {
		t.Fatalf("sha256 = %q", got)
	}
	if region, ok := lookupIPDB("8.8.8.8"); !ok || region == "" {
		t.Fatalf("lookup 8.8.8.8 = %q, ok=%v", region, ok)
	}
}

func TestIPDBSourceURLValidation(t *testing.T) {
	good := []string{
		ipdbDefaultSourceURL,
		"https://mirror.example.com/ip2region_v4.xdb",
		"",
	}
	for _, raw := range good {
		if got, err := validateIPDBSourceURL(raw); err != nil || got == "" {
			t.Fatalf("validate %q = %q, %v", raw, got, err)
		}
	}
	bad := []string{
		"http://mirror.example.com/ip2region_v4.xdb",
		"https://localhost/ip2region_v4.xdb",
		"https://127.0.0.1/ip2region_v4.xdb",
		"https://10.0.0.1/ip2region_v4.xdb",
		"https://user:pass@mirror.example.com/ip2region_v4.xdb",
		"ftp://mirror.example.com/ip2region_v4.xdb",
	}
	for _, raw := range bad {
		if _, err := validateIPDBSourceURL(raw); err == nil {
			t.Fatalf("validate %q should fail", raw)
		}
	}
}

func TestIPDBInstallRollbackReset(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "ipdb.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := initDB(db); err != nil {
		t.Fatal(err)
	}
	app := &App{Cfg: Config{BaseDir: t.TempDir()}, DB: db}
	if err := app.initIPDB(); err != nil {
		t.Fatal(err)
	}
	defer app.resetIPDBToBuiltin()

	if _, err := app.installIPDB(ip2regionV4Data, "上传", "", "", ""); err != nil {
		t.Fatal(err)
	}
	if info := currentIPDBInfo(); info.Source != "上传" {
		t.Fatalf("source after install = %q", info.Source)
	}
	if _, err := app.installIPDB(ip2regionV4Data, "上传", "", "", ""); err != nil {
		t.Fatal(err)
	}
	if len(app.ipdbBackupFiles()) == 0 {
		t.Fatal("expected a backup before second install")
	}
	if _, err := app.rollbackIPDB(); err != nil {
		t.Fatal(err)
	}
	if info := currentIPDBInfo(); info.Source != "回滚备份" {
		t.Fatalf("source after rollback = %q", info.Source)
	}
	if _, err := app.resetIPDBToBuiltin(); err != nil {
		t.Fatal(err)
	}
	if info := currentIPDBInfo(); info.Source != "内置库" {
		t.Fatalf("source after reset = %q", info.Source)
	}
}
