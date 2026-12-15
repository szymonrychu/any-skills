package skillmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// fixtures reads every round trip fixture, by name without .md.
func fixtures(t testing.TB) map[string]string {
	t.Helper()
	paths, err := filepath.Glob("testdata/roundtrip/*.md")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no fixtures: %v", err)
	}
	out := map[string]string{}
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		out[strings.TrimSuffix(filepath.Base(p), ".md")] = string(b)
	}
	return out
}

func parse(t testing.TB, src string) Doc {
	t.Helper()
	d, err := Parse(src, "the-skill")
	if err != nil {
		t.Fatalf("Parse(%q): %v", src, err)
	}
	return d
}

func cards(d Doc) []*Node {
	var out []*Node
	walk(d.Root, 1, func(n *Node, _ int) { out = append(out, n) })
	return out
}

// outline renders a tree as "A(B(C),D)"; a root without a heading is "~title".
func outline(n *Node) string {
	s := n.Title
	if n.NoHeading {
		s = "~" + s
	}
	if len(n.Children) == 0 {
		return s
	}
	parts := make([]string, len(n.Children))
	for i, c := range n.Children {
		parts[i] = outline(c)
	}
	return s + "(" + strings.Join(parts, ",") + ")"
}

func TestRoundTrip(t *testing.T) {
	for name, src := range fixtures(t) {
		t.Run(name, func(t *testing.T) { checkRoundTrip(t, src) })
	}
}

// checkRoundTrip holds for every text: compile returns the source, no heading
// is swallowed, every source field is set and no body has surrounding blank
// lines.
func checkRoundTrip(t *testing.T, src string) {
	t.Helper()
	d := parse(t, src)
	if got := d.Compile(); got != src {
		t.Fatalf("compiled text differs\n got %q\nwant %q", got, src)
	}
	if n := d.Swallowed(); n != 0 {
		t.Errorf("Swallowed() = %d, want 0", n)
	}
	for _, n := range cards(d) {
		if n.Lead == nil || n.Tail == nil || (n.Heading == nil) != n.NoHeading {
			t.Errorf("card %q lacks a source field: %+v", n.Title, n)
			continue
		}
		if blank(*n.Lead+*n.Tail) != "" {
			t.Errorf("card %q: lead %q or tail %q holds text", n.Title, *n.Lead, *n.Tail)
		}
		if n.Body == "" {
			if *n.Tail != "" {
				t.Errorf("card %q: empty body with tail %q", n.Title, *n.Tail)
			}
			continue
		}
		ls := splitLines(n.Body)
		if blank(ls[0].text) == "" || blank(ls[len(ls)-1].text) == "" || ls[len(ls)-1].end != "" {
			t.Errorf("card %q: body %q has blank lines around it", n.Title, n.Body)
		}
	}
}

func blank(s string) string { return strings.Trim(s, " \t\r\n") }

func FuzzRoundTrip(f *testing.F) {
	for _, src := range fixtures(f) {
		f.Add(src)
	}
	f.Fuzz(func(t *testing.T, src string) {
		if _, err := Parse(src, "x"); err != nil {
			t.Skip()
		}
		checkRoundTrip(t, src)
	})
}

func TestParseRefusesWhatIsNotText(t *testing.T) {
	for _, src := range []string{"a\x00b", "a\xffb"} {
		if _, err := Parse(src, "x"); !errors.Is(err, skills.ErrInvalid) {
			t.Errorf("Parse(%q) = %v, want ErrInvalid", src, err)
		}
	}
}

