package skillmd

import (
	"errors"
	"strings"
	"testing"

	"github.com/szymonrychu/any-skills/internal/skills"
)

func header(t testing.TB, raw string) Header {
	t.Helper()
	h, err := ReadHeader(raw)
	if err != nil {
		t.Fatalf("ReadHeader(%q): %v", raw, err)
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
	for name, body := range map[string]string{
		"broken YAML":          "name: [a\n",
		"colon in plain text":  "name: a\ndescription: Use when: tidy\n",
		"a list":               "- name\n",
		"text":                 "name\n",
		"the same key twice":   "name: a\nname: b\n",
		"a second document":    "name: a\n...\nx\n",
		"a name that is a map": "name: {a: b}\n",
		"a description list":   "description: [a]\n",
		"an alias as the name": "x: &n a\nname: *n\n",
		"keys in braces":       "{name: a}\n",
		"an anchor in use":     "name: &n a\nx: *n\n",
	} {
		if _, err := ReadHeader("---\n" + body + "---\n"); !errors.Is(err, skills.ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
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
