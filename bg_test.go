package main

import "testing"

func TestNormalizeBG(t *testing.T) {
	for _, b := range bgList {
		if got := normalizeBG(b[0]); got != b[0] {
			t.Fatalf("normalizeBG(%q) = %q, want unchanged", b[0], got)
		}
	}
	for _, bad := range []string{"", "SciFi", "<script>", "dark"} {
		if got := normalizeBG(bad); got != "aurora" {
			t.Fatalf("normalizeBG(%q) = %q, want aurora", bad, got)
		}
	}
}

func TestBGListHasEightStyles(t *testing.T) {
	if len(bgList) != 8 {
		t.Fatalf("bgList has %d entries, want 8", len(bgList))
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
	for _, id := range []string{"aurora", "scifi", "anime", "biz", "tech", "plain"} {
		if !seen[id] {
			t.Fatalf("bg %q missing", id)
		}
	}
}
