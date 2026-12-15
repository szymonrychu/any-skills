package skillmd

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// The card operations change the tree in place and keep every source byte of
// the cards they do not touch: an operation only sets the fields of the cards
// it names, and a card keeps its Heading, Lead and Tail wherever they still
// mean the same. Every operation that can fail checks Swallowed: when the
// change would leave a code block or an HTML comment open over the cards after
// it, it is refused and the document is as it was.
//
// Every operation also keeps the nesting: read back, the compiled text gives
// the same tree (see nesting).
//
// Each operation compiles and re-parses the whole text twice (linear in its
// size) to count swallowed headings and check the nesting; an API that runs
// many operations at once should check once per batch instead.

const (
	swallowText = "this text leaves a code block or an HTML comment open, so the cards after it would disappear; close it first"
	sixText     = "cards nest at most six heading levels deep"
	headerText  = "this text has a --- line that would close a header block at the top of the file, taking the cards before it into the header; change that line"
	nestText    = "the heading levels here would nest the cards differently when the file is read back; use a heading deeper than its card's"
	titleText   = "a card title is one line of 1 to 200 characters, not ending in #"
	maxTitle    = 200
)

// checkTitle refuses a title that would not be read back as the same one line
// heading: empty, over maxTitle characters, holding a line break, or ending in
// a run of # that a reader takes for the heading's closing sequence.
func checkTitle(title string) error {
	t := strings.TrimSpace(title)
	closing := strings.TrimRight(t, "#")
	if t == "" || utf8.RuneCountInString(t) > maxTitle || strings.ContainsAny(t, "\r\n\u0085\u2028\u2029") ||
		len(closing) < len(t) && (closing == "" || strings.HasSuffix(closing, " ") || strings.HasSuffix(closing, "\t")) {
		return skills.Refused(skills.ErrInvalid, titleText)
	}
	return nil
}

