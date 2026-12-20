package skillmd

import (
	"strings"
	"testing"
)

const mermaidDoc = "# T\n\n```mermaid\nflowchart TD\n  A[\"[[tool:any-agents/session_search]]\"] -->|[[skill:triage]]| B(\"[[skill:triage]]\")\n  C{\"[[tool:any-agents/x]]\"} --> D((\"[[skill:triage]]\"))\n```\n\n```go\n[[tool:a/b]]\n```\n"

func TestMermaidFenceRefsAreFound(t *testing.T) {
	refs := refSlice(t, mermaidDoc)
	var got []string
	for _, r := range refs {
		got = append(got, mermaidDoc[r.Start:r.Stop])
	}
	want := []string{"[[tool:any-agents/session_search]]", "[[skill:triage]]", "[[skill:triage]]", "[[tool:any-agents/x]]", "[[skill:triage]]"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("refs = %q", got)
	}
}

func TestMermaidInvalidTokenIsRefused(t *testing.T) {
	if _, err := FindRefs("```mermaid\nA[\"[[skill:Bad Name]]\"]\n```\n"); err == nil {
		t.Fatal("want an error")
	}
}

func TestStyleMermaidShapesAndClassDefs(t *testing.T) {
	for _, eol := range []string{"\n", "\r\n"} {
		src := strings.ReplaceAll(mermaidDoc, "\n", eol)
		out, err := StyleMermaid(src)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			`A["[[tool:any-agents/session_search]]"]:::tool`,
			`B("[[skill:triage]]"):::skill`,
			`C["[[tool:any-agents/x]]"]:::tool`,
			`D("[[skill:triage]]"):::skill`,
			`-->|[[skill:triage]]|`,
		} {
			if !strings.Contains(out, want) {
				t.Errorf("missing %q in %q", want, out)
			}
		}
		if n := strings.Count(out, "classDef tool "); n != 1 {
			t.Errorf("classDef tool count = %d", n)
		}
		if n := strings.Count(out, "classDef skill "); n != 1 {
			t.Errorf("classDef skill count = %d", n)
		}
		if !strings.Contains(out, eol+"classDef tool ") || !strings.Contains(out, eol+"classDef skill ") {
			t.Errorf("classDef not on its own line: %q", out)
		}
		if !strings.Contains(out, "```go"+eol+"[[tool:a/b]]"+eol) {
			t.Errorf("other fence changed: %q", out)
		}
	}
}

func TestStyleMermaidLeavesMixedLabelsAlone(t *testing.T) {
	src := "```mermaid\nA[\"use [[tool:a/b]] now\"]\n```\n"
	out, err := StyleMermaid(src)
	if err != nil || out != src {
		t.Fatalf("out = %q, err = %v", out, err)
	}
}
