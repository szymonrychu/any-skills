package skillmd

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"

	"github.com/szymonrychu/any-skills/internal/skills"
)

const (
	toolClassDef  = "classDef tool fill:#e8f0fe,stroke:#1a56db,color:#111"
	skillClassDef = "classDef skill fill:#e6f4ea,stroke:#1e7e34,color:#111"
)

var (
	mermaidToken = regexp.MustCompile(`\[\[(?:skill|tool):[^\[\]]*\]\]`)
	mermaidNode  = regexp.MustCompile(`([A-Za-z_][A-Za-z0-9_]*)(?:\[\[|\(\(|\(\[|\[\(|\[|\(|\{\{|\{|>)\s*"(\[\[(tool|skill):[^\[\]"]*\]\])"\s*(?:\]\]|\)\)|\]\)|\)\]|\]|\)|\}\}|\})`)
)

func isMermaid(n ast.Node, src []byte) bool {
	f, ok := n.(*ast.FencedCodeBlock)
	return ok && string(f.Language(src)) == "mermaid"
}

// mermaidRefs reads the references of one mermaid fence.
func mermaidRefs(f *ast.FencedCodeBlock, src []byte) ([]Ref, error) {
	var refs []Ref
	lines := f.Lines()
	for i := 0; i < lines.Len(); i++ {
		seg := lines.At(i)
		line := string(seg.Value(src))
		for _, m := range mermaidToken.FindAllStringIndex(line, -1) {
			tok := line[m[0]:m[1]]
			isTool := strings.HasPrefix(tok, toolOpen)
			open := refOpen
			if isTool {
				open = toolOpen
			}
			n := &refNode{ref: Ref{Start: seg.Start + m[0], Stop: seg.Start + m[1], Tool: isTool, Mermaid: true}}
			parseRefBody(n, tok[len(open):len(tok)-len(refClose)])
			if n.bad != "" {
				format := refInvalidName
				if n.badTool {
					format = refInvalidTool
				}
				return nil, fmt.Errorf("%w: "+format, skills.ErrInvalid, n.bad)
			}
			refs = append(refs, n.ref)
		}
	}
	return refs, nil
}

// StyleMermaid gives the reference nodes of mermaid fences their shape: a node
// whose label is exactly one tool reference becomes a rectangle of class tool,
// one skill reference a rounded node of class skill, and the classDef lines of
// the classes used are appended once to the fence. Text outside mermaid fences
// is returned as it is.
func StyleMermaid(src string) (string, error) {
	if !strings.Contains(src, "mermaid") || (!strings.Contains(src, refOpen) && !strings.Contains(src, toolOpen)) {
		return src, nil
	}
	b := []byte(src)
	doc := refMarkdown.Parser().Parse(text.NewReader(b))
	type edit struct {
		start, stop int
		with        string
	}
	var edits []edit
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering || !isMermaid(n, b) {
			return ast.WalkContinue, nil
		}
		lines := n.Lines()
		var tool, skill bool
		last := -1
		for i := 0; i < lines.Len(); i++ {
			seg := lines.At(i)
			line := src[seg.Start:seg.Stop]
			styled := mermaidNode.ReplaceAllStringFunc(line, func(m string) string {
				sub := mermaidNode.FindStringSubmatch(m)
				if sub[3] == "tool" {
					tool = true
					return sub[1] + `["` + sub[2] + `"]:::tool`
				}
				skill = true
				return sub[1] + `("` + sub[2] + `"):::skill`
			})
			if styled != line {
				edits = append(edits, edit{seg.Start, seg.Stop, styled})
			}
			last = i
		}
		if last < 0 || (!tool && !skill) {
			return ast.WalkContinue, nil
		}
		seg := lines.At(last)
		eol := "\n"
		if strings.HasSuffix(src[seg.Start:seg.Stop], "\r\n") {
			eol = "\r\n"
		}
		add := ""
		if !strings.HasSuffix(src[seg.Start:seg.Stop], "\n") {
			add = eol
		}
		if tool {
			add += toolClassDef + eol
		}
		if skill {
			add += skillClassDef + eol
		}
		edits = append(edits, edit{seg.Stop, seg.Stop, add})
		return ast.WalkContinue, nil
	})
	if len(edits) == 0 {
		return src, nil
	}
	sort.SliceStable(edits, func(i, j int) bool { return edits[i].start < edits[j].start })
	var out strings.Builder
	pos := 0
	for _, e := range edits {
		out.WriteString(src[pos:e.start])
		out.WriteString(e.with)
		pos = e.stop
	}
	out.WriteString(src[pos:])
	return out.String(), nil
}
