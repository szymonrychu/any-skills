// Package check is the publish check: it finds secret-shaped values and hidden
// characters in the text of a skill before a version is published.
package check

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/szymonrychu/any-skills/internal/skills"
)

type pattern struct {
	kind string
	re   *regexp.Regexp
	// group, when above 0, is the capture group whose entropy must reach minBits.
	group   int
	minBits float64
	// keyGroup, when above 0, is the capture group holding the key, which must
	// pass isSecretKey.
	keyGroup int
}

const secretValueMinBits = 3.5

var patterns = []pattern{
	{kind: "private key", re: regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`)},
	{kind: "AWS key", re: regexp.MustCompile(`\b(AKIA|ASIA)[0-9A-Z]{16}\b`)},
	{kind: "GitHub token", re: regexp.MustCompile(`\b(gh[pousr]_[A-Za-z0-9]{36,}|github_pat_[A-Za-z0-9_]{50,})`)},
	{kind: "GitLab token", re: regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,}`)},
	{kind: "Slack token", re: regexp.MustCompile(`\bxox[abprs]-[A-Za-z0-9-]{10,}`)},
	{kind: "Anthropic key", re: regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{20,}`)},
	{kind: "OpenAI key", re: regexp.MustCompile(`\bsk-(proj-)?[A-Za-z0-9_-]{32,}`)},
	{kind: "Google key", re: regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}`)},
	{kind: "npm token", re: regexp.MustCompile(`\bnpm_[A-Za-z0-9]{36}\b`)},
	{kind: "JWT", re: regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`)},
	{kind: "age key", re: regexp.MustCompile(`\bAGE-SECRET-KEY-1[0-9A-Z]{50,}`)},
	{kind: "password in URL", re: regexp.MustCompile(`[a-z][a-z0-9+.-]*://[^\s/:@]+:[^\s/@]{6,}@`)},
	{kind: "secret value", group: 2, minBits: secretValueMinBits, keyGroup: 1,
		re: regexp.MustCompile(`([A-Za-z][A-Za-z0-9_-]*)["']?\s*[:=]\s*["']?([A-Za-z0-9+/_=-]{16,})`)},
}

// Scan checks one file and returns what it found: file, line and kind, never
// the text. One finding per file, line and kind, in line order.
func Scan(file string, text []byte) []skills.Finding {
	var found []skills.Finding
	seen := map[skills.Finding]bool{}
	add := func(line int, kind string) {
		f := skills.Finding{File: file, Line: line, Kind: kind}
		if !seen[f] {
			seen[f] = true
			found = append(found, f)
		}
	}

	for i, line := range strings.Split(string(text), "\n") {
		for _, p := range patterns {
			for _, m := range p.re.FindAllStringSubmatch(line, -1) {
				if p.keyGroup > 0 && !isSecretKey(m[p.keyGroup]) {
					continue
				}
				if p.group > 0 && entropy(m[p.group]) < p.minBits {
					continue
				}
				if p.kind == "OpenAI key" && strings.HasPrefix(m[0], "sk-ant-") {
					continue
				}
				add(i+1, p.kind)
			}
		}
	}

	scanHidden(string(text), add)

	sort.SliceStable(found, func(i, j int) bool { return found[i].Line < found[j].Line })
	return found
}

// scanHidden reports hidden characters with their line.
func scanHidden(s string, add func(line int, kind string)) {
	line := 1
	var prev rune
	for i := 0; i < len(s); {
		r, w := utf8.DecodeRuneInString(s[i:])
		next, _ := utf8.DecodeRuneInString(s[i+w:])
		switch {
		case r == '\n':
			line++
		case !hidden(r):
		case r == 0xFEFF && i == 0:
		case r == 0x200D && isEmojiPart(prev) && isEmoji(next):
		case (r == 0x200C || r == 0x200D) && joinerScript(prev) && joinerScript(next):
		default:
			add(line, fmt.Sprintf("hidden character U+%04X", r))
		}
		prev = r
		i += w
	}
}

