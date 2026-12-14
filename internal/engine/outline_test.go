package engine_test

import (
	"testing"

	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/skills"
)

// A compiled document parses back to the tree it came from.
func TestParseOutlineInvertsCompile(t *testing.T) {
	md := "# Plan\n\nWhy.\n\n## Goal\n\nShip it:\n\n```sh\n# keep\n```\n\n### Detail\n\nMore.\n\n## Scope\n\nIn.\n"
	root, err := skills.ParseOutline(md, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	var toOutline func(n skills.CardNode) skills.OutlineNode
	toOutline = func(n skills.CardNode) skills.OutlineNode {
		o := skills.OutlineNode{Card: skills.Card{Title: n.Title, Body: n.Body}}
		for _, c := range n.Children {
			o.Children = append(o.Children, toOutline(c))
		}
		return o
	}
	if got := engine.Compile([]skills.OutlineNode{toOutline(root)}); got != md {
		t.Errorf("round trip:\n%s\nwant:\n%s", got, md)
	}
}
