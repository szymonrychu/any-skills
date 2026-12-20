package skillmd

import (
	"bytes"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// Ref is one reference in card text: [[skill:NAME]] as written, or
// [[skill:@ID]] as stored. Start and Stop are byte offsets in the text, Stop
// exclusive. For a skill exactly one of Name and ID is set. A tool reference
// has Tool set and is [[tool:SERVER/NAME]] as written (ToolServer and ToolName)
// or [[tool:@ID]] as stored (ToolID). Mermaid is set for a reference inside a
// mermaid fence, where the text replacing it is a label, not markdown.
type Ref struct {
	Start, Stop int
	Name        string
	ID          skills.SkillID
	Tool        bool
	Mermaid     bool
	ToolServer  string
	ToolName    string
	ToolID      skills.ToolID
}

const (
	refOpen        = "[[skill:"
	toolOpen       = "[[tool:"
	refClose       = "]]"
	refShownMax    = 64  // characters of a refused name shown in the error
	refPriority    = 150 // before links (200), so a reference is not read as a link
	refNameHelp    = "use lowercase letters, digits and single hyphens"
	refInvalidName = "%q is not a skill name: " + refNameHelp
	refInvalidTool = "%q is not a tool reference: write [[tool:server/name]], the names holding letters, digits, dots, hyphens and underscores"
)

// refNode is the AST node of one reference. bad is the text of a reference
// whose name is not valid.
type refNode struct {
	ast.BaseInline
	ref     Ref
	bad     string
	badTool bool
}

var refKind = ast.NewNodeKind("SkillRef")

func (n *refNode) Kind() ast.NodeKind { return refKind }
func (n *refNode) Dump(source []byte, level int) {
	ast.DumpHelper(n, source, level, nil, nil)
}

// refParser is the inline parser on "[" that recognises references.
type refParser struct{}

func (refParser) Trigger() []byte { return []byte{'['} }

func (refParser) Parse(_ ast.Node, block text.Reader, _ parser.Context) ast.Node {
	line, seg := block.PeekLine()
	opener := refOpenB
	isTool := bytes.HasPrefix(line, toolOpenB)
	if isTool {
		opener = toolOpenB
	} else if !bytes.HasPrefix(line, refOpenB) {
		return nil
	}
	// The closing brackets are searched only up to the next opener, so every
	// byte of a line is searched once however many openers are unclosed.
	rest := line[len(opener):]
	window := rest
	for _, o := range [][]byte{refOpenB, toolOpenB} {
		if next := bytes.Index(window, o); next >= 0 {
			window = window[:next]
		}
	}
	end := bytes.Index(window, refCloseB)
	if end < 0 {
		return nil
	}
	body := string(rest[:end])
	total := len(opener) + end + len(refCloseB)
	n := &refNode{ref: Ref{Start: seg.Start, Stop: seg.Start + total, Tool: isTool}}
	parseRefBody(n, body)
	block.Advance(total)
	return n
}

// parseRefBody reads the inside of a reference, the text between the opener and
// the closing brackets, into n.
func parseRefBody(n *refNode, body string) {
	if n.ref.Tool {
		parseToolBody(n, body)
		return
	}
	switch {
	case strings.HasPrefix(body, "@"):
		id, err := strconv.ParseInt(body[1:], 10, 64)
		if err != nil || id <= 0 || body[1] == '+' || body[1] == '0' {
			n.bad = refShown(body)
		} else {
			n.ref.ID = skills.SkillID(id)
		}
	case skills.ValidName(body):
		n.ref.Name = body
	default:
		n.bad = refShown(body)
	}
}

var toolWord = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// parseToolBody reads the inside of a tool reference into n.
func parseToolBody(n *refNode, body string) {
	if rest, ok := strings.CutPrefix(body, "@"); ok {
		id, err := strconv.ParseInt(rest, 10, 64)
		if err != nil || id <= 0 || rest[0] == '+' || rest[0] == '0' {
			n.bad, n.badTool = refShownAs(toolOpen, body), true
			return
		}
		n.ref.ToolID = skills.ToolID(id)
		return
	}
	server, name, found := strings.Cut(body, "/")
	if !found || !toolWord.MatchString(server) || !toolWord.MatchString(name) {
		n.bad, n.badTool = refShownAs(toolOpen, body), true
		return
	}
	n.ref.ToolServer, n.ref.ToolName = server, name
}

var (
	refOpenB  = []byte(refOpen)
	toolOpenB = []byte(toolOpen)
	refCloseB = []byte(refClose)
)

var refMarkdown = goldmark.New(goldmark.WithParserOptions(
	parser.WithInlineParsers(util.Prioritized(refParser{}, refPriority)),
))

// refShown is the reference as shown in an error: the name is cut to refShownMax
// characters, on a character boundary, and "..." marks the cut.
func refShown(body string) string { return refShownAs(refOpen, body) }

func refShownAs(open, body string) string {
	if r := []rune(body); len(r) > refShownMax {
		body = string(r[:refShownMax]) + "..."
	}
	return open + body + refClose
}

// refScan finds every reference outside code, and inside mermaid fences, in text order, and the first
// invalid one as an error.
func refScan(src string) ([]Ref, error) {
	if !strings.Contains(src, refOpen) && !strings.Contains(src, toolOpen) {
		return nil, nil
	}
	b := []byte(src)
	doc := refMarkdown.Parser().Parse(text.NewReader(b))
	var refs []Ref
	var err error
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if f, ok := n.(*ast.FencedCodeBlock); ok && entering && isMermaid(f, b) {
			found, ferr := mermaidRefs(f, b)
			if ferr != nil {
				err = ferr
				return ast.WalkStop, nil
			}
			refs = append(refs, found...)
		}
		if r, ok := n.(*refNode); ok && entering {
			if r.bad != "" {
				format := refInvalidName
				if r.badTool {
					format = refInvalidTool
				}
				err = fmt.Errorf("%w: "+format, skills.ErrInvalid, r.bad)
				return ast.WalkStop, nil
			}
			refs = append(refs, r.ref)
		}
		return ast.WalkContinue, nil
	})
	if err != nil {
		return nil, err
	}
	sort.SliceStable(refs, func(i, j int) bool { return refs[i].Start < refs[j].Start })
	return refs, nil
}

