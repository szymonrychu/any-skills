package skillmd

import "strings"

// Compile writes the document: source text where a card has it, generated text
// where it has not.
func (d Doc) Compile() string {
	s, _ := d.compile()
	return s
}

// Swallowed counts the headings that Compile writes but CommonMark does not read
// as headings, because the text before them leaves a code block or an HTML
// comment open.
func (d Doc) Swallowed() int {
	s, written := d.compile()
	read := map[int]bool{}
	for _, h := range headings(s[len(d.Header):]) {
		read[len(d.Header)+h.start] = true
	}
	lost := 0
	for _, pos := range written {
		if !read[pos] {
			lost++
		}
	}
	return lost
}

// compile also returns where each heading line starts.
func (d Doc) compile() (string, []int) {
	type card struct {
		*Node
		depth int
	}
	var cards []card
	walk(d.Root, 1, func(n *Node, depth int) { cards = append(cards, card{n, depth}) })

	w := writer{eol: d.EOL}
	var starts []int
	w.WriteString(d.Header)
	for i, c := range cards {
		if !c.NoHeading {
			w.endLine()
			if i > 0 && c.Heading == nil && c.Lead == nil { // a new card
				w.blankLine()
			}
			starts = append(starts, w.Len())
			if c.Heading != nil {
				w.WriteString(*c.Heading)
			} else {
				w.WriteString(strings.Repeat("#", min(c.depth, 6)) + " " + c.Title)
			}
		}
		if c.Lead != nil {
			w.WriteString(*c.Lead)
		} else if c.Body != "" && !c.NoHeading {
			w.endLine()
			w.blankLine()
		}
		if c.Body != "" {
			w.endLine()
			w.WriteString(c.Body)
		}
		if c.Tail != nil {
			w.WriteString(*c.Tail)
		} else if !c.NoHeading || c.Body != "" {
			w.endLine()
			if i+1 < len(cards) {
				w.blankLine()
			}
		}
	}
	return w.String(), starts
}

type writer struct {
	strings.Builder
	eol string
}

// endLine ends the last line if it is not ended. A byte order mark is not a line.
func (w *writer) endLine() {
	if s := w.String(); s != "" && s != bom && !endsLine(s) {
		w.WriteString(w.eol)
	}
}

// blankLine writes a blank line unless the text, which ends with a line ending,
// is empty or has one at its end.
func (w *writer) blankLine() {
	s := w.String()
	if s == "" || s == bom {
		return
	}
	last := strings.TrimSuffix(s, "\n")
	if len(last) == len(s) || strings.HasSuffix(last, "\r") {
		last = strings.TrimSuffix(last, "\r")
	}
	if last = strings.TrimRight(last, " \t"); last == "" || endsLine(last) {
		return
	}
	w.WriteString(joinable(s, w.eol))
}

func endsLine(s string) bool {
	return strings.HasSuffix(s, "\n") || strings.HasSuffix(s, "\r")
}
