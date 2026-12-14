package cli_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/szymonrychu/any-skills/internal/cli"
	"github.com/szymonrychu/any-skills/internal/skills"
)

func TestCardEditsShowInOutlineAndPublish(t *testing.T) {
	s := newSession(t, "")
	s.mustRun("spec", "create", "alpha", "--title", "A")
	s.mustRun("card", "add", "alpha", "plan", "--title", "Root", "--body", "why")
	s.mustRun("card", "add", "alpha", "plan", "--title", "One", "--parent", "1")
	s.mustRun("card", "add", "alpha", "plan", "--title", "Two", "--parent", "1")
	s.stdin = `[{"title":"Nested","body":"b","children":[{"title":"Leaf"}]}]`
	s.mustRun("card", "tree", "alpha", "plan", "--parent", "1", "--position", "0", "--file", "-")
	s.mustRun("card", "update", "alpha", "2", "--title", "Uno")
	s.mustRun("card", "move", "alpha", "5", "--parent", "2")
	s.mustRun("card", "add", "alpha", "plan", "--title", "Tail", "--parent", "1", "--body", "abcdef")
	s.mustRun("card", "split", "alpha", "6", "--at", "3", "--title", "Rest")
	s.mustRun("card", "join", "alpha", "7")
	s.mustRun("card", "delete", "alpha", "6")

	want := "1 Root\n  4 Nested\n  2 Uno\n    5 Leaf\n  3 Two\n"
	if out := s.mustRun("outline", "get", "alpha", "plan"); out != want {
		t.Fatalf("outline %q want %q", out, want)
	}
	var nodes []skills.OutlineNode
	if err := json.Unmarshal([]byte(s.mustRun("-o", "json", "outline", "get", "alpha", "plan")), &nodes); err != nil || len(nodes) != 1 || len(nodes[0].Children) != 3 {
		t.Fatalf("json %+v err %v", nodes, err)
	}
	if out := s.mustRun("outline", "publish", "alpha", "plan", "--note", "n"); !strings.Contains(out, "published plan v1") {
		t.Fatalf("publish %q", out)
	}
	if out := s.mustRun("doc", "get", "alpha", "plan"); !strings.Contains(out, "# Root") || !strings.Contains(out, "### Leaf") {
		t.Fatalf("doc %q", out)
	}
}

func TestCardUsageErrors(t *testing.T) {
	cases := []struct {
		name  string
		stdin string
		args  []string
	}{
		{"non-numeric id", "", []string{"card", "delete", "alpha", "x"}},
		{"body with file", "", []string{"card", "add", "alpha", "plan", "--title", "T", "--body", "b", "--file", "-"}},
		{"tree without file", "", []string{"card", "tree", "alpha", "plan"}},
		{"tree bad json", "not json", []string{"card", "tree", "alpha", "plan", "--file", "-"}},
		{"update nothing", "", []string{"card", "update", "alpha", "1"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newSession(t, "")
			s.stdin = c.stdin
			if _, err := s.run(c.args...); cli.ExitCode(err) != cli.ExitUsage {
				t.Fatalf("err %v", err)
			}
		})
	}
}
