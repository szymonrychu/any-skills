package web

import (
	"bytes"
	"html/template"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/renderer/html"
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

// renderMarkdown turns untrusted markdown into safe HTML.
func renderMarkdown(src string) template.HTML {
	var buf bytes.Buffer
	if err := md.Convert([]byte(src), &buf); err != nil {
		return template.HTML(template.HTMLEscapeString(src))
	}
	return template.HTML(buf.String())
}