func TestMarkers(t *testing.T) {
	for _, tc := range []struct {
		line string
		ok   bool
	}{
		{strings.Repeat(">", 256) + " x", true},
		{strings.Repeat(">", 257) + " x", false},
		{strings.Repeat("> ", 128) + "x", true},
		{strings.Repeat("> ", 128) + "> x", false},
		{strings.Repeat("1. ", 85) + "- x", true},
		{strings.Repeat("1. ", 85) + "-- x", false},
		{strings.Repeat("1) - + * ", 28) + "1)++x", true},
		{strings.Repeat("1) - + * ", 28) + "1)+++x", false},
		{strings.Repeat(" ", 1000) + "x", true},
		{strings.Repeat("1", 300) + " x", true},
	} {
		_, err := Parse("---\nname: a\n---\n\n# A\n\n"+tc.line+"\n", "x")
		if tc.ok != (err == nil) {
			t.Errorf("%.20q... (%d bytes): err = %v", tc.line, len(tc.line), err)
		}
		if err != nil && (!errors.Is(err, skills.ErrInvalid) || err.Error() != "line 7 starts with more than 256 characters of quote or list markers") {
			t.Errorf("err = %v", err)
		}
		if (CheckMarkers(tc.line) == nil) != tc.ok {
			t.Errorf("CheckMarkers disagrees with Parse on %.20q", tc.line)
		}
	}
}

// TestParseTime: the worst texts of the largest size Parse may get take
// seconds at most.
func TestParseTime(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	for _, line := range []string{strings.Repeat(">", 256), strings.Repeat("> ", 128), strings.Repeat("1. ", 85), strings.Repeat("- ", 128)} {
		src := strings.Repeat(line+"\n", skills.MaxMarkdown/(len(line)+1))
		start := time.Now()
		parse(t, src)
		if d := time.Since(start); d > 5*time.Second {
			t.Errorf("%.10q...: %v", line, d)
		}
	}
}

func TestTree(t *testing.T) {
	want := map[string]string{
		"lf":                             "Tidy desk(Papers,Cables)",
		"crlf":                           "Tidy desk(Papers)",
		"mixed-endings":                  "Tidy desk(Papers)",
		"cr-only":                        "Tidy desk(Papers)",
		"no-final-newline":               "Tidy desk(Papers)",
		"heading-at-end":                 "Tidy desk(Papers)",
		"blank-lines-at-end":             "Tidy desk",
		"bom":                            "Tidy desk",
		"bom-no-header":                  "Tidy desk(Papers)",
		"no-header":                      "Tidy desk",
		"blank-lines-first":              "Tidy desk",
		"header-only":                    "~the-skill",
		"header-only-no-newline":         "~the-skill",
		"header-never-closed":            "~the-skill(Tidy desk)",
		"header-spaces-after-dashes":     "Tidy desk",
		"empty":                          "~the-skill",
		"only-blank-lines":               "~the-skill",
		"text-before-heading":            "~the-skill(Tidy desk(Papers))",
		"link-definition-before-heading": "~the-skill(Tidy desk)",
		"two-level-1":                    "~the-skill(Papers,Cables)",
		"first-level-2":                  "Tidy desk(Papers)",
		"first-level-2-then-1":           "~the-skill(Papers,Cables)",
		"levels-1-3-2":                   "Tidy desk(Papers,Cables)",
		"levels-nested":                  "A(B(C(D(E(F)))),G)",
		"fence":                          "Tidy desk(Papers)",
		"fence-four-backticks":           "Tidy desk(Papers)",
		"fence-tilde":                    "Tidy desk(Papers)",
		"fence-unclosed":                 "Tidy desk(Papers)",
		"indented-code":                  "Tidy desk(Papers)",
		"body-starts-with-code":          "Tidy desk(Papers)",
		"html-comment":                   "Tidy desk(Papers)",
		"heading-in-list":                "Tidy desk(Papers)",
		"heading-in-quote":               "Tidy desk(Papers)",
		"setext":                         "Tidy desk(Lamps)",
		"setext-first":                   "~the-skill(Papers)",
		"no-space-after-hash":            "Tidy desk(Cables)",
		"closed-heading":                 "Tidy desk(Papers,Cables,C#,Learn C\\#)",
		"empty-heading":                  "Tidy desk(Papers)",
		"tabs-after-hash":                "Tidy desk(Papers)",
		"seven-hashes":                   "Tidy desk(Papers)",
		"heading-right-after-text":       "Tidy desk(Papers,Cables)",
		"trailing-spaces":                "Tidy desk(Papers)",
		"indented-heading":               "Tidy desk(Papers)",
		"non-ascii":                      "Porz\u0105dek \U0001F9F9(Kable\u2028i lampy)",
	}
	for name, src := range fixtures(t) {
		if got := outline(parse(t, src).Root); got != want[name] {
			t.Errorf("%s: tree %s, want %s", name, got, want[name])
		}
	}
}

