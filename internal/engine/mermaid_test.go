package engine_test

import (
	"strings"
	"testing"

	"github.com/szymonrychu/any-skills/internal/engine"
)

func TestMermaidDiagramFollowsRenames(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		syncTools(t, e, "session_search")
		mk(t, e, "triage", "git", "# Triage\r\n")
		publish(t, e, w, "triage", 1)
		body := "# A\r\n\r\n```mermaid\r\nflowchart TD\r\n  T{\"[[tool:any-agents/session_search]]\"} -->|[[skill:triage]]| S[\"[[skill:triage]]\"]\r\n```\r\n\r\nOutside: `[[tool:any-agents/session_search]]`\r\n"
		mk(t, e, "a", "git", body)
		publish(t, e, w, "a", 1)

		if c := must(e.Closure(ctx, reader(), []string{"a"})); len(c.Skills) != 2 || len(c.Skills[1].Tools) != 1 {
			t.Fatalf("closure = %+v", c.Skills)
		}

		d := must(e.GetDraft(ctx, w, "a"))
		if got := d.Cards[0].Body; !strings.Contains(got, `T{"[[tool:any-agents/session_search]]"}`) || !strings.Contains(got, "|[[skill:triage]]|") {
			t.Fatalf("editing form = %q", got)
		}
		plain := must(e.GetSkill(ctx, reader(), "a", 0)).Markdown
		for _, want := range []string{`T["session_search"]:::tool`, `S("triage"):::skill`, "|triage|", "classDef tool ", "classDef skill "} {
			if !strings.Contains(plain, want) {
				t.Errorf("plain lacks %q: %q", want, plain)
			}
		}

		ok(t, e.ToolRename(ctx, admin(), "any-agents", "session_search", "history_search"))
		if got := must(e.GetSkill(ctx, reader(), "a", 0)).Markdown; !strings.Contains(got, `T["history_search"]:::tool`) {
			t.Errorf("plain after rename = %q", got)
		}
	})
}