// FindRefs returns the references in card text, in both forms, outside code,
// raw HTML and autolinks. A reference with an invalid name is ErrInvalid.
func FindRefs(src string) ([]Ref, error) { return refScan(src) }

// FindUserRefs is FindRefs for text a person or an agent wrote: the stored
// form [[skill:@ID]] is not a name there and is ErrInvalid.
func FindUserRefs(src string) ([]Ref, error) {
	refs, err := refScan(src)
	if err != nil {
		return nil, err
	}
	for _, r := range refs {
		if r.ID != 0 || r.ToolID != 0 {
			format := refInvalidName
			if r.Tool {
				format = refInvalidTool
			}
			return nil, fmt.Errorf("%w: "+format, skills.ErrInvalid, src[r.Start:r.Stop])
		}
	}
	return refs, nil
}

// ReplaceRefs returns src with every reference replaced by f(ref). Text that
// holds no reference is returned unchanged.
func ReplaceRefs(src string, f func(Ref) string) (string, error) {
	refs, err := refScan(src)
	if err != nil {
		return "", err
	}
	if len(refs) == 0 {
		return src, nil
	}
	var b strings.Builder
	last := 0
	for _, r := range refs {
		b.WriteString(src[last:r.Start])
		b.WriteString(f(r))
		last = r.Stop
	}
	b.WriteString(src[last:])
	return b.String(), nil
}

const nameWord = `[a-z0-9]+(?:-[a-z0-9]+)*`

var (
	importSpan   = regexp.MustCompile("`([^`\\n]+)`")
	importPrefix = regexp.MustCompile(`(?:^|[^A-Za-z0-9_-])(` + nameWord + `):(` + nameWord + `)`)
	importLink   = regexp.MustCompile(`\]\(\s*<?([^)\s>]*)`)
)

// FindImportRefs returns the names of the skills that upstream text mentions in
// the styles repositories use: `/name` and `name` in backticks, plugin:name and
// a link to name/SKILL.md. Names come in order of appearance, without repeats,
// and nothing is checked against any skill.
func FindImportRefs(src string) []string {
	type hit struct {
		pos  int
		name string
	}
	var hits []hit
	for _, m := range importSpan.FindAllStringSubmatchIndex(src, -1) {
		body := src[m[2]:m[3]]
		if rest, ok := strings.CutPrefix(body, "/"); ok {
			body, _, _ = strings.Cut(rest, " ")
		}
		if skills.ValidSkillName(body) {
			hits = append(hits, hit{m[0], body})
		}
	}
	for _, m := range importPrefix.FindAllStringSubmatchIndex(src, -1) {
		if strings.HasSuffix(src[:m[2]], "[[") {
			continue
		}
		if name := src[m[4]:m[5]]; skills.ValidSkillName(name) {
			hits = append(hits, hit{m[0], name})
		}
	}
	for _, m := range importLink.FindAllStringSubmatchIndex(src, -1) {
		target, _, _ := strings.Cut(src[m[2]:m[3]], "#")
		parts := strings.Split(target, "/")
		if n := len(parts); n >= 2 && parts[n-1] == "SKILL.md" && skills.ValidSkillName(parts[n-2]) {
			hits = append(hits, hit{m[0], parts[n-2]})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].pos < hits[j].pos })
	var out []string
	for _, h := range hits {
		if !slices.Contains(out, h.name) {
			out = append(out, h.name)
		}
	}
	return out
}