func TestParts(t *testing.T) {
	d := parse(t, "\ufeff---\r\nname: a\r\n---\r\n\r\n# A #\r\n \r\n  one\r\n\r\ntwo \r\n\r\n## B\r\n\r\n")
	if want := "\ufeff---\r\nname: a\r\n---\r\n\r\n"; d.Header != want || d.EOL != "\r\n" {
		t.Errorf("header %q, eol %q", d.Header, d.EOL)
	}
	for i, want := range []struct{ title, heading, lead, body, tail string }{
		{"A", "# A #", "\r\n \r\n", "  one\r\n\r\ntwo ", "\r\n\r\n"},
		{"B", "## B", "\r\n\r\n", "", ""},
	} {
		n := cards(d)[i]
		if n.Title != want.title || *n.Heading != want.heading || *n.Lead != want.lead || n.Body != want.body || *n.Tail != want.tail {
			t.Errorf("card %d: title %q heading %q lead %q body %q tail %q", i, n.Title, *n.Heading, *n.Lead, n.Body, *n.Tail)
		}
	}
}

func TestEOLIsTheMoreFrequentOne(t *testing.T) {
	for src, want := range map[string]string{"": "\n", "a\r\nb\n": "\n", "a\r\nb\r\nc\n": "\r\n", "a\nb\nc\r\n": "\n", "a\rb\rc": "\n"} {
		if got := parse(t, src).EOL; got != want {
			t.Errorf("EOL of %q = %q, want %q", src, got, want)
		}
	}
}

func TestOneEditChangesOnePart(t *testing.T) {
	for name, src := range fixtures(t) {
		for i := range cards(parse(t, src)) {
			d := parse(t, src)
			n, start, stop := cards(d)[i], len(d.Header), 0
			for _, c := range cards(d)[:i] {
				start += size(c)
			}
			stop = start + size(n)
			if n.Heading != nil {
				start += len(*n.Heading)
			}
			if n.Body == "" {
				n.Lead = nil // what an edit does to a card without text (C4)
			} else {
				start += len(*n.Lead)
				stop -= len(*n.Tail)
			}
			n.Body = "new text"
			got := d.Compile()
			if !strings.HasPrefix(got, src[:start]) || !strings.HasSuffix(got, src[stop:]) {
				t.Errorf("%s, card %q: %q changed outside the body of %q", name, n.Title, got, src)
				continue
			}
			mid := got[start : len(got)-len(src[stop:])]
			if blank(mid) != "new text" {
				t.Errorf("%s, card %q: body is %q", name, n.Title, mid)
			}
		}
	}
}

func size(n *Node) int {
	s := len(*n.Lead) + len(n.Body) + len(*n.Tail)
	if n.Heading != nil {
		s += len(*n.Heading)
	}
	return s
}

