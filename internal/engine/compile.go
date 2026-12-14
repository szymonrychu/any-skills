package engine

import (
	"strings"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// Compile renders a card tree as markdown, depth first: each title is an ATX
// heading at depth+1 (capped at h6) with the body below it, and one blank
// line separates cards.
func Compile(tree []skills.OutlineNode) string {
	var parts []string
	skills.WalkCards(tree, func(level int, n skills.OutlineNode) {
		part := strings.Repeat("#", level) + " " + n.Title
		if body := strings.TrimRight(n.Body, "\n"); body != "" {
			part += "\n\n" + body
		}
		parts = append(parts, part)
	})
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, "\n\n") + "\n"
}
