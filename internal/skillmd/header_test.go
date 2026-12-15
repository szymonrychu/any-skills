package skillmd

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/szymonrychu/any-skills/internal/skills"
)

func header(t testing.TB, raw string) Header {
	t.Helper()
	h, err := ReadHeader(raw)
	if err != nil {
		t.Fatalf("ReadHeader(%.300q): %v", raw, err)
	}
	if h.Raw != raw {
		t.Fatalf("Raw = %q, want %q", h.Raw, raw)
	}
	return h
}

func TestHeaderName(t *testing.T) {
	for _, tc := range []struct{ line, name, to, want string }{
		{"name: a", "a", "b-2", "name: b-2"},
		{`name: "a"`, "a", "b-2", `name: "b-2"`},
		{"name: 'a' # note", "a", "b-2", "name: 'b-2' # note"},
		{"name:   a   # note", "a", "b-2", "name:   b-2   # note"},
		{`"name" : a`, "a", "b-2", `"name" : b-2`},
		{"name: a", "a", "a", "name: a"},
		{`name: "\x61"`, "a", "a", `name: "\x61"`},
		{"name: a", "a", "123", `name: "123"`},
		{"name: a", "a", "true", `name: "true"`},
		{"name: 12", "12", "a", "name: a"},
		{"name:", "", "a", "name: a"},
		{"name: # note", "", "a", "name: a # note"},
		{"name: ~", "", "a", "name: a"},
		{"title: a", "", "b", "title: a"},
	} {
		for _, eol := range []string{"\n", "\r\n"} {
			wrap := func(s string) string {
				return "\ufeff---" + eol + "zeta: 1 # \u0105" + eol + s + eol + "other: [x, 'y']" + eol + "---" + eol + eol
			}
			h := header(t, wrap(tc.line))
			if h.Name != tc.name || h.HasName != strings.Contains(tc.line, "name") {
				t.Errorf("%q: Name %q, HasName %v", tc.line, h.Name, h.HasName)
			}
			if got := h.WithName(tc.to); got != wrap(tc.want) {
				t.Errorf("%q to %q:\n got %q\nwant %q", tc.line, tc.to, got, wrap(tc.want))
			}
		}
	}
}

func TestHeaderDescription(t *testing.T) {
	const before, after = "---\nname: a # first\n", "license: MIT # last\nmetadata:\n  x: 1\n---\n\n"
	for _, tc := range []struct{ name, value, desc, to, want string }{
		{"plain", "description: Keep it tidy.\n", "Keep it tidy.", "Keep it clean.", "description: Keep it clean.\n"},
		{"plain with a comment", "description: Keep it tidy. # why\n", "Keep it tidy.", "Clean", "description: Clean # why\n"},
		{"plain that needs quotes", "description: tidy\n", "tidy", `Use when: "x" \ y`, `description: "Use when: \"x\" \\ y"` + "\n"},
		{"plain over lines", "description: Keep it\n  tidy,\n\n  always. # why\n", "Keep it tidy,\nalways.", "Clean", "description: Clean # why\n"},
		{"plain on the next line", "description:\n  Keep it tidy.\n", "Keep it tidy.", "Clean", "description:\n  Clean\n"},
		{"double quoted", `description: "Say \"tidy\" # now" # why` + "\n", `Say "tidy" # now`, "a\nb \"c\"", `description: "a\nb \"c\"" # why` + "\n"},
		{"single quoted", "description: 'It''s # tidy' # why\n", "It's # tidy", "That's clean", "description: 'That''s clean' # why\n"},
		{"single quoted to two lines", "description: 'tidy'\n", "tidy", "a\nb", `description: "a\nb"` + "\n"},
		{"folded", "description: > # why\n  Keep it\n  tidy.\n\n  Always.\n\n", "Keep it tidy.\nAlways.", "One: 1\nTwo", "description: > # why\n  One: 1\n\n  Two\n\n"},
		{"folded, stripped", "description: >-\n    Keep it\n    tidy.\n# note\n", "Keep it tidy.", "Clean", "description: >-\n    Clean\n# note\n"},
		{"literal", "description: |\n  Keep it\n    tidy.\n", "Keep it\n  tidy.", "One\n\n  Two", "description: |\n  One\n\n    Two\n"},
		{"folded cannot hold it", "description: >\n  tidy\n", "tidy", "a\n  b", `description: "a\n  b"` + "\n"},
		{"empty", "description:\n", "", "Clean", "description: Clean\n"},
		{"absent", "", "", "Clean", "description: Clean\n"},
		{"unchanged", "description:   >-\n   Keep it\n   tidy.\n", "Keep it tidy.", "Keep it tidy.", "description:   >-\n   Keep it\n   tidy.\n"},
		{"unchanged from a browser", "description: |\n  a\n  b\n", "a\nb", "a\r\nb\r\n", "description: |\n  a\n  b\n"},
	} {
		for _, eol := range []string{"\n", "\r\n"} {
			in := func(s string) string { return strings.ReplaceAll(before+s+after, "\n", eol) }
			h := header(t, in(tc.value))
			if h.Description != tc.desc {
				t.Errorf("%s: Description = %q, want %q", tc.name, h.Description, tc.desc)
			}
			if got := h.WithDescription(tc.to); got != in(tc.want) {
				t.Errorf("%s:\n got %q\nwant %q", tc.name, got, in(tc.want))
			}
		}
	}
}

