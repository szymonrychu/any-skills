package check

import (
	"strings"
	"testing"

	"github.com/szymonrychu/any-skills/internal/skills"
)

func kinds(fs []skills.Finding) []string {
	var out []string
	for _, f := range fs {
		out = append(out, f.Kind)
	}
	return out
}

// randomish is a high-entropy value, built by concatenation.
const randomish = "Zx9K" + "q2Lm" + "7PvR" + "4TnW"

// Every secret-shaped value is built by concatenation so scanners stay quiet.
func TestScanPatterns(t *testing.T) {
	alnum36 := strings.Repeat("a1B2", 9)
	alnum40 := strings.Repeat("aB3dE", 8)
	cases := []struct {
		kind, hit, miss string
	}{
		{"private key", "-----BEGIN RSA " + "PRIVATE KEY-----", "-----BEGIN PUBLIC KEY-----"},
		{"AWS key", "key AKIA" + "ABCDEFGHIJKLMNOP", "key AKIA" + "ABCDEFGHIJKLMNO"},
		{"GitHub token", "x ghp" + "_" + alnum36, "x ghp" + "_" + alnum36[:35]},
		{"GitHub token", "x github" + "_pat_" + strings.Repeat("A1_", 17), "x github" + "_pat_short"},
		{"GitLab token", "x glpat" + "-" + strings.Repeat("aB1_-", 4), "x glpat" + "-short"},
		{"Slack token", "x xox" + "b-1234567890-abcdef", "x xox" + "b-123"},
		{"Anthropic key", "x sk-" + "ant-" + strings.Repeat("aB1_-", 4), "x sk-" + "ant-short"},
		{"OpenAI key", "x sk-" + "proj-" + alnum40, "x sk-" + alnum40[:31]},
		{"Google key", "x AIza" + strings.Repeat("aB1_-", 7), "x AIza" + strings.Repeat("aB1_-", 6)},
		{"npm token", "x npm" + "_" + alnum36, "x npm" + "_" + alnum36[:35]},
		{"JWT", "x eyJ" + "hbGciOiJIUzI1.eyJ" + "zdWIiOiIxMjM0.abcdefghij12", "x eyJ" + "hbGciOiJIUzI1.notajwtatall.abcdefghij12"},
		{"age key", "x AGE-SECRET-KEY-1" + strings.Repeat("Q3", 26), "x AGE-SECRET-KEY-1" + "Q3Q3"},
		{"password in URL", "url https://alice:" + "hun" + "ter22@example.com/x", "url https://example.com:8080/x@y"},
		{"secret value", "pass" + "word: " + randomish, "pass" + "word: " + "aaaaaaaaaaaaaaaaaaaa"},
	}
	for _, c := range cases {
		t.Run(c.kind, func(t *testing.T) {
			text := "first line\n" + c.hit + "\nlast line"
			got := Scan("SKILL.md", []byte(text))
			if len(got) != 1 || got[0].Kind != c.kind || got[0].Line != 2 || got[0].File != "SKILL.md" {
				t.Fatalf("hit %q: findings = %+v", c.hit, got)
			}
			if strings.Contains(got[0].Kind, c.hit) || strings.Contains(got[0].Kind, "Zx9K") {
				t.Errorf("finding holds the text: %+v", got[0])
			}
			if got := Scan("SKILL.md", []byte("first\n"+c.miss+"\n")); len(got) != 0 {
				t.Errorf("miss %q: findings = %+v", c.miss, got)
			}
		})
	}
}

func TestScanSecretValueEntropyAndKeys(t *testing.T) {
	for _, key := range []string{"secret", "token", "api_key", "api-key", "apikey", "passwd", "PASSWORD"} {
		text := key + `: "` + randomish + `"`
		if got := Scan("f", []byte(text)); len(got) != 1 || got[0].Kind != "secret value" {
			t.Errorf("%s: %+v", key, got)
		}
	}
	// Words that merely contain a key are not keys.
	if got := Scan("f", []byte("token"+"izer = "+randomish)); len(got) != 0 {
		t.Errorf("tokenizer: %+v", got)
	}
	// Short values and prose pass.
	if got := Scan("f", []byte("password: changeme")); len(got) != 0 {
		t.Errorf("short: %+v", got)
	}
}

func TestScanDedupesPerLineAndKind(t *testing.T) {
	text := "x AKIA" + "ABCDEFGHIJKLMNOP and AKIA" + "ABCDEFGHIJKLMNOQ\nAKIA" + "ABCDEFGHIJKLMNOP"
	got := Scan("f", []byte(text))
	if len(got) != 2 || got[0].Line != 1 || got[1].Line != 2 {
		t.Fatalf("findings = %+v", got)
	}
	// An Anthropic key is not also an OpenAI key.
	got = Scan("f", []byte("sk-"+"ant-"+strings.Repeat("aB1_-", 10)))
	if len(got) != 1 || got[0].Kind != "Anthropic key" {
		t.Errorf("findings = %+v", got)
	}
}

