package skillmd

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// tidy is a CRLF text with odd spacing: a closed top heading, extra spaces in
// heading lines, two blank lines here and there and one after the last card.
const (
	tidyHeader = "---\r\nname: tidy\r\n---\r\n\r\n"
	tidyRoot   = "#  Tidy desk  #\r\n\r\n\r\nStart here.\r\n\r\n\r\n"
	tidyPapers = "##   Papers\r\n\r\nSort them.\r\n\r\n\r\nFile them.\r\n\r\n"
	tidyOld    = "###  Old\r\n\r\nBin them.\r\n\r\n\r\n"
	tidyCables = "## Cables\r\n\r\nCoil them.\r\n"
	tidy       = tidyHeader + tidyRoot + tidyPapers + tidyOld + tidyCables
)

// card finds the card titled title.
func card(t testing.TB, d Doc, title string) *Node {
	t.Helper()
	for _, n := range cards(d) {
		if n.Title == title {
			return n
		}
	}
	t.Fatalf("no card %q in %s", title, outline(d.Root))
	return nil
}

func TestCardOperations(t *testing.T) {
	for _, tc := range []struct {
		name string
		op   func(t *testing.T, d *Doc) error
		tree string
		want string
	}{
		{"edit body", func(t *testing.T, d *Doc) error {
			return d.SetBody(card(t, *d, "Papers"), "Sort them.\n\nFile them by date.\n")
		}, "Tidy desk(Papers(Old),Cables)",
			tidyHeader + tidyRoot + "##   Papers\r\n\r\nSort them.\r\n\r\nFile them by date.\r\n\r\n" + tidyOld + tidyCables},
		{"rename", func(t *testing.T, d *Doc) error {
			return d.Rename(card(t, *d, "Papers"), " Paper stacks ")
		}, "Tidy desk(Paper stacks(Old),Cables)",
			tidyHeader + tidyRoot + "## Paper stacks\r\n\r\nSort them.\r\n\r\n\r\nFile them.\r\n\r\n" + tidyOld + tidyCables},
		{"move", func(t *testing.T, d *Doc) error {
			return d.Move(card(t, *d, "Cables"), card(t, *d, "Papers"), 0)
		}, "Tidy desk(Papers(Cables,Old))",
			tidyHeader + tidyRoot + tidyPapers + "### Cables\r\n\r\nCoil them.\r\n" + tidyOld},
		{"split", func(t *testing.T, d *Doc) error {
			_, err := d.Split(card(t, *d, "Papers"), 10, "Filing")
			return err
		}, "Tidy desk(Papers,Filing(Old),Cables)",
			tidyHeader + tidyRoot + "##   Papers\r\n\r\nSort them.\r\n\r\n\r\n## Filing\r\n\r\nFile them.\r\n\r\n" + tidyOld + tidyCables},
		{"join", func(t *testing.T, d *Doc) error {
			_, err := d.Join(card(t, *d, "Cables"))
			return err
		}, "Tidy desk(Papers(Old))",
			tidyHeader + tidyRoot + "##   Papers\r\n\r\nSort them.\r\n\r\n\r\nFile them.\r\n\r\nCables\r\n\r\nCoil them.\r\n\r\n" + tidyOld},
		{"explode", func(t *testing.T, d *Doc) error {
			c := card(t, *d, "Cables")
			if err := d.SetBody(c, "Coil them.\n\n#### Short\n\nTie them.\n\n#### Long\nLoop them."); err != nil {
				return err
			}
			before := d.Compile()
			if _, err := d.Explode(c); err != nil {
				return err
			}
			if got := d.Compile(); got != before {
				t.Errorf("explode changed the text:\n got %q\nwant %q", got, before)
			}
			return nil
		}, "Tidy desk(Papers(Old),Cables(Short,Long))",
			tidyHeader + tidyRoot + tidyPapers + tidyOld + "## Cables\r\n\r\nCoil them.\r\n\r\n#### Short\r\n\r\nTie them.\r\n\r\n#### Long\r\nLoop them.\r\n"},
		{"delete", func(t *testing.T, d *Doc) error {
			return d.Remove(card(t, *d, "Papers"))
		}, "Tidy desk(Cables)",
			tidyHeader + tidyRoot + tidyCables},
		{"add a tree", func(t *testing.T, d *Doc) error {
			return d.Add(d.Root, 1, &Node{Title: "Lamps", Children: []*Node{{Title: "Bulbs", Body: "\nWarm.\n\n"}}})
		}, "Tidy desk(Papers(Old),Lamps(Bulbs),Cables)",
			tidyHeader + tidyRoot + tidyPapers + tidyOld + "## Lamps\r\n\r\n### Bulbs\r\n\r\nWarm.\r\n\r\n" + tidyCables},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := parse(t, tidy)
			if err := tc.op(t, &d); err != nil {
				t.Fatal(err)
			}
			if got := outline(d.Root); got != tc.tree {
				t.Errorf("tree %s, want %s", got, tc.tree)
			}
			if got := d.Compile(); got != tc.want {
				t.Errorf("compiled text\n got %q\nwant %q", got, tc.want)
			}
		})
	}
}

