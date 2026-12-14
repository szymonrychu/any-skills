package engine_test

import (
	"testing"

	"github.com/szymonrychu/any-sdd/internal/engine"
	"github.com/szymonrychu/any-sdd/internal/sdd"
)

// A compiled document parses back to the tree it came from.
func TestParseOutlineInvertsCompile(t *testing.T) {
	md := "# Plan\n\nWhy.\n\n## Goal\n\nShip it:\n\n```sh\n# keep\n```\n\n### Detail\n\nMore.\n\n## Scope\n\nIn.\n"
	root, err := sdd.ParseOutline(md, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	var toOutline func(n sdd.CardNode) sdd.OutlineNode
	toOutline = func(n sdd.CardNode) sdd.OutlineNode {
		o := sdd.OutlineNode{Card: sdd.Card{Title: n.Title, Body: n.Body}}
		for _, c := range n.Children {
			o.Children = append(o.Children, toOutline(c))
		}
		return o
	}
	if got := engine.Compile([]sdd.OutlineNode{toOutline(root)}); got != md {
		t.Errorf("round trip:\n%s\nwant:\n%s", got, md)
	}
}
