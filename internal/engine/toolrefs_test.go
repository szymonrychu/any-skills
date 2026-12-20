package engine_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/skills"
)

func syncTools(t *testing.T, e *engine.Engine, names ...string) {
	t.Helper()
	in := make([]skills.ToolIn, len(names))
	for i, n := range names {
		in[i] = skills.ToolIn{Name: n}
	}
	ok(t, e.ToolSync(t.Context(), syncer(), "any-agents", in))
}

func TestToolRefsFollowARename(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		syncTools(t, e, "session.search-x")
		mk(t, e, "a", "git", "# A\r\n\r\nUse [[tool:any-agents/session.search-x]] here.\r\n")
		publish(t, e, w, "a", 1)

		d := must(e.GetDraft(ctx, w, "a"))
		if got := d.Cards[0].Body; !strings.Contains(got, "[[tool:any-agents/session.search-x]]") {
			t.Fatalf("editing form = %q", got)
		}

		ok(t, e.ToolRename(ctx, admin(), "any-agents", "session.search-x", "new-name"))
		d = must(e.GetDraft(ctx, w, "a"))
		if got := d.Cards[0].Body; !strings.Contains(got, "[[tool:any-agents/new-name]]") {
			t.Errorf("editing form after rename = %q", got)
		}
		if got := must(e.GetSkill(ctx, reader(), "a", 0)).Markdown; !strings.Contains(got, "`new-name` (any-agents)") {
			t.Errorf("plain text = %q", got)
		}

		syncTools(t, e, "other")
		if got := must(e.GetSkill(ctx, reader(), "a", 0)).Markdown; !strings.Contains(got, "new-name (gone)") {
			t.Errorf("plain text of a gone tool = %q", got)
		}
	})
}

func TestToolRefsRefuseUnknownTool(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		syncTools(t, e, "real")
		must(e.CreateCategory(t.Context(), writer(), "git"))
		_, err := e.CreateSkill(t.Context(), writer(), skills.SkillInput{Name: "a", Description: "d", Category: "git", Markdown: "# A\r\n\r\n[[tool:any-agents/nope]]\r\n"})
		var u *skills.UnknownToolError
		if !errors.As(err, &u) || u.Server != "any-agents" || u.Name != "nope" || !slices.Equal(u.Valid, []string{"real"}) {
			t.Fatalf("err = %v", err)
		}
		wantErr(t, err, skills.ErrNotFound)
	})
}

func TestClosureCarriesToolRefs(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		syncTools(t, e, "t1", "t2")
		mk(t, e, "c", "git", "# C\r\n\r\nUse [[tool:any-agents/t2]].\r\n")
		publish(t, e, w, "c", 1)
		mk(t, e, "a", "git", "# A\r\n\r\nNeeds [[skill:c]] and [[tool:any-agents/t1]].\r\n")
		publish(t, e, w, "a", 1)

		got := must(e.Closure(ctx, reader(), []string{"a"}))
		if len(got.Skills) != 2 || !slices.Equal(got.Skills[0].Tools, []string{"any-agents/t2"}) || !slices.Equal(got.Skills[1].Tools, []string{"any-agents/t1"}) {
			t.Errorf("closure = %+v", got.Skills)
		}
	})
}

func TestSplitCardAfterAToolRef(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		syncTools(t, e, "t1")
		body := "Use [[tool:any-agents/t1]] then more text here."
		d := mk(t, e, "a", "git", "# A\r\n\r\n## B\r\n\r\n"+body+"\r\n")
		c := d.Cards[1]
		offset := len("Use [[tool:any-agents/t1]]")
		got := must(e.SplitCard(ctx, w, c.ID, c.Rev, offset, "Second"))
		if len(got) != 2 || !strings.HasPrefix(strings.TrimSpace(got[0].Body), "Use [[tool:any-agents/t1]]") || !strings.Contains(got[1].Body, "then more text here.") {
			t.Fatalf("split = %+v", got)
		}
	})
}
