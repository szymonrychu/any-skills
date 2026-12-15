// Package skillmd holds the markdown rules of SKILL.md: the header block, the
// tree of cards a text is split into at its headings, and the way back. A text
// that is parsed and compiled again is the same, byte for byte.
package skillmd

// Doc is a SKILL.md as a tree of cards.
type Doc struct {
	// Header is everything before the first text: a byte order mark, the block
	// between the --- lines and the blank lines that follow. Every part can be
	// absent, so a text without a block can still have a Header: ask ReadHeader.
	Header string
	Root   *Node
	EOL    string // line ending of generated lines: "\n" or "\r\n"
}

// Node is a card. Heading, Lead and Tail are source text: the heading line
// without its line ending, the bytes between it and the body, and the bytes
// between the body and the next heading. Nil means that Compile generates it.
type Node struct {
	Title, Body         string
	Heading, Lead, Tail *string
	NoHeading           bool // the root of a text that has no single top heading
	Children            []*Node
}

// walk calls f for n and everything under it in the order of the text.
func walk(n *Node, depth int, f func(n *Node, depth int)) {
	f(n, depth)
	for _, c := range n.Children {
		walk(c, depth+1, f)
	}
}
