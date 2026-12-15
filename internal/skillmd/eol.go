package skillmd

import (
	"strings"

	"github.com/pmezard/go-difflib/difflib"
)

// line is a line of text and its ending: "\n", "\r\n", "\r", or "" for a last
// line without one.
type line struct{ text, end string }

func (l line) blank() bool { return strings.Trim(l.text, " \t") == "" }

func splitLines(s string) []line {
	var out []line
	for s != "" {
		i := strings.IndexAny(s, "\r\n")
		if i < 0 {
			return append(out, line{text: s})
		}
		n := 1
		if strings.HasPrefix(s[i:], "\r\n") {
			n = 2
		}
		out = append(out, line{s[:i], s[i : i+n]})
		s = s[i+n:]
	}
	return out
}

// mainEOL is the more frequent of "\n" and "\r\n", "\n" on a tie.
func mainEOL(s string) string {
	crlf := strings.Count(s, "\r\n")
	if crlf > strings.Count(s, "\n")-crlf {
		return "\r\n"
	}
	return "\n"
}

// joinable is end, or a bare "\r" when end is "\n" and would become one line
// ending with the "\r" before it.
func joinable(before, end string) string {
	if end == "\n" && strings.HasSuffix(before, "\r") {
		return "\r"
	}
	return end
}

// Bounds for MergeEOL on the lines of one text times the lines of the other.
// Comparing is slow when the same lines come up again and again: over manyLines
// a frequent line is kept only next to another kept line, and over tooManyLines
// nothing is compared.
const (
	manyLines    = 1 << 18
	tooManyLines = 1 << 22
)

// MergeEOL returns input with the line endings of stored on the lines that did
// not change and eol on the others. Browsers send CRLF and agents LF, whatever
// the stored text has: saving unedited text gives stored back.
func MergeEOL(stored, input, eol string) string {
	old, in := splitLines(stored), splitLines(input)
	ends := make([]string, len(in)) // the stored ending of a kept line
	a, b := 0, 0
	for a < len(old) && a < len(in) && old[a].text == in[a].text {
		ends[a] = old[a].end
		a++
	}
	for a+b < len(old) && a+b < len(in) && old[len(old)-1-b].text == in[len(in)-1-b].text {
		ends[len(in)-1-b] = old[len(old)-1-b].end
		b++
	}
	// What is left differs at both ends.
	from, to := texts(old[a:len(old)-b]), texts(in[a:len(in)-b])
	if size := len(from) * len(to); size <= tooManyLines {
		for _, m := range difflib.NewMatcherWithJunk(from, to, size > manyLines, nil).GetMatchingBlocks() {
			for i := range m.Size {
				ends[a+m.B+i] = old[a+m.A+i].end
			}
		}
	}
	var out strings.Builder
	for i, l := range in {
		out.WriteString(l.text)
		if l.end == "" {
			break
		}
		end := ends[i]
		if end == "" {
			end = eol
		}
		if l.text == "" {
			end = joinable(out.String(), end)
		}
		out.WriteString(end)
	}
	return out.String()
}

func texts(ls []line) []string {
	out := make([]string, len(ls))
	for i, l := range ls {
		out[i] = l.text
	}
	return out
}