// asParagraph returns line so that a reader takes it, alone between blank
// lines, for a plain paragraph: as it is, or with its first marker escaped by
// a backslash when it would start a heading, list, quote, rule, fence, HTML
// block or link definition.
func asParagraph(line string) (string, error) {
	if CheckMarkers(line) == nil && isParagraph(line) {
		return line, nil
	}
	i := len(line) - len(strings.TrimLeft(line, "0123456789")) // a list number
	if i < len(line) && strings.IndexByte("!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~", line[i]) >= 0 {
		if s := line[:i] + `\` + line[i:]; isParagraph(s) {
			return s, nil
		}
	}
	return "", refuse("the title %q cannot be written as plain text", line)
}

func isParagraph(line string) bool {
	doc := blocks.Parse(text.NewReader([]byte(line)))
	p, ok := doc.FirstChild().(*ast.Paragraph)
	return ok && p.NextSibling() == nil && p.Lines().Len() == 1
}

func refuse(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{skills.ErrInvalid}, a...)...)
}

// SetBody replaces the text of n. Lines that did not change keep their line
// endings (MergeEOL) and blank lines around the text are dropped, so saving
// the text unedited, from a browser or an agent, changes nothing.
func (d *Doc) SetBody(n *Node, body string) error {
	return d.change(func() error {
		if _, _, _, ok := d.locate(n); !ok {
			return refuse("the card is not in this text")
		}
		if err := CheckMarkers(body); err != nil {
			return err
		}
		body = MergeEOL(n.Body, trimBlank(body), d.eol())
		switch {
		case body == n.Body:
			return nil
		case body == "":
			n.Lead = nil // the heading is followed by the old tail
			if n.NoHeading {
				n.Tail = nil
			}
		case n.Body == "":
			n.Lead, n.Tail = nil, nil // an empty card holds its spacing in Lead
		}
		n.Body = body
		return nil
	})
}

// Rename gives n a new title and a generated heading line. The same title
// changes nothing. A root without a heading gets one.
func (d *Doc) Rename(n *Node, title string) error {
	return d.change(func() error {
		if _, _, _, ok := d.locate(n); !ok {
			return refuse("the card is not in this text")
		}
		if err := checkTitle(title); err != nil {
			return err
		}
		title = strings.TrimSpace(title)
		if title == n.Title {
			return nil
		}
		n.Title, n.Heading = title, nil
		if n.NoHeading {
			n.NoHeading, n.Lead = false, nil
			if n.Body == "" {
				n.Tail = nil
			}
		}
		return nil
	})
}

// Move puts n, with everything under it, under parent at pos (counted without
// n; negative or past the end appends). The cards keep their source text. n's
// heading moves as many levels as its depth changed, so moving back restores
// it; when that level does not nest at the new place, the nearest one that
// does is taken. The heading lines under n move as many levels as n's. A
// branch that would need a level over 6 is refused.
func (d *Doc) Move(n, parent *Node, pos int) error {
	return d.change(func() error {
		from, i, depth, ok := d.locate(n)
		if !ok {
			return refuse("the card is not in this text")
		}
		if from == nil {
			return refuse("the top card cannot be moved")
		}
		_, _, parentDepth, ok := d.locate(parent)
		if !ok {
			return refuse("the card to move under is not in this text")
		}
		if contains(n, parent) {
			return refuse("a card cannot move under itself or a card under it")
		}
		old := levels(d.Root)[n]
		from.Children = remove(from.Children, i)
		parent.Children = insert(parent.Children, pos, n)
		branch := map[*Node]*string{}
		walk(n, 0, func(c *Node, _ int) { branch[c] = c.Heading })
		// shift moves every source heading line of the branch by delta levels.
		shift := func(delta int) error {
			for c, line := range branch {
				c.Heading = line
				if line != nil && delta != 0 {
					if l, ok := relevel(*line, delta); ok {
						c.Heading = l
					} else {
						return skills.Refused(skills.ErrInvalid, sixText)
					}
				}
			}
			return d.nesting()
		}
		if n.Heading == nil { // its level is generated: the branch follows it
			return shift(levels(d.Root)[n] - old)
		}
		want := old + parentDepth + 1 - depth
		for dist := range 7 {
			for _, level := range []int{want - dist, want + dist} {
				if level >= 1 && level <= 6 && shift(level-old) == nil {
					return nil
				}
			}
		}
		return shift(levels(d.Root)[parent] + 1 - old)
	})
}

// Split cuts the text of n at offset, counted in characters. n keeps the text
// before it; a new card titled title follows n as a sibling with the text
// after it and n's children. The blank lines at the cut stay after n, and the
// bytes that followed n's text follow the new card's.
func (d *Doc) Split(n *Node, offset int, title string) (*Node, error) {
	var m *Node
	err := d.change(func() error {
		parent, i, _, ok := d.locate(n)
		if !ok {
			return refuse("the card is not in this text")
		}
		if parent == nil {
			return refuse("the top card cannot be split, as it can have no card next to it")
		}
		if err := checkTitle(title); err != nil {
			return err
		}
		size := utf8.RuneCountInString(n.Body)
		if offset <= 0 || offset >= size {
			return refuse("offset %d is not inside the text of the card (1 to %d)", offset, size-1)
		}
		at := len(n.Body)
		for j := range n.Body {
			if offset == 0 {
				at = j
				break
			}
			offset--
		}
		var first, second Node
		first.setText(n.Body[:at])
		second.setText(n.Body[at:])
		if first.Body == "" || second.Body == "" {
			return refuse("the cut leaves no text on one side")
		}
		if err := CheckMarkers(second.Body); err != nil { // the cut starts a line
			return err
		}
		m = &Node{Title: strings.TrimSpace(title), Body: second.Body, Tail: join(second.Tail, n.Tail), Children: n.Children}
		n.Body, n.Tail, n.Children = *first.Lead+first.Body, nil, nil
		if gap := *first.Tail + *second.Lead; gap != "" {
			n.Tail = &gap
		}
		parent.Children = insert(parent.Children, i+1, m)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return m, nil
}

// Join merges n into the card before it at the same level and returns that
// card. Its text becomes its own text, a blank line, n's title, a blank line
// and n's text; n's children follow its own. A title that would read as more
// than a plain paragraph gets its first marker escaped with a backslash. Source blank lines are kept where
// they hold a blank line.
func (d *Doc) Join(n *Node) (*Node, error) {
	var p *Node
	err := d.change(func() error {
		parent, i, _, ok := d.locate(n)
		if !ok {
			return refuse("the card is not in this text")
		}
		if parent == nil {
			return refuse("the top card cannot be joined")
		}
		if i == 0 {
			return refuse("the card has no card before it at its level to join")
		}
		p = parent.Children[i-1]
		text := p.Body
		add := func(sep *string, s string) {
			if s == "" {
				return
			}
			if text != "" {
				if holdsBlankLine(sep) {
					text += *sep
				} else {
					text += d.eol() + d.eol()
				}
			}
			text += s
		}
		var sep *string
		if len(p.Children) == 0 {
			sep = p.Tail
		}
		title := n.Title
		if title != "" {
			var err error
			if title, err = asParagraph(title); err != nil {
				return err
			}
		}
		add(sep, title)
		add(n.Lead, n.Body)
		if err := CheckMarkers(text); err != nil {
			return err
		}
		tail := n.Tail
		if n.Body == "" && n.Lead != nil {
			tail = join(n.Lead, n.Tail)
		}
		// The spacing before p's first child stays before it.
		switch {
		case len(p.Children) == 0:
			p.Tail = tail
		case p.Body == "":
			p.Tail = join(p.Lead, p.Tail)
		}
		if p.Body == "" {
			p.Lead = nil
		}
		p.Body = text
		p.Children = append(slices.Clone(p.Children), n.Children...)
		parent.Children = remove(parent.Children, i)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return p, nil
}

// Explode turns the headings in the text of n into cards, nested by level,
// before n's existing children, and returns them in the order of the text.
// Every card keeps its source heading line and spacing, so the compiled text
// does not change.
func (d *Doc) Explode(n *Node) ([]*Node, error) {
	var out []*Node
	err := d.change(func() error {
		if _, _, _, ok := d.locate(n); !ok {
			return refuse("the card is not in this text")
		}
		text := n.Body
		if err := CheckMarkers(text); err != nil {
			return err
		}
		hs := headings(text)
		if len(hs) == 0 {
			return refuse("the text of the card has no headings to make cards of")
		}
		tail := n.Tail
		if hs[0].start > 0 {
			var pre Node
			pre.setText(text[:hs[0].start])
			n.Body, n.Tail = *pre.Lead+pre.Body, pre.Tail
		} else {
			// A generated lead stays generated: Compile then writes after the
			// empty card what it wrote before the text.
			n.Body, n.Tail = "", nil
			if n.Lead != nil {
				n.Tail = new(string)
			}
		}
		var kids []*Node
		path, levels := []*Node{n}, []int{0}
		for i, h := range hs {
			stop := len(text)
			if i+1 < len(hs) {
				stop = hs[i+1].start
			}
			line := text[h.start:h.stop]
			c := &Node{Title: h.title, Heading: &line}
			c.setText(text[h.stop:stop])
			for levels[len(levels)-1] >= h.level {
				path, levels = path[:len(path)-1], levels[:len(levels)-1]
			}
			if top := path[len(path)-1]; top == n {
				kids = append(kids, c)
			} else {
				top.Children = append(top.Children, c)
			}
			path, levels = append(path, c), append(levels, h.level)
			out = append(out, c)
		}
		last := out[len(out)-1]
		switch {
		case tail == nil && *last.Tail == "":
			last.Tail = nil // generated, as n's was
		case last.Body != "":
			last.Tail = join(last.Tail, tail)
		default:
			last.Lead, last.Tail = join(last.Lead, tail), join(last.Tail, nil)
		}
		n.Children = append(kids, n.Children...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Remove deletes n and everything under it.
func (d *Doc) Remove(n *Node) error {
	return d.change(func() error {
		parent, i, _, ok := d.locate(n)
		if !ok {
			return refuse("the card is not in this text")
		}
		if parent == nil {
			return refuse("the top card cannot be deleted")
		}
		parent.Children = remove(parent.Children, i)
		return nil
	})
}

// Add puts n, with its children, under parent at pos (negative or past the end
// appends). A new card, one without source text, gets its title trimmed and
// its text in the file's line ending without blank lines around it; a card
// that has source text, such as one just removed, is put back as it is.
func (d *Doc) Add(parent *Node, pos int, n *Node) error {
	return d.AddAll(parent, pos, []*Node{n})
}

// AddAll is Add for several cards at once: they go in one after the other from
// pos, and the document is checked once, so adding many cards costs one check.
// Either all go in or none does.
func (d *Doc) AddAll(parent *Node, pos int, ns []*Node) error {
	return d.change(func() error {
		if _, _, _, ok := d.locate(parent); !ok {
			return refuse("the card to add under is not in this text")
		}
		in := map[*Node]bool{}
		walk(d.Root, 1, func(c *Node, _ int) { in[c] = true })
		var err error
		for _, n := range ns {
			if n == nil {
				return refuse("no card to add")
			}
			walk(n, 1, func(c *Node, _ int) {
				switch {
				case err != nil:
				case in[c]:
					err = refuse("the card is already in this text")
				case c.Heading == nil && checkTitle(c.Title) != nil:
					err = checkTitle(c.Title)
				default:
					err = CheckMarkers(c.Body)
				}
				in[c] = true
				c.NoHeading = false
				if c.Heading == nil && c.Lead == nil && c.Tail == nil {
					c.Title, c.Body = strings.TrimSpace(c.Title), MergeEOL("", trimBlank(c.Body), d.eol())
				}
			})
		}
		if err != nil {
			return err
		}
		for i, n := range ns {
			at := pos
			if pos >= 0 {
				at = pos + i
			}
			parent.Children = insert(parent.Children, at, n)
		}
		return nil
	}, ns...)
}

// change runs f and undoes everything it did when it fails or leaves more
// headings swallowed than before. extra are cards outside the document that f
// may change.
func (d *Doc) change(f func() error, extra ...*Node) error {
	if d.Root == nil {
		return refuse("the text has no cards")
	}
	before, nested := d.Swallowed(), d.nesting() == nil
	header := headerLen(d.Compile()) == len(d.Header)
	type saved struct {
		n *Node
		v Node
	}
	var all []saved
	keep := func(n *Node, _ int) {
		v := *n
		v.Children = slices.Clone(n.Children)
		all = append(all, saved{n, v})
	}
	walk(d.Root, 1, keep)
	for _, n := range extra {
		if n != nil {
			walk(n, 1, keep)
		}
	}
	err := f()
	if err == nil && d.Swallowed() > before {
		err = skills.Refused(skills.ErrInvalid, swallowText)
	}
	if err == nil && header && headerLen(d.Compile()) != len(d.Header) {
		err = skills.Refused(skills.ErrInvalid, headerText)
	}
	if err == nil && nested {
		err = d.nesting()
	}
	if err != nil {
		for _, s := range all {
			*s.n = s.v
		}
	}
	return err
}

// locate finds n: its parent (nil for the root), its place among the parent's
// children and its depth (1 for the root).
func (d *Doc) locate(n *Node) (parent *Node, index, depth int, ok bool) {
	if n == nil || d.Root == nil {
		return nil, 0, 0, false
	}
	if n == d.Root {
		return nil, 0, 1, true
	}
	var find func(p *Node, at int) bool
	find = func(p *Node, at int) bool {
		for i, c := range p.Children {
			if c == n {
				parent, index, depth = p, i, at+1
				return true
			}
			if find(c, at+1) {
				return true
			}
		}
		return false
	}
	ok = find(d.Root, 1)
	return parent, index, depth, ok
}

func (d *Doc) eol() string {
	if d.EOL == "" {
		return "\n"
	}
	return d.EOL
}

// contains reports whether c is n or under it.
func contains(n, c *Node) bool {
	found := false
	walk(n, 0, func(x *Node, _ int) { found = found || x == c })
	return found
}

// relevel adds delta # to a heading line; false when the level would leave 1
// to 6.
func relevel(line string, delta int) (*string, bool) {
	i := len(line) - len(strings.TrimLeft(line, " "))
	j := i + len(line[i:]) - len(strings.TrimLeft(line[i:], "#"))
	level := j - i + delta
	if level < 1 || level > 6 {
		return nil, false
	}
	s := line[:i] + strings.Repeat("#", level) + line[j:]
	return &s, true
}

// nesting refuses a tree that the compiled text would not give back when it
// is read: every card's heading is deeper than its parent's and not deeper than
// the one of the sibling before it, at most level 6, and the headings inside a
// card's text, which a reader makes cards before its children, are deeper than
// the card's and not above its first child's.
func (d Doc) nesting() error {
	lv := levels(d.Root)
	var err error
	walk(d.Root, 1, func(n *Node, _ int) {
		for i, c := range n.Children {
			switch {
			case err != nil:
			case lv[c] > 6:
				err = skills.Refused(skills.ErrInvalid, sixText)
			case lv[c] <= lv[n] || i > 0 && lv[c] > lv[n.Children[i-1]]:
				err = skills.Refused(skills.ErrInvalid, nestText)
			}
		}
		if err != nil || !strings.Contains(n.Body, "#") {
			return
		}
		inner := 7
		for _, h := range headings(n.Body) {
			inner = min(inner, h.level)
		}
		if inner <= lv[n] || len(n.Children) > 0 && inner < 7 && inner < lv[n.Children[0]] {
			err = skills.Refused(skills.ErrInvalid, nestText)
		}
	})
	return err
}

// trimBlank drops the blank lines around s and the line ending of its last line.
func trimBlank(s string) string {
	var n Node
	n.setText(s)
	return n.Body
}

// holdsBlankLine reports whether the spacing s, which starts with the line
// ending of the line before it, holds a blank line.
func holdsBlankLine(s *string) bool {
	if s == nil {
		return false
	}
	ends := 0
	for _, l := range splitLines(*s) {
		if l.end != "" {
			ends++
		}
	}
	return ends >= 2
}

// join puts two pieces of source text together; nil only when both are nil.
func join(a, b *string) *string {
	if a == nil && b == nil {
		return nil
	}
	var s string
	if a != nil {
		s = *a
	}
	if b != nil {
		s += *b
	}
	return &s
}

func remove(ns []*Node, i int) []*Node {
	return append(slices.Clone(ns[:i]), ns[i+1:]...)
}

func insert(ns []*Node, pos int, n *Node) []*Node {
	if pos < 0 || pos > len(ns) {
		pos = len(ns)
	}
	out := make([]*Node, 0, len(ns)+1)
	out = append(out, ns[:pos]...)
	out = append(out, n)
	return append(out, ns[pos:]...)
}
