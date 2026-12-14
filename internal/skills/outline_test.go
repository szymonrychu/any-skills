package skills

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestParseOutline(t *testing.T) {
	cases := []struct {
		name, md, title string
		split           int
		want            string // JSON of the root
	}{
		{"single top heading is the root",
			"# Plan\n\nWhy.\n\n## Goal\n\nShip.\n\n### Detail\n\nMore.\n\n## Scope\n\nIn.\n", "", 0,
			`{"title":"Plan","body":"Why.","children":[{"title":"Goal","body":"Ship.","children":[{"title":"Detail","body":"More.","children":null}]},{"title":"Scope","body":"In.","children":null}]}`},
		{"preamble and several tops get a titled root",
			"Intro.\n\n## A\n\na\n\n## B\n\nb\n", "Root", 0,
			`{"title":"Root","body":"Intro.","children":[{"title":"A","body":"a","children":null},{"title":"B","body":"b","children":null}]}`},
		{"split level keeps deeper headings in the body",
			"# P\n\n## A\n\n### deep\n\nx\n", "", 2,
			`{"title":"P","body":"","children":[{"title":"A","body":"### deep\n\nx","children":null}]}`},
		{"headings inside fenced code stay in the body",
			"# P\n\n```sh\n# not a heading\n```\n\n## A\n", "", 0,
			"{\"title\":\"P\",\"body\":\"```sh\\n# not a heading\\n```\",\"children\":[{\"title\":\"A\",\"body\":\"\",\"children\":null}]}"},
		{"a level jump nests under the nearest lower heading",
			"# P\n\n### C\n\n## B\n", "", 0,
			`{"title":"P","body":"","children":[{"title":"C","body":"","children":null},{"title":"B","body":"","children":null}]}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ParseOutline(c.md, c.title, c.split)
			if err != nil {
				t.Fatal(err)
			}
			raw, _ := json.Marshal(got)
			if string(raw) != c.want {
				t.Errorf("got  %s\nwant %s", raw, c.want)
			}
		})
	}
}

func TestParseOutlineNeedsTitleWithoutSingleTop(t *testing.T) {
	for _, md := range []string{"# A\n\n# B\n", "text\n\n# A\n", "no headings\n"} {
		if _, err := ParseOutline(md, "", 0); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: err = %v, want invalid", md, err)
		}
	}
}