// hidden reports whether r is one of the C10 ranges.
func hidden(r rune) bool {
	switch {
	case r < 0x20:
		return r != '\t' && r != '\n' && r != '\r'
	case r >= 0x7F && r <= 0x9F:
		return true
	}
	switch r {
	case 0xAD, 0x34F, 0x61C, 0x115F, 0x1160, 0x17B4, 0x17B5, 0x180E, 0x3164, 0xFEFF, 0xFFA0:
		return true
	}
	return (r >= 0x200B && r <= 0x200F) ||
		(r >= 0x202A && r <= 0x202E) ||
		(r >= 0x2060 && r <= 0x206F) ||
		(r >= 0xFFF9 && r <= 0xFFFB) ||
		(r >= 0xFE00 && r <= 0xFE0E) ||
		(r >= 0xE0000 && r <= 0xE007F) ||
		(r >= 0xE0100 && r <= 0xE01EF)
}

// joinerScripts are the scripts that write words with a zero width joiner or
// non-joiner: Arabic (Persian, Urdu) and the Indic scripts.
var joinerScripts = []*unicode.RangeTable{
	unicode.Arabic, unicode.Syriac, unicode.Devanagari, unicode.Bengali, unicode.Gurmukhi, unicode.Gujarati,
	unicode.Oriya, unicode.Tamil, unicode.Telugu, unicode.Kannada, unicode.Malayalam, unicode.Sinhala,
}

// joinerScript reports whether r is a letter or mark of a joiner script.
func joinerScript(r rune) bool { return unicode.IsOneOf(joinerScripts, r) }

// isEmoji reports whether r is a pictograph a joiner may connect.
func isEmoji(r rune) bool {
	return (r >= 0x1F000 && r <= 0x1FAFF) ||
		(r >= 0x2190 && r <= 0x21FF) ||
		(r >= 0x2300 && r <= 0x23FF) ||
		(r >= 0x2600 && r <= 0x27BF) ||
		(r >= 0x2B00 && r <= 0x2BFF) ||
		r == 0x00A9 || r == 0x00AE || r == 0x203C || r == 0x2049 || r == 0x2122 || r == 0x2139 ||
		r == 0x3030 || r == 0x303D || r == 0x3297 || r == 0x3299
}

// isEmojiPart is isEmoji or the variation selector that follows an emoji.
func isEmojiPart(r rune) bool { return r == 0xFE0F || isEmoji(r) }

// isSecretKey reports whether the identifier has a password, passwd, secret,
// token or api key part. Parts are split at _ and -, and at camelCase
// boundaries, so client_secret, DB_PASSWORD and accessToken are keys while
// tokenizer, tokens, secretary and max_tokens are not.
func isSecretKey(id string) bool {
	var parts []string
	for _, chunk := range strings.FieldsFunc(id, func(r rune) bool { return r == '_' || r == '-' }) {
		start := 0
		rs := []rune(chunk)
		for i := 1; i < len(rs); i++ {
			if unicode.IsUpper(rs[i]) && unicode.IsLower(rs[i-1]) {
				parts = append(parts, strings.ToLower(string(rs[start:i])))
				start = i
			}
		}
		parts = append(parts, strings.ToLower(string(rs[start:])))
	}
	for i, p := range parts {
		switch p {
		case "password", "passwd", "secret", "token", "apikey":
			return true
		case "api":
			if i+1 < len(parts) && parts[i+1] == "key" {
				return true
			}
		}
	}
	return false
}

// entropy is the Shannon entropy of s in bits per character.
func entropy(s string) float64 {
	if s == "" {
		return 0
	}
	counts := map[rune]int{}
	n := 0
	for _, r := range s {
		counts[r]++
		n++
	}
	var h float64
	for _, c := range counts {
		p := float64(c) / float64(n)
		h -= p * math.Log2(p)
	}
	return h
}
