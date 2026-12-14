package skills

import (
	"regexp"
	"strings"
)

var (
	atxHeading = regexp.MustCompile(`^ {0,3}(#{1,6})[ \t]+(.*?)(?:[ \t]+#+)?[ \t]*$`)
	fenceOpen  = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})")
)

// ParseOutline turns markdown into a card tree, the inverse of compiling one:
// each ATX heading up to level splitLevel (1 to 6; 0 means 6) starts a card
// titled with the heading text, and the text up to the next such heading is
// its body. Deeper headings and anything inside fenced code stay in the body.
// A heading becomes the child of the nearest earlier heading of a lower level.
//
// A tree has one root: when the markdown has exactly one top-level heading and
// no text before it, that heading is the root. Otherwise the root is a card
// titled title, holding the text before the first heading; an empty title is
// then skills.ErrInvalid.
func ParseOutline(markdown, title string, splitLevel int) (CardNode, error) {
	pre, top, err := ParseSections(markdown, splitLevel)
	if err != nil {
		return CardNode{}, err
	}
	if len(top) == 1 && pre == "" {
		return top[0], nil
	}
	if strings.TrimSpace(title) == "" {
		return CardNode{}, invalid("the markdown has %d top-level headings and %d characters before the first; pass title for the root card", len(top), len(pre))
	}
	return CardNode{Title: title, Body: pre, Children: top}, nil
}

// ParseSections splits markdown at its headings like ParseOutline and returns
// the text before the first heading and the top-level sections as cards. It
// is how one card holding a whole document is exploded into a subtree.
func ParseSections(markdown string, splitLevel int) (string, []CardNode, error) {
	if splitLevel == 0 {
		splitLevel = 6
	}
	if splitLevel < 1 || splitLevel > 6 {
		return "", nil, invalid("split_level must be 1 to 6")
	}
	type flat struct {
		level, parent int // parent -1 for top level
		title         string
		body          []string
	}
	var (
		preamble []string
		nodes    []flat
		stack    []int // indexes of the open headings
		fence    string
	)
	appendLine := func(line string) {
		if len(nodes) == 0 {
			preamble = append(preamble, line)
			return
		}
		nodes[len(nodes)-1].body = append(nodes[len(nodes)-1].body, line)
	}
	for _, line := range strings.Split(strings.ReplaceAll(markdown, "\r\n", "\n"), "\n") {
		if fenceLine(&fence, line) {
			appendLine(line)
			continue
		}
		m := atxHeading.FindStringSubmatch(line)
		if m == nil || len(m[1]) > splitLevel {
			appendLine(line)
			continue
		}
		level, text := len(m[1]), strings.TrimSpace(m[2])
		if text == "" {
			return "", nil, invalid("a heading of level %d has no text", level)
		}
		for len(stack) > 0 && nodes[stack[len(stack)-1]].level >= level {
			stack = stack[:len(stack)-1]
		}
		parent := -1
		if len(stack) > 0 {
			parent = stack[len(stack)-1]
		}
		nodes = append(nodes, flat{level: level, parent: parent, title: text})
		stack = append(stack, len(nodes)-1)
	}
	var build func(parent int) []CardNode
	build = func(parent int) []CardNode {
		var out []CardNode
		for i, n := range nodes {
			if n.parent == parent {
				out = append(out, CardNode{Title: n.title, Body: trimBlank(n.body), Children: build(i)})
			}
		}
		return out
	}
	return trimBlank(preamble), build(-1), nil
}

// trimBlank joins lines without the blank lines at either end.
func trimBlank(lines []string) string {
	return strings.Trim(strings.Join(lines, "\n"), "\n \t")
}