func TestEditBodyOfEmptyCard(t *testing.T) {
	for _, tc := range []struct{ src, title, body, want string }{
		{"# A\r\n\r\ntext\r\n\r\n## B\r\n", "B", "new", "# A\r\n\r\ntext\r\n\r\n## B\r\n\r\nnew\r\n"},
		{"# A\r\n\r\ntext\r\n\r\n## B", "B", "new", "# A\r\n\r\ntext\r\n\r\n## B\r\n\r\nnew\r\n"},
		{"# A\n\n## B\n\nb\n", "A", "new", "# A\n\nnew\n\n## B\n\nb\n"},
		{"# A\n\ntext\n\n\n## B\n\nb\n", "A", "", "# A\n\n\n## B\n\nb\n"},
		{"# A\n\ntext\r\n", "A", "text\r\n", "# A\n\ntext\r\n"},
	} {
		d := parse(t, tc.src)
		if err := d.SetBody(card(t, d, tc.title), tc.body); err != nil {
			t.Fatal(err)
		}
		if got := d.Compile(); got != tc.want {
			t.Errorf("%q, %s gets %q:\n got %q\nwant %q", tc.src, tc.title, tc.body, got, tc.want)
		}
	}
}

func TestRenameRootWithoutHeading(t *testing.T) {
	d := parse(t, "---\nname: a\n---\n\nintro\n\n## B\n\nb\n")
	if err := d.Rename(d.Root, "the-skill"); err != nil { // the same title changes nothing
		t.Fatal(err)
	}
	if got := d.Compile(); got != "---\nname: a\n---\n\nintro\n\n## B\n\nb\n" {
		t.Errorf("same title changed the text: %q", got)
	}
	if err := d.Rename(d.Root, "Start"); err != nil {
		t.Fatal(err)
	}
	if got, want := d.Compile(), "---\nname: a\n---\n\n# Start\n\nintro\n\n## B\n\nb\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	// Under level 1 cards no heading fits above them: read back, they would
	// not be under the new one.
	d = parse(t, "intro\n\n# B\n\nb\n")
	if err := d.Rename(d.Root, "Start"); err == nil || err.Error() != nestText {
		t.Errorf("got %v, want the nesting refusal", err)
	}
}

// imploded returns the fixture's document with all its text in the root card,
// as if the cards had been typed into its body.
func imploded(t *testing.T, src string) (Doc, bool) {
	d := parse(t, src)
	if len(d.Root.Children) == 0 {
		return d, false
	}
	rest := src[len(d.Header):]
	if d.Root.Heading != nil {
		rest = rest[len(*d.Root.Heading):]
	}
	d.Root.setText(rest)
	d.Root.Children = nil
	return d, true
}

func TestExplodeKeepsBytes(t *testing.T) {
	tried := 0
	for name, src := range fixtures(t) {
		d, ok := imploded(t, src)
		if !ok {
			continue
		}
		tried++
		if got := d.Compile(); got != src {
			t.Fatalf("%s: the imploded text differs: %q", name, got)
		}
		if _, err := d.Explode(d.Root); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got := d.Compile(); got != src {
			t.Errorf("%s: explode changed the text\n got %q\nwant %q", name, got, src)
		}
		if got, want := outline(d.Root), outline(parse(t, src).Root); got != want {
			t.Errorf("%s: explode gives %s, an import %s", name, got, want)
		}
	}
	if tried < 20 {
		t.Errorf("only %d fixtures hold headings", tried)
	}
}

func TestExplodeGoesBeforeChildren(t *testing.T) {
	d := parse(t, tidy)
	papers := card(t, d, "Papers")
	if err := d.SetBody(papers, "Sort them.\n\n### New\n\nKeep them.\n\n#### Newer\n\nx"); err != nil {
		t.Fatal(err)
	}
	before := d.Compile()
	out, err := d.Explode(papers)
	if err != nil {
		t.Fatal(err)
	}
	if got := outline(d.Root); got != "Tidy desk(Papers(New(Newer),Old),Cables)" {
		t.Errorf("tree %s", got)
	}
	if len(out) != 2 || out[0].Title != "New" || out[1].Title != "Newer" {
		t.Errorf("returned %v", out)
	}
	if got := d.Compile(); got != before {
		t.Errorf("text changed: %q", got)
	}
}

func TestExplodeWithoutHeadingsIsRefused(t *testing.T) {
	d := parse(t, tidy)
	if _, err := d.Explode(card(t, d, "Papers")); !errors.Is(err, skills.ErrInvalid) {
		t.Errorf("got %v, want ErrInvalid", err)
	}
}

