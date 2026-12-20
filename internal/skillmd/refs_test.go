package skillmd

import (
	"errors"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/szymonrychu/any-skills/internal/skills"
)

func refSlice(t *testing.T, text string) []Ref {
	t.Helper()
	refs, err := FindRefs(text)
	if err != nil {
		t.Fatalf("FindRefs(%q): %v", text, err)
	}
	return refs
}

func TestFindRefs(t *testing.T) {
	found := []struct {
		name, text string
		names      []string
	}{
		{"text", "see [[skill:git-workflow]] now", []string{"git-workflow"}},
		{"list", "- one\n- see [[skill:a]]\n- two", []string{"a"}},
		{"ordered list", "1. [[skill:a]]\n2. [[skill:b]]", []string{"a", "b"}},
		{"table cell", "| a | b |\n|---|---|\n| [[skill:x]] | y |", []string{"x"}},
		{"heading", "# Use [[skill:a]]\n", []string{"a"}},
		{"emphasis", "this is *very [[skill:a]] good* and **[[skill:b]]**", []string{"a", "b"}},
		{"link text", "[go to [[skill:a]]](https://example.com/x)", []string{"a"}},
		{"twice in one line", "[[skill:a]] and [[skill:b]] and [[skill:a]]", []string{"a", "b", "a"}},
		{"quote", "> use [[skill:q]]", []string{"q"}},
		{"digits and hyphens", "[[skill:a1-b2-c3]]", []string{"a1-b2-c3"}},
	}
	for _, c := range found {
		t.Run("found "+c.name, func(t *testing.T) {
			refs := refSlice(t, c.text)
			var got []string
			for _, r := range refs {
				got = append(got, r.Name)
				if r.ID != 0 {
					t.Errorf("ID = %d for a name reference", r.ID)
				}
				if got := c.text[r.Start:r.Stop]; got != "[[skill:"+r.Name+"]]" {
					t.Errorf("offsets cover %q", got)
				}
			}
			if strings.Join(got, ",") != strings.Join(c.names, ",") {
				t.Errorf("names = %v, want %v", got, c.names)
			}
		})
	}

	none := []struct{ name, text string }{
		{"inline code", "use `[[skill:a]]` here"},
		{"double backtick code", "use ``[[skill:a]]`` here"},
		{"fenced backticks", "text\n\n```\n[[skill:a]]\n```\n"},
		{"fenced four backticks", "````\n```\n[[skill:a]]\n```\n````\n"},
		{"fenced tildes", "~~~\n[[skill:a]]\n~~~\n"},
		{"fenced with info", "```md\n[[skill:a]]\n```\n"},
		{"indented code", "text\n\n    [[skill:a]]\n\nmore"},
		{"html block", "<div>\n[[skill:a]]\n</div>\n"},
		{"inline html attribute", "<a title=\"[[skill:a]]\">x</a>"},
		{"autolink", "<https://example.com/[[skill:a]]>"},
		{"escaped", "\\[[skill:a]]"},
		{"plain slash name", "run /grill-me or skill:a"},
		{"other prefix", "[[other:x]]"},
		{"unclosed", "[[skill:x and more"},
		{"single bracket", "[skill:x]"},
	}
	for _, c := range none {
		t.Run("not found "+c.name, func(t *testing.T) {
			if refs := refSlice(t, c.text); len(refs) != 0 {
				t.Errorf("found %+v in %q", refs, c.text)
			}
		})
	}
}

func TestFindRefsOffsets(t *testing.T) {
	cases := []struct{ name, text string }{
		{"polish letter", "za\u017C\u00F3\u0142\u0107 \u0105 [[skill:a]] i [[skill:b]]"},
		{"emoji", "\U0001F600\U0001F680 [[skill:a]] \U0001F468\u200D\U0001F469 [[skill:b]]"},
		{"crlf", "first line\r\n\r\nsecond [[skill:a]] line\r\n- item [[skill:b]]\r\n"},
		{"crlf polish emoji", "za\u017C\u00F3\u0142\u0107\r\n\r\n\U0001F600 [[skill:a]]\r\n\r\n> \u0105 [[skill:b]]\r\n"},
		{"after code block crlf", "```\r\n[[skill:no]]\r\n```\r\n\r\n[[skill:a]]\r\n- [[skill:b]]"},
		{"in list item indented", "- item\n\n  more [[skill:a]]\n  next [[skill:b]]"},
		{"in quote crlf", "> a\r\n> [[skill:a]] \u0105\r\n> [[skill:b]]\r\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			refs := refSlice(t, c.text)
			want := []string{"a", "b"}
			if len(refs) != 2 {
				t.Fatalf("refs = %+v", refs)
			}
			for i, r := range refs {
				if r.Name != want[i] {
					t.Errorf("ref %d name = %q", i, r.Name)
				}
				if got := c.text[r.Start:r.Stop]; got != "[[skill:"+want[i]+"]]" {
					t.Errorf("ref %d offsets cover %q", i, got)
				}
			}
		})
	}
}

