package skillmd

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"github.com/szymonrychu/any-skills/internal/skills"
)

const bom = "\ufeff"

// blocks reads the block structure only: headings need no inline parsing.
var blocks = parser.NewParser(
	parser.WithBlockParsers(parser.DefaultBlockParsers()...),
	parser.WithParagraphTransformers(parser.DefaultParagraphTransformers()...),
)

// Parse splits src at its headings. fallbackTitle names the root card of a text
// that does not start with a heading above all others. Only text that is not
// valid UTF-8 or holds a NUL byte is refused; a broken header is ReadHeader's
// to refuse.
func Parse(src, fallbackTitle string) (Doc, error) {
	if !utf8.ValidString(src) || strings.ContainsRune(src, 0) {
		return Doc{}, skills.Refused(skills.ErrInvalid, "the markdown is not valid UTF-8 text")
	}
	n := headerLen(src)
	if err := checkMarkers(src[n:], lineOf(src, n)); err != nil {
		return Doc{}, err
	}
	d := Doc{Header: src[:n], EOL: mainEOL(src)}
	body := src[n:]
	hs := headings(body)

	// path holds the cards from the root to the last one, levels their levels.
	var path []*Node
	var levels []int
	if !singleRoot(hs) {
		stop := len(body)
		if len(hs) > 0 {
			stop = hs[0].start
		}
		d.Root = &Node{Title: fallbackTitle, NoHeading: true}
		d.Root.setText(body[:stop])
		path, levels = []*Node{d.Root}, []int{0}
	}
	for i, h := range hs {
		stop := len(body)
		if i+1 < len(hs) {
			stop = hs[i+1].start
		}
		line := body[h.start:h.stop]
		card := &Node{Title: h.title, Heading: &line}
		card.setText(body[h.stop:stop])
		for len(levels) > 0 && levels[len(levels)-1] >= h.level {
			path, levels = path[:len(path)-1], levels[:len(levels)-1]
		}
		if len(path) == 0 {
			d.Root = card
		} else {
			parent := path[len(path)-1]
			parent.Children = append(parent.Children, card)
		}
		path, levels = append(path, card), append(levels, h.level)
	}
	return d, nil
}

// MaxMarkers is the longest run of quote and list markers that a line may
// start with. goldmark takes time that grows with the square of it.
const MaxMarkers = 256

// CheckMarkers refuses text with a line that starts with more than MaxMarkers
// bytes of quote or list markers: ">", "-", "+", "*", digits followed by "." or
// ")", and the spaces and tabs between them. Parse calls it; text that goes into
// a card without Parse must pass it too.
func CheckMarkers(text string) error { return checkMarkers(text, 1) }

// checkMarkers is CheckMarkers for text whose first line is line first.
func checkMarkers(text string, first int) error {
	for i, l := range splitLines(text) {
		if markers(l.text) > MaxMarkers {
			return skills.Refused(skills.ErrInvalid, fmt.Sprintf("line %d starts with more than %d characters of quote or list markers", first+i, MaxMarkers))
		}
	}
	return nil
}

// markers is the length of the run of markers that s starts with, up to its last
// marker.
func markers(s string) int {
	run := 0
	for i := 0; i < len(s); {
		switch c := s[i]; {
		case c == ' ' || c == '\t':
			i++
			continue
		case c == '>' || c == '-' || c == '+' || c == '*':
			i++
		case c >= '0' && c <= '9':
			j := i
			for j < len(s) && s[j] >= '0' && s[j] <= '9' {
				j++
			}
			if j == len(s) || s[j] != '.' && s[j] != ')' {
				return run
			}
			i = j + 1
		default:
			return run
		}
		run = i
	}
	return run
}

// singleRoot reports whether the text starts with a heading and every other
// heading is deeper.
func singleRoot(hs []heading) bool {
	if len(hs) == 0 || hs[0].start != 0 {
		return false
	}
	for _, h := range hs[1:] {
		if h.level <= hs[0].level {
			return false
		}
	}
	return true
}

// setText splits the text after a heading into Lead, Body and Tail. Text that
// is all blank is Lead.
func (n *Node) setText(s string) {
	start, stop, pos := len(s), len(s), 0
	for _, l := range splitLines(s) {
		if !l.blank() {
			start, stop = min(start, pos), pos+len(l.text)
		}
		pos += len(l.text) + len(l.end)
	}
	lead, tail := s[:start], s[stop:]
	n.Lead, n.Body, n.Tail = &lead, s[start:stop], &tail
}

// headerLen is the length of Doc.Header: a byte order mark, the block and the
// blank lines before the first text.
func headerLen(src string) int {
	_, _, pos, _ := block(src)
	for _, l := range splitLines(src[pos:]) {
		if !l.blank() {
			break
		}
		pos += len(l.text) + len(l.end)
	}
	return pos
}

// block finds the block between the first line, which must be ---, and the next
// line that is ---. The YAML is src[start:stop] and the closing line ends at
// end. Without a block end is the length of the byte order mark.
func block(src string) (start, stop, end int, ok bool) {
	pos := 0
	if strings.HasPrefix(src, bom) {
		pos = len(bom)
	}
	first := pos
	for i, l := range splitLines(src[pos:]) {
		next := pos + len(l.text) + len(l.end)
		dashes := strings.TrimRight(l.text, " \t") == "---"
		switch {
		case i == 0 && !dashes:
			return 0, 0, first, false
		case i == 0:
			start = next
		case dashes:
			return start, pos, next, true
		}
		pos = next
	}
	return 0, 0, first, false
}

// heading is an ATX heading with text that is a direct child of the document.
// Its line is [start:stop], without the line ending.
type heading struct {
	start, stop, level int
	title              string
}

// headings finds the headings that make cards. CommonMark, as goldmark reads
// it, decides: not those in code, HTML, lists and quotes. Underlined and empty
// headings are left out. goldmark gets "\n" line endings only, since it does not
// take a bare "\r" for one.
func headings(body string) []heading {
	lines := splitLines(body)
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l.text)
		if l.end != "" {
			b.WriteByte('\n')
		}
	}
	src := b.String()

	var out []heading
	i, pos, srcPos := 0, 0, 0 // line i starts at pos in body and at srcPos in src
	for n := blocks.Parse(text.NewReader([]byte(src))).FirstChild(); n != nil; n = n.NextSibling() {
		h, ok := n.(*ast.Heading)
		if !ok || h.Lines().Len() == 0 {
			continue
		}
		seg := h.Lines().At(0)
		for srcPos+len(lines[i].text) < seg.Start {
			pos += len(lines[i].text) + len(lines[i].end)
			srcPos += len(lines[i].text) + 1
			i++
		}
		if l := lines[i].text; isATX(l) {
			out = append(out, heading{start: pos, stop: pos + len(l), level: h.Level, title: strings.TrimSpace(src[seg.Start:seg.Stop])})
		}
	}
	return out
}

// isATX tells a # heading from an underlined one, given the first line of either.
func isATX(line string) bool {
	s := strings.TrimLeft(line, " ")
	rest := strings.TrimLeft(s, "#")
	return len(line)-len(s) <= 3 && len(rest) < len(s) && len(s)-len(rest) <= 6 && rest != "" && util.IsSpace(rest[0])
}