func TestMoveChangesOnlyTheBranch(t *testing.T) {
	const (
		head   = "# Root\n\nr\n\n## A\n\na\n\n"
		branch = "##  B  ##\n\nb\n\n\n###    Odd   ###\n\nodd\n\n"
		tail   = "## C\n\nc\n"
	)
	src := head + branch + tail
	for _, tc := range []struct {
		name, to string
		pos      int
		moved    string
	}{
		{"same depth", "Root", 2, "##  B  ##\n\nb\n\n\n###    Odd   ###\n\nodd\n\n"},
		{"one deeper", "A", 0, "###  B  ##\n\nb\n\n\n####    Odd   ###\n\nodd\n\n"},
	} {
		d := parse(t, src)
		if err := d.Move(card(t, d, "B"), card(t, d, tc.to), tc.pos); err != nil {
			t.Fatal(err)
		}
		got := d.Compile()
		want := head + tc.moved + tail
		if tc.pos == 2 {
			want = head + tail + tc.moved
		}
		if got != want {
			t.Errorf("%s:\n got %q\nwant %q", tc.name, got, want)
		}
	}
}

func TestMoveNestsAtMostSixLevels(t *testing.T) {
	const src = "# 1\n\n## 2\n\n### 3\n\n#### 4\n\n##### 5\n\n###### 6\n\n## X\n\n### Y\n"
	d := parse(t, src)
	if err := d.Move(card(t, d, "X"), card(t, d, "5"), 0); err == nil || err.Error() != sixText {
		t.Errorf("Y would be level 7: got %v", err)
	}
	if err := d.Move(card(t, d, "Y"), card(t, d, "5"), 0); err != nil {
		t.Fatal(err)
	}
	if got, want := d.Compile(), "# 1\n\n## 2\n\n### 3\n\n#### 4\n\n##### 5\n\n###### Y\n###### 6\n\n## X\n\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if err := d.Add(card(t, d, "6"), 0, &Node{Title: "7"}); err == nil || err.Error() != sixText {
		t.Errorf("a card under level 6: got %v", err)
	}
}

func TestHeaderBlockStaysClosed(t *testing.T) {
	// The first line is a rule, not a header, until a later --- line closes it.
	d := parse(t, "---\n# A\n\nsome text\n")
	before := d.Compile()
	if err := d.SetBody(card(t, d, "A"), "some text\n\n---"); err == nil || err.Error() != headerText {
		t.Errorf("got %v, want the header refusal", err)
	}
	if got := d.Compile(); got != before {
		t.Errorf("text changed: %q", got)
	}
}

func TestGeneratedLevelsNest(t *testing.T) {
	// A new card under a level 1 card whose children are level 3 is level 3,
	// not 2, before them; at the end it is level 2.
	d := parse(t, "# R\n\n### A\n\n### B\n")
	if err := d.Add(d.Root, 0, &Node{Title: "N"}); err != nil {
		t.Fatal(err)
	}
	if err := d.Add(d.Root, -1, &Node{Title: "E"}); err != nil {
		t.Fatal(err)
	}
	got := d.Compile()
	if want := "# R\n\n### N\n\n### A\n\n### B\n\n## E\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if back := outline(parse(t, got).Root); back != outline(d.Root) {
		t.Errorf("read back as %s, the tree is %s", back, outline(d.Root))
	}
	// A heading in a card's text above the card's own level would leave it.
	if err := d.SetBody(card(t, d, "A"), "a\n\n## out"); err == nil || err.Error() != nestText {
		t.Errorf("got %v, want the nesting refusal", err)
	}
}

func TestSplitInCharacters(t *testing.T) {
	const body = "a\u0105b\U0001F600c"
	d := parse(t, "# A\n\n## B\n\n"+body+"\n")
	b := card(t, d, "B")
	for _, offset := range []int{-1, 0, 5, 6} {
		if _, err := d.Split(b, offset, "C"); !errors.Is(err, skills.ErrInvalid) {
			t.Errorf("offset %d: got %v, want ErrInvalid", offset, err)
		}
	}
	spaces := parse(t, "# A\n\n## B\n\n   x\n")
	if _, err := spaces.Split(card(t, spaces, "B"), 2, "C"); !errors.Is(err, skills.ErrInvalid) {
		t.Errorf("a cut in the leading spaces: got %v, want ErrInvalid", err)
	}
	m, err := d.Split(b, 3, "C")
	if err != nil {
		t.Fatal(err)
	}
	if b.Body != "a\u0105b" || m.Body != "\U0001F600c" {
		t.Errorf("split into %q and %q", b.Body, m.Body)
	}
	if got, want := d.Compile(), "# A\n\n## B\n\na\u0105b\n\n## C\n\n\U0001F600c\n"; got != want || !utf8.ValidString(got) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestRefusalLeavesDocument(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(d *Doc)
		op    func(d *Doc) error
	}{
		{"body", nil, func(d *Doc) error { return d.SetBody(card(t, *d, "Papers"), "```\nunclosed") }},
		{"comment", nil, func(d *Doc) error { return d.SetBody(card(t, *d, "Old"), "<!-- open") }},
		{"add", nil, func(d *Doc) error {
			return d.Add(d.Root, 0, &Node{Title: "New", Body: "```\nx", Children: []*Node{{Title: "Kid"}}})
		}},
		{"join", func(d *Doc) {
			// Last, nothing follows it: its open fence swallows nothing.
			if err := d.SetBody(card(t, *d, "Cables"), "```\nopen"); err != nil {
				t.Fatal(err)
			}
		}, func(d *Doc) error {
			_, err := d.Join(card(t, *d, "Cables")) // now Old follows
			return err
		}},
		{"move", nil, func(d *Doc) error {
			if err := d.SetBody(card(t, *d, "Cables"), "```\nopen at the end"); err != nil {
				t.Fatal(err)
			}
			return d.Move(card(t, *d, "Cables"), d.Root, 0)
		}},
	} {
		d := parse(t, tidy)
		if tc.setup != nil {
			tc.setup(&d)
		}
		before, state := d.Compile(), snapshot(d)
		err := tc.op(&d)
		if tc.name == "move" { // the body edit before the move was fine
			before, state = d.Compile(), snapshot(d)
		}
		checkRefused(t, tc.name, err, d, before, state)
	}
}

