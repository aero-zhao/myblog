package main

import (
	"strings"
	"testing"
)

func TestLocalizeHTMLKeepsContentAndTranslatesUI(t *testing.T) {
	in := `<label title="主题">主题</label><textarea>正文保持中文</textarea><p>共 3 篇 · 每页 20 篇</p><code>docker ps</code><input placeholder="用逗号分隔">`
	out := localizeHTML("en", in)
	for _, want := range []string{`title="Theme"`, ">Theme<", "3 posts · 20 per page", `placeholder="Comma-separated"`} {
		if !strings.Contains(out, want) {
			t.Fatalf("localizeHTML missing %q in %q", want, out)
		}
	}
	for _, keep := range []string{"正文保持中文", "docker ps"} {
		if !strings.Contains(out, keep) {
			t.Fatalf("localizeHTML should keep %q in %q", keep, out)
		}
	}
}

func TestPlaceName(t *testing.T) {
	if got := placeName("en", "北京"); got != "Beijing" {
		t.Fatalf("placeName = %q", got)
	}
	if got := placeName("zh", "北京"); got != "北京" {
		t.Fatalf("placeName zh = %q", got)
	}
}