func TestScanHidden(t *testing.T) {
	ranges := [][2]rune{
		{0xAD, 0xAD}, {0x34F, 0x34F}, {0x61C, 0x61C}, {0x115F, 0x1160}, {0x17B4, 0x17B5}, {0x180E, 0x180E},
		{0x200B, 0x200F}, {0x202A, 0x202E}, {0x2060, 0x206F}, {0x3164, 0x3164}, {0xFEFF, 0xFEFF},
		{0xFFA0, 0xFFA0}, {0xFFF9, 0xFFFB}, {0xFE00, 0xFE0E}, {0xE0000, 0xE007F}, {0xE0100, 0xE01EF},
		{0x00, 0x08}, {0x0B, 0x0C}, {0x0E, 0x1F}, {0x7F, 0x9F},
	}
	for _, r := range ranges {
		for c := r[0]; c <= r[1]; c++ {
			if c == 0x200D || c == 0xFEFF {
				continue // exceptions, tested below
			}
			text := "ab" + string(c) + "cd"
			got := Scan("f", []byte(text))
			want := "hidden character U+" + strings.ToUpper(hex4(c))
			if len(got) != 1 || got[0].Kind != want || got[0].Line != 1 {
				t.Errorf("U+%04X: findings = %+v, want %s", c, got, want)
			}
		}
	}

	// Tab, LF and CR are fine; so are variation selector 16, and plain text.
	if got := Scan("f", []byte("a\tb\r\nc\n\u00E9\u0105\U0001F600 \uFE0F")); len(got) != 0 {
		t.Errorf("plain: %+v", got)
	}

	// BOM at byte 0 is fine, later it is not.
	if got := Scan("f", []byte("\ufeffhello")); len(got) != 0 {
		t.Errorf("leading BOM: %+v", got)
	}
	if got := Scan("f", []byte("hello\ufeff")); len(got) != 1 || got[0].Kind != "hidden character U+FEFF" {
		t.Errorf("late BOM: %+v", got)
	}
	if got := Scan("f", []byte("\ufeff\ufeffx")); len(got) != 1 || got[0].Line != 1 {
		t.Errorf("second BOM: %+v", got)
	}
	// Zero width joiner between emoji is fine, between letters it is not.
	family := "\U0001F468\u200D\U0001F469\u200D\U0001F467"
	if got := Scan("f", []byte(family)); len(got) != 0 {
		t.Errorf("family: %+v", got)
	}
	heart := "\u2764\uFE0F\u200D\U0001F525"
	if got := Scan("f", []byte(heart)); len(got) != 0 {
		t.Errorf("heart: %+v", got)
	}
	if got := Scan("f", []byte("a\u200Db")); len(got) != 1 || got[0].Kind != "hidden character U+200D" {
		t.Errorf("letters: %+v", got)
	}
	if got := Scan("f", []byte("\U0001F468\u200D")); len(got) != 1 {
		t.Errorf("trailing joiner: %+v", got)
	}
	if got := Scan("f", []byte("\u200D\U0001F468")); len(got) != 1 {
		t.Errorf("leading joiner: %+v", got)
	}
}

func hex4(r rune) string {
	const digits = "0123456789abcdef"
	s := ""
	for v := r; v > 0; v >>= 4 {
		s = string(digits[v&15]) + s
	}
	for len(s) < 4 {
		s = "0" + s
	}
	return s
}

func TestScanLinesAndOneFindingPerKind(t *testing.T) {
	text := "a\r\nb\u200B\r\nc \u200B \u200B\nd\u202E"
	got := Scan("references/x.md", []byte(text))
	if len(got) != 3 {
		t.Fatalf("findings = %+v", got)
	}
	want := []skills.Finding{
		{File: "references/x.md", Line: 2, Kind: "hidden character U+200B"},
		{File: "references/x.md", Line: 3, Kind: "hidden character U+200B"},
		{File: "references/x.md", Line: 4, Kind: "hidden character U+202E"},
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("finding %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	if len(Scan("f", nil)) != 0 || len(Scan("f", []byte("clean text\n"))) != 0 {
		t.Error("clean text has findings")
	}
	if kinds(got)[0] == "" {
		t.Error("empty kind")
	}
}

func TestScanSecretKeyNames(t *testing.T) {
	hits := []string{
		"client_secret", "secret_key", "aws_secret_access_key", "DB_PASSWORD", "accessToken", "apiKey",
		"api-key", "api_key", "APIKEY", "db-passwd", "auth.token", "github_token", "SECRET", "Password",
	}
	misses := []string{"tokenizer", "tokens", "secretary", "max_tokens", "max-tokens", "passwords", "keyboard", "apiary"}
	for _, key := range hits {
		for _, sep := range []string{": ", "=", " = "} {
			if got := Scan("f", []byte(key+sep+randomish)); len(got) != 1 || got[0].Kind != "secret value" {
				t.Errorf("%s%s: %+v", key, sep, got)
			}
		}
	}
	for _, key := range misses {
		if got := Scan("f", []byte(key+": "+randomish)); len(got) != 0 {
			t.Errorf("%s: %+v", key, got)
		}
	}
}

func TestScanJoinersInScripts(t *testing.T) {
	ok := []string{
		"\u0645\u06CC\u200C\u062E\u0648\u0627\u0647\u0645", // Persian ZWNJ between Arabic letters
		"\u0915\u094D\u200D\u0937",                         // Devanagari ZWJ after virama
		"\u0915\u094D\u200C\u0937",                         // Devanagari ZWNJ
		"\u0D28\u0D4D\u200D\u0D2E",                         // Malayalam chillu
	}
	for _, s := range ok {
		if got := Scan("f", []byte(s)); len(got) != 0 {
			t.Errorf("%q: %+v", s, got)
		}
	}
	bad := []string{"a\u200Cb", "a\u200D\u0915", "\u0915\u200Db", "\u0915\u200B\u0937", "\u0645\u200E\u0646"}
	for _, s := range bad {
		if got := Scan("f", []byte(s)); len(got) != 1 {
			t.Errorf("%q: %+v", s, got)
		}
	}
}