func TestCompileGenerates(t *testing.T) {
	p := func(s string) *string { return &s }
	deep := &Node{Title: "7"}
	for _, title := range []string{"6", "5", "4", "3", "2", "1"} {
		deep = &Node{Title: title, Children: []*Node{deep}}
	}
	for _, tc := range []struct {
		name string
		doc  Doc
		want string
	}{
		{"all generated", Doc{EOL: "\n", Root: &Node{Title: "A", Body: "a", Children: []*Node{{Title: "B"}, {Title: "C", Body: "c"}}}},
			"# A\n\na\n\n## B\n\n## C\n\nc\n"},
		{"in the file's line ending", Doc{Header: "---\r\n---\r\n\r\n", EOL: "\r\n", Root: &Node{Title: "A", Body: "a", Children: []*Node{{Title: "B"}}}},
			"---\r\n---\r\n\r\n# A\r\n\r\na\r\n\r\n## B\r\n"},
		{"at most six levels", Doc{EOL: "\n", Root: deep},
			"# 1\n\n## 2\n\n### 3\n\n#### 4\n\n##### 5\n\n###### 6\n\n###### 7\n"},
		{"root without a heading", Doc{EOL: "\n", Root: &Node{NoHeading: true, Title: "x", Children: []*Node{{Title: "B", Body: "b"}}}},
			"# B\n\nb\n"}, // a root without a heading is level 0, as Parse reads it
		{"empty", Doc{EOL: "\n", Root: &Node{NoHeading: true, Title: "x"}}, ""},
		{"header without a final line ending", Doc{Header: "---\n---", EOL: "\n", Root: &Node{Title: "A"}}, "---\n---\n# A\n"},
		{"new card after a last line without an ending", Doc{EOL: "\n", Root: &Node{Title: "A", Body: "a", Heading: p("# A"), Lead: p("\n"), Tail: p(""), Children: []*Node{{Title: "B"}}}},
			"# A\na\n\n## B\n"},
		{"new card after a tight one", Doc{EOL: "\n", Root: &Node{Title: "A", Body: "a", Heading: p("# A"), Lead: p("\n"), Tail: p("\n"), Children: []*Node{{Title: "B"}, {Title: "C", Heading: p("## C"), Lead: p("\n"), Tail: p("")}}}},
			"# A\na\n\n## B\n\n## C\n"},
		{"no second blank line", Doc{EOL: "\n", Root: &Node{Title: "A", Body: "a", Heading: p("# A"), Lead: p("\n"), Tail: p("\n \t\n"), Children: []*Node{{Title: "B"}}}},
			"# A\na\n \t\n## B\n"},
		{"a bare carriage return is not joined with a new line ending", Doc{EOL: "\n", Root: &Node{Title: "A", Body: "a", Heading: p("# A"), Lead: p("\r"), Tail: p("\r"), Children: []*Node{{Title: "B"}}}},
			"# A\ra\r\r## B\n"},
	} {
		if got := tc.doc.Compile(); got != tc.want {
			t.Errorf("%s:\n got %q\nwant %q", tc.name, got, tc.want)
		}
	}
}

func TestSwallowed(t *testing.T) {
	src := "# A\n\na\n\n## B\n\nb\n\n## C\n\nc\n"
	for body, want := range map[string]int{
		"```\ncode\n```":     0,
		"```\ncode":          2,
		"<!-- open":          2,
		"<!-- closed -->":    0,
		"## a heading":       0,
		"- list\n\n  ```\nx": 0, // the next heading ends the list and the code in it
	} {
		d := parse(t, src)
		d.Root.Body = body
		if got := d.Swallowed(); got != want {
			t.Errorf("body %q: Swallowed() = %d, want %d", body, got, want)
		}
	}
}

// long is n different lines.
func long(n int, eol string) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "line %d%s", i, eol)
	}
	return b.String()
}