func TestManualOnly(t *testing.T) {
	for line, want := range map[string]bool{
		"disable-model-invocation: true":     true,
		"disable-model-invocation: \"true\"": false,
		"disable-model-invocation: false":    false,
		"disable-model-invocation: yes":      false,
		"other: true":                        false,
	} {
		if got := header(t, "---\nname: a\n"+line+"\n---\n").ManualOnly; got != want {
			t.Errorf("%s: ManualOnly = %v, want %v", line, got, want)
		}
	}
}

func TestHeaderWithoutABlock(t *testing.T) {
	for _, raw := range []string{"", "\ufeff", "\n\n"} {
		h := header(t, raw)
		if h.Found || h.HasName || h.WithName("a") != raw || h.WithDescription("d") != raw {
			t.Errorf("%q: %+v", raw, h)
		}
	}
	if h := header(t, "---\n---\n"); !h.Found || h.WithDescription("d") != "---\ndescription: d\n---\n" {
		t.Errorf("empty block: %+v", h)
	}
}

func TestHeaderRefused(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"a list", "- name\n", `line 2: "- name" is not a key and a value on one line`},
		{"text", "name: a\nnot a key\n", `line 3: "not a key" is not a key and a value on one line`},
		{"a line that goes on", "name: a: b\ndescription: x\n  y\n", `line 4: "  y" is not a key and a value on one line`},
		{"the same key twice", "name: a\nname: b\n", "line 3: the key name is there twice"},
		{"a second document", "name: a\n...\nx\n", `line 3: "..." is not a key and a value on one line`},
		{"keys in braces", "{name: a}\n", "line 2: the name cannot be edited here"},
		{"a name that is a map", "name: {a: b}\n", "line 2: the name is not text"},
		{"a description list", "x: 1\ndescription: [a]\n", "line 3: the description is not text"},
		{"an alias as the name", "x: &n a\nname: *n\n", "line 3: the name is not text"},
		{"an anchor in use", "name: &n a\nx: *n\n", "line 2: the name cannot be edited here"},
		{"an alias when not strict", "x: a: b\nname: *n\n", "line 3: anchors and aliases are not allowed"},
		{"a list that is not closed", "name: [a\n", "line 2: the value of name is not closed"},
		{"a quote that is not closed", "x: 1\ndescription: \"open\n", "line 3: the value of description is not closed"},
		{"a block that is not closed", "x: a: b\ndescription: |\n  text\n", `line 4: "  text" is not a key`},
	} {
		_, err := ReadHeader("\ufeff---\r\n" + strings.ReplaceAll(tc.body, "\n", "\r\n") + "---\r\n")
		if !errors.Is(err, skills.ErrInvalid) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want ErrInvalid with %q", tc.name, err, tc.want)
		}
	}
}

// keys is a header body of n lines, each line a different key: k0001: v.
func keys(n int, value string) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "k%04d: %s\n", i, value)
	}
	return b.String()
}

func TestHeaderTooLarge(t *testing.T) {
	body := keys(MaxHeader/10, "v")
	body += strings.Repeat("#", MaxHeader-len(body)-1) + "\n"
	header(t, "---\n"+body+"---\n")
	_, err := ReadHeader("---\n" + body + "\n---\n")
	if !errors.Is(err, skills.ErrInvalid) || err.Error() != "the header is larger than 16 KiB" {
		t.Errorf("err = %v", err)
	}
}

