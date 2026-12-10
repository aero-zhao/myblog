package main

import "testing"

func TestNormalizeBG(t *testing.T) {
	for _, b := range bgList {
		if got := normalizeBG(b[0]); got != b[0] {
			t.Fatalf("normalizeBG(%q) = %q, want unchanged", b[0], got)
		}
	} // 旧 id 仍被接受并归并到新风格
	for old, want := range map[string]string{"aurora": "mesh", "biz": "plain"} {
		if got := normalizeBG(old); got != want {
			t.Fatalf("normalizeBG(%q) = %q, want %q", old, got, want)
		}
	}
	// 大小写不敏感
	if got := normalizeBG("SciFi"); got != "scifi" {
		t.Fatalf(`normalizeBG("SciFi") = %q, want scifi`, got)
	}
	for _, bad := range []string{"", "nope", "<script>", "dark"} {
		if got := normalizeBG(bad); got != "mesh" {
			t.Fatalf("normalizeBG(%q) = %q, want mesh", bad, got)
		}
	}
}

func TestBGListHasElevenStyles(t *testing.T) {
	if len(bgList) != 11 {
		t.Fatalf("bgList has %d entries, want 11", len(bgList))
	}
	seen := map[string]bool{}
	for _, b := range bgList {
		if seen[b[0]] {
			t.Fatalf("duplicate bg id %q", b[0])
		}
		seen[b[0]] = true
		if b[1] == "" || b[2] == "" {
			t.Fatalf("bg %q missing label or description", b[0])
		}
	}
	for _, id := range []string{"orbit", "station", "atrium", "stream", "mesh", "dusk", "scifi", "anime", "sakura", "tech", "plain"} {
		if !seen[id] {
			t.Fatalf("bg %q missing", id)
		}
	}
}
