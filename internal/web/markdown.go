package web

import (
	"bytes"
	"html/template"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// md renders GitHub flavoured markdown (tables, strikethrough, autolinks,
// task lists) with raw HTML disabled: goldmark drops raw HTML unless
// html.WithUnsafe is set, which is never done here. Table cell alignment is an
// align attribute, not the default style attribute, because the CSP
// (style-src 'self') blocks inline styles. extension.GFM takes no options, so
// its parts are listed. goldmark empties dangerous URLs (javascript:, vbscript:,
// file: and data: except png, gif, jpeg, webp and svg+xml images) in links and
// images but not in autolinks, so autolinks are drawn by autoLinkRenderer, which
// applies the same html.IsDangerousURL check.
var md = goldmark.New(
	goldmark.WithExtensions(
		extension.NewTable(extension.WithTableCellAlignMethod(extension.TableCellAlignAttribute)),
		extension.Strikethrough,
		extension.Linkify,
		extension.TaskList,
	),
	goldmark.WithParserOptions(parser.WithASTTransformers(util.Prioritized(mentionLinks{}, 500))),
	goldmark.WithRendererOptions(renderer.WithNodeRenderers(util.Prioritized(autoLinkRenderer{}, 999))),
)

// autoLinkRenderer replaces goldmark's autolink rendering (priority 1000) and
// writes an empty href for a dangerous URL.
type autoLinkRenderer struct{}

func (autoLinkRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindAutoLink, renderAutoLink)
}

func renderAutoLink(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*ast.AutoLink)
	url := n.URL(source)
	_, _ = w.WriteString(`<a href="`)
	if !html.IsDangerousURL(url) {
		if n.AutoLinkType == ast.AutoLinkEmail && !bytes.HasPrefix(bytes.ToLower(url), []byte("mailto:")) {
			_, _ = w.WriteString("mailto:")
		}
		_, _ = w.Write(util.EscapeHTML(util.URLEscape(url, false)))
	}
	_ = w.WriteByte('"')
	if n.Attributes() != nil {
		html.RenderAttributes(w, n, html.LinkAttributeFilter)
	}
	_ = w.WriteByte('>')
	_, _ = w.Write(util.EscapeHTML(n.Label(source)))
	_, _ = w.WriteString("</a>")
	return ast.WalkContinue, nil
}

var mentionContextKey = parser.NewContextKey()

// mentionLinks turns an inline code span that is exactly the name of a
// mentioned skill into a link to it (a published text writes references as
// names in backticks).
type mentionLinks struct{}

func (mentionLinks) Transform(doc *ast.Document, reader text.Reader, pc parser.Context) {
	set, _ := pc.Get(mentionContextKey).(map[string]bool)
	if len(set) == 0 {
		return
	}
	var spans []*ast.CodeSpan
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if cs, ok := n.(*ast.CodeSpan); ok && entering {
			if _, inLink := n.Parent().(*ast.Link); !inLink {
				spans = append(spans, cs)
			}
		}
		return ast.WalkContinue, nil
	})
	for _, cs := range spans {
		var name []byte
		for c := cs.FirstChild(); c != nil; c = c.NextSibling() {
			if t, ok := c.(*ast.Text); ok {
				name = append(name, t.Segment.Value(reader.Source())...)
			}
		}
		if !set[string(name)] {
			continue
		}
		link := ast.NewLink()
		link.Destination = []byte(skillURL(string(name)))
		parent := cs.Parent()
		parent.ReplaceChild(parent, cs, link)
		link.AppendChild(link, cs)
	}
}

// renderMarkdown turns untrusted markdown into safe HTML; a code span equal to
// one of mentions becomes a link to that skill.
func renderMarkdown(src string, mentions []string) template.HTML {
	pc := parser.NewContext()
	set := map[string]bool{}
	for _, m := range mentions {
		set[m] = true
	}
	pc.Set(mentionContextKey, set)
	var buf bytes.Buffer
	if err := md.Convert([]byte(src), &buf, parser.WithContext(pc)); err != nil {
		return template.HTML(template.HTMLEscapeString(src))
	}
	return template.HTML(buf.String()) //nolint:gosec // goldmark drops raw HTML
}