func TestFindRefsStoredForm(t *testing.T) {
	text := "see [[skill:@12]] and [[skill:a]] and [[skill:@3]]"
	refs := refSlice(t, text)
	if len(refs) != 3 || refs[0].ID != 12 || refs[0].Name != "" || refs[1].Name != "a" || refs[2].ID != 3 {
		t.Fatalf("refs = %+v", refs)
	}
	if text[refs[0].Start:refs[0].Stop] != "[[skill:@12]]" {
		t.Errorf("offsets cover %q", text[refs[0].Start:refs[0].Stop])
	}
}

func TestReplaceRefs(t *testing.T) {
	text := "a [[skill:x]] b `[[skill:no]]` c [[skill:@7]]\r\n"
	got, err := ReplaceRefs(text, func(r Ref) string {
		if r.ID != 0 {
			return "`seven`"
		}
		return "`" + r.Name + "`"
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := "a `x` b `[[skill:no]]` c `seven`\r\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	same, err := ReplaceRefs("no refs here", func(Ref) string { return "X" })
	if err != nil || same != "no refs here" {
		t.Errorf("same = %q, %v", same, err)
	}
	if _, err := ReplaceRefs("[[skill:A b]]", func(Ref) string { return "" }); !errors.Is(err, skills.ErrInvalid) {
		t.Errorf("err = %v", err)
	}
}

func TestRefsRefuseInvalidName(t *testing.T) {
	for _, text := range []string{"[[skill:A b]]", "[[skill:]]", "x [[skill:Upper]] y", "[[skill:a--b]]", "[[skill:-a]]", "[[skill:@x]]"} {
		_, err := FindRefs(text)
		if !errors.Is(err, skills.ErrInvalid) {
			t.Errorf("FindRefs(%q) err = %v, want ErrInvalid", text, err)
		}
	}
	_, err := FindRefs("[[skill:A b]]")
	want := `invalid input: "[[skill:A b]]" is not a skill name: use lowercase letters, digits and single hyphens`
	if err == nil || err.Error() != want {
		t.Errorf("err = %v, want %q", err, want)
	}

	// Written by a person, the stored form is not a name either.
	_, err = FindUserRefs("[[skill:@12]]")
	if !errors.Is(err, skills.ErrInvalid) || !strings.Contains(err.Error(), `"[[skill:@12]]" is not a skill name: use lowercase letters, digits and single hyphens`) {
		t.Errorf("FindUserRefs err = %v", err)
	}
	if refs, err := FindUserRefs("[[skill:a]] `[[skill:@12]]`"); err != nil || len(refs) != 1 || refs[0].Name != "a" {
		t.Errorf("FindUserRefs = %+v, %v", refs, err)
	}

	for _, text := range []string{"[[other:x]]", "[[skill:x", "`[[skill:A b]]`", "```\n[[skill:A b]]\n```", "\\[[skill:A b]]"} {
		if refs, err := FindRefs(text); err != nil || len(refs) != 0 {
			t.Errorf("FindRefs(%q) = %+v, %v; want nothing", text, refs, err)
		}
	}
}

func refTime(t *testing.T, text string) time.Duration {
	t.Helper()
	best := time.Duration(1 << 62)
	for i := 0; i < 5; i++ {
		runtime.GC()
		start := time.Now()
		if _, err := FindRefs(text); err != nil {
			t.Fatal(err)
		}
		best = min(best, time.Since(start))
	}
	return best
}

// TestFindRefsLinear compares the time of 128 KiB and 1 MiB on one long line: a
// quadratic parser takes 64 times longer, a linear one about 8 times.
func TestFindRefsLinear(t *testing.T) {
	for name, unit := range map[string]string{
		"closed":   "[[skill:a]] ",
		"unclosed": "[[skill:a ",
		"brackets": "[[skill:",
		"long":     "[[skill:" + strings.Repeat("a", 300),
	} {
		t.Run(name, func(t *testing.T) {
			small := strings.Repeat(unit, (128<<10)/len(unit))
			big := strings.Repeat(unit, (1<<20)/len(unit))
			ts, tb := refTime(t, small), refTime(t, big)
			if tb > 40*max(ts, time.Millisecond) {
				t.Errorf("128 KiB took %v, 1 MiB took %v: not linear", ts, tb)
			}
		})
	}
}

func TestRefsRefuseLongName(t *testing.T) {
	for _, n := range []int{129, 10000} {
		_, err := FindRefs("x [[skill:" + strings.Repeat("a", n) + "]] y")
		if !errors.Is(err, skills.ErrInvalid) {
			t.Fatalf("%d bytes: err = %v", n, err)
		}
		want := `"[[skill:` + strings.Repeat("a", 64) + `...]]" is not a skill name: use lowercase letters, digits and single hyphens`
		if !strings.HasSuffix(err.Error(), want) {
			t.Errorf("%d bytes: err = %.200q", n, err)
		}
	}
	// The cut is on a character boundary.
	pl := strings.Repeat("\u0105", 100)
	_, err := FindRefs("[[skill:" + pl + "]]")
	if err == nil || !utf8.ValidString(err.Error()) || !strings.Contains(err.Error(), strings.Repeat("\u0105", 64)+"...]]") || strings.Contains(err.Error(), strings.Repeat("\u0105", 65)) {
		t.Errorf("err = %v", err)
	}
	emoji := strings.Repeat("\U0001F600", 70)
	if _, err := FindRefs("[[skill:" + emoji + "]]"); err == nil || !utf8.ValidString(err.Error()) || !strings.Contains(err.Error(), strings.Repeat("\U0001F600", 64)+"...]]") {
		t.Errorf("emoji err = %v", err)
	}
	// A name of exactly 64 characters that is invalid shows in full.
	if _, err := FindRefs("[[skill:" + strings.Repeat("A", 64) + "]]"); err == nil || strings.Contains(err.Error(), "...") {
		t.Errorf("64 chars err = %v", err)
	}
}

func TestUnclosedOpenerThenValidRef(t *testing.T) {
	text := "[[skill:abc and [[skill:def] then [[skill:ok]] end [[skill:"
	refs, err := FindRefs(text)
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 1 || refs[0].Name != "ok" || text[refs[0].Start:refs[0].Stop] != "[[skill:ok]]" {
		t.Errorf("refs = %+v", refs)
	}
}

func TestFindImportRefs(t *testing.T) {
	cases := []struct {
		name, text string
		want       []string
	}{
		{"slash command", "run `/grilling` first", []string{"grilling"}},
		{"slash command with arguments", "run `/grill-me <topic>`", []string{"grill-me"}},
		{"plain span", "use the `codebase-design` skill", []string{"codebase-design"}},
		{"plugin prefix", "use superpowers:executing-plans, then stop", []string{"executing-plans"}},
		{"relative link", "see [x](../other/SKILL.md) and [y](third/SKILL.md)", []string{"other", "third"}},
		{"order and no repeats", "`/b` then [x](../a/SKILL.md) then `b` and p:a", []string{"b", "a"}},
		{"url", "see https://example.com/x", nil},
		{"colon and space", "Note: text", nil},
		{"span with spaces", "`not a name` and `Upper`", nil},
		{"native reference", "see [[skill:a]]", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := FindImportRefs(c.text)
			if strings.Join(got, ",") != strings.Join(c.want, ",") {
				t.Fatalf("FindImportRefs(%q) = %q, want %q", c.text, got, c.want)
			}
		})
	}
}

func TestFindRefsTool(t *testing.T) {
	refs := refSlice(t, "use [[tool:any-agents/session.search_x-1]] and [[tool:@7]] and [[skill:a]]")
	if len(refs) != 3 {
		t.Fatalf("refs = %+v", refs)
	}
	if r := refs[0]; !r.Tool || r.ToolServer != "any-agents" || r.ToolName != "session.search_x-1" || r.ToolID != 0 {
		t.Errorf("named = %+v", r)
	}
	if r := refs[1]; !r.Tool || r.ToolID != 7 || r.ToolName != "" {
		t.Errorf("stored = %+v", r)
	}
	if r := refs[2]; r.Tool || r.Name != "a" {
		t.Errorf("skill = %+v", r)
	}
	for _, bad := range []string{"[[tool:nope]]", "[[tool:/x]]", "[[tool:s/]]", "[[tool:s/a b]]", "[[tool:@0]]"} {
		if _, err := FindRefs(bad); !errors.Is(err, skills.ErrInvalid) {
			t.Errorf("FindRefs(%q) = %v", bad, err)
		}
	}
	if _, err := FindUserRefs("[[tool:@7]]"); !errors.Is(err, skills.ErrInvalid) {
		t.Errorf("FindUserRefs stored form = %v", err)
	}
}
