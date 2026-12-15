package skillmd

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// The card operations change the tree in place and keep every source byte of
// the cards they do not touch: an operation only sets the fields of the cards
// it names, and a card keeps its Heading, Lead and Tail wherever they still
// mean the same. Every operation that can fail checks Swallowed: when the
// change would leave a code block or an HTML comment open over the cards after
// it, it is refused and the document is as it was.
//
// Each operation compiles and re-parses the whole text twice (linear in its
// size) to count swallowed headings; an API that runs many operations at once
// should check Swallowed once per batch instead.

const (
	swallowText = "this text leaves a code block or an HTML comment open, so the cards after it would disappear; close it first"
	titleText   = "a card title is one line of 1 to 200 characters"
	maxTitle    = 200
)

// checkTitle refuses a title that would not be read back as the same one line
// heading: empty, over maxTitle characters or holding a line break.
func checkTitle(title string) error {
	t := strings.TrimSpace(title)
	if t == "" || utf8.RuneCountInString(t) > maxTitle || strings.ContainsAny(t, "\r\n\u0085\u2028\u2029") {
		return skills.Refused(skills.ErrInvalid, titleText)
	}
	return nil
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
// n; negative or past the end appends). The cards keep their source text;
// when the depth changes, each heading line gets as many more or fewer # as
// the depth changed, so moving back restores it. A line that would leave
// levels 1 to 6 is generated instead.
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
		from.Children = remove(from.Children, i)
		parent.Children = insert(parent.Children, pos, n)
		if delta := parentDepth + 1 - depth; delta != 0 {
			walk(n, 0, func(c *Node, _ int) {
				if c.Heading != nil {
					c.Heading = relevel(*c.Heading, delta)
				}
			})
		}
		return nil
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
// and n's text; n's children follow its own. Source blank lines are kept where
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
		add(sep, n.Title)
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
	return d.change(func() error {
		if _, _, _, ok := d.locate(parent); !ok {
			return refuse("the card to add under is not in this text")
		}
		if n == nil {
			return refuse("no card to add")
		}
		in := map[*Node]bool{}
		walk(d.Root, 1, func(c *Node, _ int) { in[c] = true })
		var err error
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
		if err != nil {
			return err
		}
		parent.Children = insert(parent.Children, pos, n)
		return nil
	}, n)
}

// change runs f and undoes everything it did when it fails or leaves more
// headings swallowed than before. extra are cards outside the document that f
// may change.
func (d *Doc) change(f func() error, extra ...*Node) error {
	if d.Root == nil {
		return refuse("the text has no cards")
	}
	before := d.Swallowed()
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

// relevel adds delta # to a heading line, or returns nil (a generated line)
// when the level would leave 1 to 6.
func relevel(line string, delta int) *string {
	i := len(line) - len(strings.TrimLeft(line, " "))
	j := i + len(line[i:]) - len(strings.TrimLeft(line[i:], "#"))
	level := j - i + delta
	if level < 1 || level > 6 {
		return nil
	}
	s := line[:i] + strings.Repeat("#", level) + line[j:]
	return &s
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
