package web

import (
	"strings"
	"testing"
)

func TestRenderMarkdownGFM(t *testing.T) {
	table := "| a | b |\n|:--|--:|\n| 1 | 2 |\n"
	tests := []struct {
		name    string
		src     string
		want    []string
		notWant []string
	}{
		{"table with align attribute", table, []string{"<table>", `align="left"`, `align="right"`}, []string{"style="}},
		{"strikethrough", "~~gone~~", []string{"<del>gone</del>"}, nil},
		{"autolink", "see https://example.com/x now", []string{`<a href="https://example.com/x">https://example.com/x</a>`}, nil},
		{"task list", "- [x] done\n- [ ] open\n", []string{`type="checkbox"`, "disabled", "checked"}, nil},
		{"raw html dropped", "<script>alert(1)</script>\n\n<b>x</b>", nil, []string{"<script", "<b>"}},
		{"javascript link has empty href", "[x](javascript:alert(1))", []string{`href=""`}, []string{"javascript:"}},
		{"mixed case javascript link has empty href", "[x](JavaScript:alert(1))", []string{`href=""`}, []string{"avascript:"}},
		{"data link has empty href", "[x](data:text/html,x)", []string{`href=""`}, []string{"data:"}},
		{"javascript autolink has empty href", "<javascript:alert(1)>", []string{`<a href="">`}, []string{`href="javascript`}},
		{"mixed case javascript autolink has empty href", "<JavaScript:alert(1)>", []string{`<a href="">`}, []string{`href="JavaScript`}},
		{"data autolink has empty href", "<data:text/html,x>", []string{`<a href="">`}, []string{`href="data`}},
		{"data image link kept", "[x](data:image/png;base64,AAAA)", []string{`href="data:image/png`}, nil},
		{"data image autolink kept", "<data:image/png;base64,AAAA>", []string{`href="data:image/png`}, nil},
		{"www linkify gets http", "see www.example.com now", []string{`href="http://www.example.com"`}, nil},
		{"https autolink kept", "<https://example.com>", []string{`<a href="https://example.com">https://example.com</a>`}, nil},
		{"email autolink gets mailto", "<a@example.com>", []string{`<a href="mailto:a@example.com">a@example.com</a>`}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := string(renderMarkdown(tt.src))
			for _, w := range tt.want {
				if !strings.Contains(got, w) {
					t.Errorf("missing %q in:\n%s", w, got)
				}
			}
			for _, n := range tt.notWant {
				if strings.Contains(got, n) {
					t.Errorf("unexpected %q in:\n%s", n, got)
				}
			}
		})
	}
}