// The header of a real skill that Claude Code reads although it is not strict
// YAML: the description holds ": ".
const lenientSkill = "---\nname: flow\ndescription: Orchestrating-agent rules: the flow amendments, concise output. Load when you lead.\n---\n\n"

func TestHeaderLenient(t *testing.T) {
	h := header(t, lenientSkill)
	if !h.Lenient || h.Name != "flow" || h.Description != "Orchestrating-agent rules: the flow amendments, concise output. Load when you lead." {
		t.Fatalf("read %+v", h)
	}
	if got, want := h.WithName("flow-2"), strings.Replace(lenientSkill, "name: flow", "name: flow-2", 1); got != want {
		t.Errorf("rename:\n got %q\nwant %q", got, want)
	}
	got := h.WithDescription("Rules: new.")
	if want := "---\nname: flow\ndescription: \"Rules: new.\"\n---\n\n"; got != want {
		t.Errorf("description:\n got %q\nwant %q", got, want)
	}
	if back := header(t, got); back.Lenient || back.Description != "Rules: new." {
		t.Errorf("read back %+v", back)
	}

	const other = "---\r\nname: 'flow' # c\r\n\r\n# note\r\nwhen: a: b \r\ndisable-model-invocation: true\r\n---\r\n"
	h = header(t, other)
	if !h.Lenient || h.Name != "flow" || h.Description != "" || !h.ManualOnly {
		t.Fatalf("read %+v", h)
	}
	for _, tc := range []struct{ got, want string }{
		{h.WithName("b"), strings.Replace(other, "'flow' # c", "'b'", 1)},
		{h.WithDescription("d: e"), strings.Replace(other, "# c\r\n", "# c\r\ndescription: \"d: e\"\r\n", 1)},
	} {
		if tc.got != tc.want {
			t.Errorf("\n got %q\nwant %q", tc.got, tc.want)
		}
		if back := header(t, tc.got); !back.Lenient {
			t.Errorf("%q is not read leniently", tc.got)
		}
	}
}

func TestHeaderIsLinear(t *testing.T) {
	for _, body := range []string{keys(MaxHeader/9, "v"), keys(MaxHeader/12, "a: b")} {
		start := time.Now()
		for range 10 {
			header(t, "---\n"+body+"---\n")
		}
		if d := time.Since(start) / 10; d > time.Second {
			t.Errorf("a header of %d bytes took %v", len(body), d)
		}
	}
}

func TestNewHeader(t *testing.T) {
	if got, want := NewHeader("a", "Keep it tidy.", "\r\n"), "---\r\nname: a\r\ndescription: Keep it tidy.\r\n---\r\n\r\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	h := header(t, NewHeader("123", "Use when: x\n# y", "\n"))
	if h.Name != "123" || h.Description != "Use when: x\n# y" {
		t.Errorf("read back %q, %q", h.Name, h.Description)
	}
}

// FuzzHeader: a header that is accepted takes any name and description, reads
// them back and keeps every other value.
func FuzzHeader(f *testing.F) {
	for _, s := range []string{"name: a\ndescription: b\n", "name: 'a' # x\ndescription: >-\n  a\n  b\nz: 1\n", "description: |\n a\nname: \"b\"\n", "name:\ndescription:\n", "{name: a}\n"} {
		f.Add(s, "new text: 'x'\n # y")
	}
	f.Fuzz(func(t *testing.T, body, desc string) {
		raw := "---\n" + body + "\n---\n"
		if skills.CheckMarkdown(raw) != nil || skills.CheckMarkdown(desc) != nil || headerLen(raw) != len(raw) {
			t.Skip()
		}
		h, err := ReadHeader(raw)
		if err != nil {
			t.Skip()
		}
		desc = strings.TrimSpace(inLF(desc))
		if utf8.RuneCountInString(desc) > skills.MaxDescription || len(raw)+6*len(desc) > MaxHeader {
			t.Skip() // a header this large is refused, and rightly
		}
		for _, name := range []string{"b-2", "123", "null"} {
			got, err := ReadHeader(h.WithName(name))
			if err != nil || h.HasName && got.Name != name || got.Description != h.Description {
				t.Fatalf("%q with the name %s: %v, %q", raw, name, err, h.WithName(name))
			}
		}
		got, err := ReadHeader(h.WithDescription(desc))
		if err != nil || got.Name != h.Name || got.Description != desc || got.ManualOnly != h.ManualOnly {
			t.Fatalf("%q with the description %q: %v, %q", raw, desc, err, h.WithDescription(desc))
		}
	})
}