func TestMergeEOL(t *testing.T) {
	const stored = "a\r\nb\nc\r\n"
	for _, tc := range []struct{ name, stored, input, eol, want string }{
		{"same text in CRLF", stored, "a\r\nb\r\nc\r\n", "\r\n", stored},
		{"same text in LF", stored, "a\nb\nc\n", "\r\n", stored},
		{"same text in CR", stored, "a\rb\rc\r", "\n", stored},
		{"one line changed", stored, "a\nx\nc\n", "\n", "a\r\nx\nc\r\n"},
		{"one line changed, CRLF file", stored, "a\nx\nc\n", "\r\n", "a\r\nx\r\nc\r\n"},
		{"lines added around", stored, "0\na\nb\nc\n1", "\n", "0\na\r\nb\nc\r\n1"},
		{"line removed", stored, "a\nc\n", "\n", "a\r\nc\r\n"},
		{"no ending at the end", stored, "a\nb\nc", "\n", "a\r\nb\nc"},
		{"ending added at the end", "a\r\nb", "a\nb\n", "\n", "a\r\nb\n"},
		{"first text", "", "a\r\nb", "\n", "a\nb"},
		{"all gone", stored, "", "\n", ""},
		{"a new empty line after a bare CR stays a line", "a\rb", "a\n\nb", "\n", "a\r\rb"},
		{"the same line many times", strings.Repeat("x\r\nx\n", 300), strings.Repeat("x\nx\n", 300) + "y", "\n", strings.Repeat("x\r\nx\n", 300) + "y"},
		{"a long text changed at both ends", "0\n" + long(1000, "\r\n") + "9\n", "1\n" + long(1000, "\n") + "8\n", "\n", "1\n" + long(1000, "\r\n") + "8\n"},
		{"too long to compare", "0\n" + long(3000, "\r\n") + "9\n", "1\n" + long(3000, "\r") + "8\n", "\n", "1\n" + long(3000, "\n") + "8\n"},
	} {
		if got := MergeEOL(tc.stored, tc.input, tc.eol); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

// FuzzMergeEOL: the text is always the input's, and saving the stored text in
// any line ending gives the stored bytes.
func FuzzMergeEOL(f *testing.F) {
	f.Add("a\r\nb\nc\r\n", "a\nx\nc\n", true)
	f.Add("a\rb", "a\n\nb", false)
	f.Fuzz(func(t *testing.T, stored, input string, crlf bool) {
		eol := "\n"
		if crlf {
			eol = "\r\n"
		}
		if got := MergeEOL(stored, input, eol); inLF(got) != inLF(input) {
			t.Fatalf("text changed: %q became %q", input, got)
		}
		for _, end := range []string{"\n", "\r\n", "\r"} {
			if got := MergeEOL(stored, strings.ReplaceAll(inLF(stored), "\n", end), eol); got != stored {
				t.Fatalf("unedited text changed: %q became %q", stored, got)
			}
		}
	})
}

func inLF(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

func TestDigest(t *testing.T) {
	const src = "---\nname: a\ndescription: d\n---\n\n# A\n\ntext\n"
	files := []FileRef{{"a.txt", "11", false}, {"b.sh", "22", true}}
	want := parse(t, src).Digest(files)
	digest := func(old, new string, files ...FileRef) string {
		t.Helper()
		if !strings.Contains(src, old) {
			t.Fatalf("%q is not in the text", old)
		}
		return parse(t, strings.Replace(src, old, new, 1)).Digest(files)
	}
	for name, got := range map[string]string{
		"another name":           digest("name: a", "name: other", files...),
		"a name that is quoted":  digest("name: a", `name: "123"`, files...),
		"files in another order": digest("", "", files[1], files[0]),
	} {
		if got != want {
			t.Errorf("%s changed the digest", name)
		}
	}
	seen := map[string]string{want: "the original"}
	for name, got := range map[string]string{
		"body byte":   digest("text", "texT", files...),
		"header byte": digest("description: d", "description: e", files...),
		"line ending": digest("text\n", "text\r\n", files...),
		"file mode":   digest("", "", files[0], FileRef{"b.sh", "22", false}),
		"file path":   digest("", "", files[0], FileRef{"c.sh", "22", true}),
		"file hash":   digest("", "", files[0], FileRef{"b.sh", "23", true}),
		"no file":     digest("", "", files[0]),
	} {
		if other, ok := seen[got]; ok {
			t.Errorf("%s gives the digest of %s", name, other)
		}
		seen[got] = name
	}
	if len(want) != 64 {
		t.Errorf("digest %q is not a sha256", want)
	}
}