func checkRefused(t *testing.T, name string, err error, d Doc, before string, state map[*Node]fields) {
	t.Helper()
	if err == nil || err.Error() != swallowText || !errors.Is(err, skills.ErrInvalid) {
		t.Errorf("%s: got %v, want the swallow refusal", name, err)
	}
	if got := d.Compile(); got != before {
		t.Errorf("%s: text changed to %q", name, got)
	}
	if diff := changed(state, snapshot(d)); len(diff) > 0 || len(state) != len(snapshot(d)) {
		t.Errorf("%s: cards changed", name)
	}
}

func TestRefusals(t *testing.T) {
	d := parse(t, tidy)
	papers, old := card(t, d, "Papers"), card(t, d, "Old")
	stranger := &Node{Title: "x"}
	for name, err := range map[string]error{
		"move the root":       d.Move(d.Root, papers, 0),
		"move under itself":   d.Move(papers, papers, 0),
		"move under a child":  d.Move(papers, old, 0),
		"move under stranger": d.Move(papers, stranger, 0),
		"remove the root":     d.Remove(d.Root),
		"remove a stranger":   d.Remove(stranger),
		"add twice":           d.Add(d.Root, 0, old),
		"add under stranger":  d.Add(stranger, 0, &Node{Title: "y"}),
		"body of a stranger":  d.SetBody(stranger, "x"),
		"join the root":       second(d.Join(d.Root)),
		"join a first child":  second(d.Join(old)),
		"split the root":      second(d.Split(d.Root, 2, "x")),
		"explode a stranger":  second(d.Explode(stranger)),
	} {
		if !errors.Is(err, skills.ErrInvalid) {
			t.Errorf("%s: got %v, want ErrInvalid", name, err)
		}
	}
	if got := d.Compile(); got != tidy {
		t.Errorf("refusals changed the text: %q", got)
	}
}

// TestCardTextMarkers: text that goes into a card without Parse is held to
// MaxMarkers before goldmark reads it.
func TestCardTextMarkers(t *testing.T) {
	deep := strings.Repeat("> ", 129) + "x"
	const text = " starts with more than 256 characters of quote or list markers"
	for _, tc := range []struct {
		name string
		op   func(d *Doc) error
	}{
		{"update", func(d *Doc) error { return d.SetBody(card(t, *d, "Papers"), "ok\n"+deep) }},
		{"add", func(d *Doc) error { return d.Add(d.Root, 0, &Node{Title: "New", Body: "ok\n" + deep}) }},
		{"tree add", func(d *Doc) error {
			return d.Add(d.Root, 0, &Node{Title: "New", Children: []*Node{{Title: "Kid", Body: "ok\r\n" + deep}}})
		}},
		{"split", func(d *Doc) error {
			if err := d.SetBody(card(t, *d, "Papers"), "ok "+deep); err != nil {
				t.Fatal(err)
			}
			_, err := d.Split(card(t, *d, "Papers"), 3, "x") // the cut starts a line with the markers
			return err
		}},
		{"explode", func(d *Doc) error {
			card(t, *d, "Cables").Body = "## ok\n" + deep
			_, err := d.Explode(card(t, *d, "Cables"))
			return err
		}},
	} {
		d := parse(t, tidy)
		before := d.Compile()
		err := tc.op(&d)
		if tc.name == "split" {
			before = strings.Replace(before, "Sort them.\r\n\r\n\r\nFile them.", "ok "+deep, 1)
		}
		if !errors.Is(err, skills.ErrInvalid) || !strings.HasSuffix(err.Error(), text) {
			t.Errorf("%s: got %v", tc.name, err)
		}
		if tc.name != "explode" && d.Compile() != before {
			t.Errorf("%s: the text changed", tc.name)
		}
	}
}

func TestTitleRule(t *testing.T) {
	long := strings.Repeat("\u0105", 200)
	for _, title := range []string{"", "  ", "#", "###", "x #", "x\t##", "x\n# injected", "x\r# injected", "x\u0085y", "x\u2028y", "x\u2029y", long + "a"} {
		d := parse(t, tidy)
		papers := card(t, d, "Papers")
		for name, err := range map[string]error{
			"rename":   d.Rename(papers, title),
			"split":    second(d.Split(papers, 3, title)),
			"add":      d.Add(d.Root, 0, &Node{Title: title}),
			"tree add": d.Add(d.Root, 0, &Node{Title: "ok", Children: []*Node{{Title: title}}}),
		} {
			if err == nil || err.Error() != titleText || !errors.Is(err, skills.ErrInvalid) {
				t.Errorf("%s %q: got %v", name, title, err)
			}
		}
		if got := d.Compile(); got != tidy {
			t.Errorf("%q changed the text: %q", title, got)
		}
	}
	d := parse(t, tidy)
	papers := card(t, d, "Papers")
	for _, title := range []string{long, "C#", "x#", "Learn C\\#", "# x"} {
		if err := d.Rename(papers, title); err != nil {
			t.Errorf("%q: %v", title, err)
		}
	}
}

// TestJoinWritesTitleAsParagraph: a joined title is plain text when read
// back, escaped with a backslash where it would start something else.
func TestJoinWritesTitleAsParagraph(t *testing.T) {
	for title, want := range map[string]string{
		"Plain":     "Plain",
		"## 0":      `\## 0`,
		"- item":    `\- item`,
		"+ item":    `\+ item`,
		"* item":    `\* item`,
		"12. item":  `12\. item`,
		"3) item":   `3\) item`,
		"> quote":   `\> quote`,
		"***":       `\***`,
		"---":       `\---`,
		"===":       "===",
		"```":       "\\```",
		"~~~ go":    `\~~~ go`,
		"<div>":     `\<div>`,
		"<!-- x":    `\<!-- x`,
		"[a]: /b":   `\[a]: /b`,
		"C#":        "C#",
		"1.5 times": "1.5 times",
	} {
		d := parse(t, "# R\n\n## A\n\na\n\n## B\n\nb\n")
		b := card(t, d, "B")
		b.Title = title // as Parse may give it
		if _, err := d.Join(b); err != nil {
			t.Errorf("%q: %v", title, err)
			continue
		}
		if got := card(t, d, "A").Body; got != "a\n\n"+want+"\n\nb" {
			t.Errorf("%q joined as %q", title, got)
		}
		back := parse(t, d.Compile())
		if got := outline(back.Root); got != "R(A)" {
			t.Errorf("%q reads back as %s", title, got)
		}
	}
	d := parse(t, "# 0\n# ## 0")
	if _, err := d.Join(d.Root.Children[1]); err != nil {
		t.Fatal(err)
	}
	if got, want := d.Compile(), "# 0\n\n\\## 0"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestParseEmptyTitle documents a quirk of Parse: a heading whose text is only
// a form feed is a card titled "". Join leaves such a title out.
func TestParseEmptyTitle(t *testing.T) {
	d := parse(t, "# A\n\na\n\n## \f\n\nb\n")
	if got := outline(d.Root); got != "A()" {
		t.Fatalf("tree %s", got)
	}
	if _, err := d.Join(d.Root.Children[0]); err == nil {
		t.Fatal("joined a first child")
	}
	if err := d.Add(d.Root, 0, &Node{Title: "Z", Body: "z"}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Join(d.Root.Children[1]); err != nil {
		t.Fatal(err)
	}
	if got, want := d.Compile(), "# A\n\na\n\n## Z\n\nz\n\nb\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func second[T any](_ T, err error) error { return err }

func TestInverses(t *testing.T) {
	t.Run("move and move back", func(t *testing.T) {
		d := parse(t, tidy)
		for _, tc := range []struct {
			card, under string
			back        int
		}{{"Papers", "Cables", 0}, {"Cables", "Old", 1}, {"Old", "Root", 0}} {
			c, under := card(t, d, tc.card), d.Root
			if tc.under != "Root" {
				under = card(t, d, tc.under)
			}
			from, i := placeOf(d, c)
			if err := d.Move(c, under, 0); err != nil {
				t.Fatal(err)
			}
			if err := d.Move(c, from, i); err != nil {
				t.Fatal(err)
			}
			if got := d.Compile(); got != tidy {
				t.Errorf("%s: got %q", tc.card, got)
			}
		}
	})
	t.Run("split and join", func(t *testing.T) {
		d := parse(t, tidy)
		papers := card(t, d, "Papers")
		m, err := d.Split(papers, 10, "Filing")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := d.Join(m); err != nil {
			t.Fatal(err)
		}
		// Only the title, now a paragraph, is new: the blank lines at the cut
		// and everything around it are the original bytes.
		want := strings.Replace(tidy, "Sort them.\r\n\r\n\r\nFile", "Sort them.\r\n\r\n\r\nFiling\r\n\r\nFile", 1)
		if got := d.Compile(); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})
	t.Run("delete and add back", func(t *testing.T) {
		d := parse(t, tidy)
		papers := card(t, d, "Papers")
		if err := d.Remove(papers); err != nil {
			t.Fatal(err)
		}
		if err := d.Add(d.Root, 0, papers); err != nil {
			t.Fatal(err)
		}
		if got := d.Compile(); got != tidy {
			t.Errorf("got %q", got)
		}
	})
}

// fields is what a card stores, without its children.
type fields struct {
	title, body, heading, lead, tail string
	hasHeading, hasLead, hasTail     bool
	noHeading                        bool
}

func fieldsOf(n *Node) fields {
	f := fields{title: n.Title, body: n.Body, noHeading: n.NoHeading}
	f.heading, f.hasHeading = val(n.Heading)
	f.lead, f.hasLead = val(n.Lead)
	f.tail, f.hasTail = val(n.Tail)
	return f
}

func val(s *string) (string, bool) {
	if s == nil {
		return "", false
	}
	return *s, true
}

func snapshot(d Doc) map[*Node]fields {
	out := map[*Node]fields{}
	walk(d.Root, 1, func(n *Node, _ int) { out[n] = fieldsOf(n) })
	return out
}

// changed lists the cards of both snapshots whose fields differ.
func changed(before, after map[*Node]fields) []*Node {
	var out []*Node
	for n, f := range after {
		if g, ok := before[n]; ok && g != f {
			out = append(out, n)
		}
	}
	return out
}

func branchOf(n *Node) []*Node {
	var out []*Node
	walk(n, 0, func(c *Node, _ int) { out = append(out, c) })
	return out
}

func placeOf(d Doc, n *Node) (*Node, int) {
	parent, i, _, _ := d.locate(n)
	return parent, i
}

// script hands out the bytes that steer a run of operations.
type script struct {
	b []byte
	i int
}

func (s *script) more() bool { return s.i < len(s.b) }

func (s *script) next() int {
	if !s.more() {
		return 0
	}
	s.i++
	return int(s.b[s.i-1])
}

var (
	opBodies = []string{
		"", "new text", "line one\nline two\r\n", "```\nopen fence", "<!-- open", "x\n\n## inner\n\ntext\n\n### deeper\nmore",
		"- item\n\n  ```\ncode", "  \n\nspaced\n\n", "# top in body", "a\rb\r\nc", "~~~\nclosed\n~~~", "    # indented code",
	}
	opTitles = []string{"New", "  Spaced  ", "```", "C#", "x ##", "Porz\u0105dek \U0001F9F9", "<!--", "x\n# injected", " ", "a\u2028# b", "## h", "- li", "1. n", "> q", "---", "[a]: /b"}
)

// checkOps runs the operations the script names on src and checks, after
// every one: a refused operation changes nothing; an accepted one changes only
// the cards it names, removes and adds only the ones it should and swallows no
// heading; an operation and its inverse give the text back. At the end every
// card that no operation touched is written with exactly its source bytes.
func checkOps(t *testing.T, src string, s *script) {
	t.Helper()
	d, err := Parse(src, "x")
	if err != nil {
		t.Skip()
	}
	original := snapshot(d)
	touched := map[*Node]bool{}
	for step := 0; step < 24 && s.more(); step++ {
		all := cards(d)
		n := all[s.next()%len(all)]
		text, before := d.Compile(), snapshot(d)
		allowed := map[*Node]bool{n: true}
		var added, removed []*Node
		var err error
		op := s.next() % 8
		switch op {
		case 0:
			err = d.SetBody(n, opBodies[s.next()%len(opBodies)])
		case 1:
			err = d.Rename(n, opTitles[s.next()%len(opTitles)])
		case 2:
			to, pos := all[s.next()%len(all)], s.next()%4-1
			from, i := placeOf(d, n)
			for _, c := range branchOf(n) {
				allowed[c] = true
			}
			_, _, depth, _ := d.locate(n)
			old := levels(d.Root)[n]
			if err = d.Move(n, to, pos); err == nil && s.next()%2 == 0 {
				_, _, now, _ := d.locate(n)
				// A level that had to be moved into the place does not come back.
				exact := n.Heading == nil || levels(d.Root)[n] == old+now-depth
				err := d.Move(n, from, i)
				if exact && err != nil {
					t.Fatalf("step %d: moving back: %v", step, err)
				}
				if got := d.Compile(); exact && (got != text || len(changed(before, snapshot(d))) > 0) {
					t.Fatalf("step %d: move and move back\n got %q\nwant %q", step, got, text)
				}
				if err != nil {
					checkUnchanged(t, step, err, d, snapshot(d))
				}
			}
		case 3:
			body, oldTail := n.Body, before[n].tail
			var m *Node
			if m, err = d.Split(n, s.next()%(utf8.RuneCountInString(n.Body)+2), opTitles[s.next()%len(opTitles)]); err != nil {
				break
			}
			first, gap, rest := n.Body, "", m.Body
			if n.Tail != nil {
				gap = *n.Tail
			}
			if first+gap+rest != body || val2(m.Tail) != oldTail {
				t.Fatalf("step %d: split %q into %q, %q, %q", step, body, first, gap, rest)
			}
			added = []*Node{m}
			if s.next()%2 == 0 {
				split := snapshot(d)
				p, err := d.Join(m)
				if err != nil {
					checkUnchanged(t, step, err, d, split)
					break
				}
				added = nil
				if p != n || len(n.Children) != len(m.Children) {
					t.Fatalf("step %d: joined into %q", step, p.Title)
				}
				f, g := fieldsOf(n), before[n]
				mid := strings.TrimPrefix(strings.TrimSuffix(n.Body, rest), first)
				if !joinedTitle(strings.TrimSpace(mid), m.Title) || len(mid) != len(n.Body)-len(first)-len(rest) || f.heading != g.heading || f.lead != g.lead || f.tail != g.tail {
					t.Fatalf("step %d: split and join of %q gave %q", step, body, n.Body)
				}
			}
		case 4:
			parent, i := placeOf(d, n)
			var prev string
			if parent != nil && i > 0 {
				prev = parent.Children[i-1].Body
			}
			title, body := n.Title, n.Body
			var p *Node
			if p, err = d.Join(n); err == nil {
				allowed = map[*Node]bool{p: true}
				removed = []*Node{n}
				mid := p.Body[len(prev) : len(p.Body)-len(body)]
				if !strings.HasPrefix(p.Body, prev) || !strings.HasSuffix(p.Body, body) || !joinedTitle(strings.TrimSpace(mid), title) {
					t.Fatalf("step %d: joined %q as %q", step, title, p.Body)
				}
			}
		case 5:
			if added, err = d.Explode(n); err == nil && d.Compile() != text {
				t.Fatalf("step %d: explode changed the text to %q", step, d.Compile())
			}
		case 6:
			from, i := placeOf(d, n)
			if err = d.Remove(n); err != nil {
				break
			}
			removed = branchOf(n)
			if s.next()%2 == 0 {
				// Add treats a card without source fields as new text and
				// normalizes it; only that can differ.
				normalized := false
				for _, c := range removed {
					fresh := c.Heading == nil && c.Lead == nil && c.Tail == nil
					normalized = normalized || fresh && (MergeEOL("", trimBlank(c.Body), d.EOL) != c.Body || strings.TrimSpace(c.Title) != c.Title)
				}
				if err := d.Add(from, i, n); err != nil {
					t.Fatalf("step %d: adding back: %v", step, err)
				}
				if got := d.Compile(); !normalized && (got != text || len(changed(before, snapshot(d))) > 0) {
					t.Fatalf("step %d: delete and add back\n got %q\nwant %q", step, got, text)
				}
				removed = nil
			}
		case 7:
			c := &Node{Title: opTitles[s.next()%len(opTitles)], Body: opBodies[s.next()%len(opBodies)]}
			if s.next()%2 == 0 {
				c.Children = []*Node{{Title: opTitles[s.next()%len(opTitles)], Body: opBodies[s.next()%len(opBodies)]}}
			}
			if err = d.Add(n, s.next()%4-1, c); err == nil {
				added = branchOf(c)
			}
		}
		if err != nil {
			checkUnchanged(t, step, err, d, before)
			if d.Compile() != text {
				t.Fatalf("step %d: refused op %d changed the text", step, op)
			}
			continue
		}
		after := snapshot(d)
		for _, c := range changed(before, after) {
			if !allowed[c] {
				t.Fatalf("step %d: op %d changed card %q, which it does not name", step, op, c.Title)
			}
			touched[c] = true
		}
		for c := range before {
			if _, ok := after[c]; !ok && !slices.Contains(removed, c) {
				t.Fatalf("step %d: op %d removed card %q", step, op, c.Title)
			}
		}
		for _, c := range removed {
			if _, ok := after[c]; ok {
				t.Fatalf("step %d: op %d left card %q", step, op, c.Title)
			}
		}
		for c := range after {
			if _, ok := before[c]; !ok && !slices.Contains(added, c) {
				t.Fatalf("step %d: op %d added card %q", step, op, c.Title)
			}
		}
		if n := d.Swallowed(); n != 0 {
			t.Fatalf("step %d: op %d swallowed %d headings: %q", step, op, n, d.Compile())
		}
		checkReparse(t, step, d)
	}
	checkUntouched(t, d, func(n *Node) bool {
		f, ok := original[n]
		return ok && !touched[n] && f == fieldsOf(n)
	})
}

// checkReparse: an import of the compiled text gives the tree back, nested as
// it is, with the headings written inside card text as cards before the
// card's children (what Explode makes of them). The one difference allowed: a
// root without a heading that has no text before a single card is read with
// that card as the root.
func checkReparse(t *testing.T, step int, d Doc) {
	t.Helper()
	out := d.Compile()
	back, err := Parse(out, "x")
	if err != nil {
		t.Fatalf("step %d: %q does not parse: %v", step, out, err)
	}
	want, got := shapeOf(d.Root, true), shapeOf(back.Root, false)
	switch {
	case d.Root.NoHeading == back.Root.NoHeading:
	case d.Root.NoHeading && startsWithHeading(d.Root.Body) && want == "("+got+")":
		want = got
	default:
		want += fmt.Sprintf(" (root with heading: %v)", !d.Root.NoHeading)
	}
	if got != want {
		t.Fatalf("step %d: %q reads back as %s, the tree is %s", step, out, got, want)
	}
}

// startsWithHeading: the text is empty or a heading comes first.
func startsWithHeading(text string) bool {
	hs := headings(text)
	return text == "" || len(hs) > 0 && hs[0].start == 0
}

// shapeOf renders the nesting of n as parentheses; with text, the headings in
// card text count as cards before the children.
func shapeOf(n *Node, text bool) string {
	var b strings.Builder
	b.WriteString("(")
	if text {
		type sub struct {
			level int
			kids  []*sub
		}
		var render func(x *sub)
		render = func(x *sub) {
			b.WriteString("(")
			for _, k := range x.kids {
				render(k)
			}
			b.WriteString(")")
		}
		top := &sub{}
		path := []*sub{top}
		for _, h := range headings(n.Body) {
			for len(path) > 1 && path[len(path)-1].level >= h.level {
				path = path[:len(path)-1]
			}
			x := &sub{level: h.level}
			path[len(path)-1].kids = append(path[len(path)-1].kids, x)
			path = append(path, x)
		}
		for _, k := range top.kids {
			render(k)
		}
	}
	for _, c := range n.Children {
		b.WriteString(shapeOf(c, text))
	}
	b.WriteString(")")
	return b.String()
}

// joinedTitle: the title as Join wrote it is one plain paragraph line, the
// title itself or with one backslash escape.
func joinedTitle(written, title string) bool {
	if title == "" {
		return written == ""
	}
	return isParagraph(written) && (written == title || strings.Replace(written, `\`, "", 1) == title)
}

func val2(s *string) string {
	v, _ := val(s)
	return v
}

func checkUnchanged(t *testing.T, step int, err error, d Doc, before map[*Node]fields) {
	t.Helper()
	if !errors.Is(err, skills.ErrInvalid) {
		t.Fatalf("step %d: refusal %v is not ErrInvalid", step, err)
	}
	after := snapshot(d)
	if len(after) != len(before) || len(changed(before, after)) > 0 {
		t.Fatalf("step %d: refusal %v changed cards", step, err)
	}
}

// checkUntouched checks that every untouched card is written with exactly its
// source bytes at its place; between two such cards there is nothing, or the
// one line ending that a last line without one needs.
func checkUntouched(t *testing.T, d Doc, untouched func(*Node) bool) {
	t.Helper()
	out, starts := d.compile()
	end, k := -1, 0 // end of the last untouched card's bytes
	for _, c := range cards(d) {
		start := len(d.Header)
		if !c.NoHeading {
			start, k = starts[k], k+1
		}
		if !untouched(c) || c.Lead == nil || c.Tail == nil || (c.Heading == nil) != c.NoHeading {
			end = -1
			continue
		}
		seg := val2(c.Heading) + *c.Lead + c.Body + *c.Tail
		if !strings.HasPrefix(out[start:], seg) {
			t.Fatalf("card %q: %q is not at byte %d of %q", c.Title, seg, start, out)
		}
		if end > start {
			t.Fatalf("card %q overlaps the card before it", c.Title)
		}
		if glue := out[max(end, 0):start]; end >= 0 && glue != "" && glue != d.EOL {
			t.Fatalf("card %q: %q before it", c.Title, glue)
		}
		end = start + len(seg)
	}
}

// FuzzCardOps: random texts and runs of operations keep every byte nobody
// edited (owner decision 98). New cases go to testdata/fuzz/FuzzCardOps.
func FuzzCardOps(f *testing.F) {
	scripts := [][]byte{
		{1, 0, 1, 2, 1, 2, 5, 0, 0, 2, 7, 0, 3, 3, 4, 3, 0},
		{2, 3, 9, 0, 1, 4, 3, 2, 0, 1, 2, 7, 2, 1, 2},
		{0, 5, 3, 2, 1, 6, 0, 1, 7, 6, 2, 0, 1, 2, 1, 3, 0},
		{3, 2, 2, 1, 0, 2, 3, 6, 1, 0, 1, 7, 0, 2, 1, 0, 5},
	}
	for _, src := range fixtures(f) {
		for _, sc := range scripts {
			f.Add(src, sc)
		}
	}
	f.Add(tidy, []byte{1, 2, 3, 2, 0, 2, 3, 11, 0, 0, 3, 3, 4, 0, 1, 5, 2, 1})
	f.Fuzz(func(t *testing.T, src string, sc []byte) {
		checkOps(t, src, &script{b: sc})
	})
}
