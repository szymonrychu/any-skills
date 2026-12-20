package engine_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/skills"
)

func TestPublishRefusesAGoneTool(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		syncTools(t, e, "a-tool", "keep")
		mk(t, e, "b", "git", "# B\r\n\r\nUse [[tool:any-agents/a-tool]].\r\n")
		syncTools(t, e, "keep")

		d := must(e.GetDraft(ctx, w, "b"))
		_, err := e.Publish(ctx, w, "b", skills.PublishInput{DraftRev: d.DraftRev})
		if got := refusal(t, err, skills.ErrInvalid); !strings.Contains(got, "any-agents/a-tool") {
			t.Fatalf("err = %v", err)
		}
		if used := toolNamed(t, e, "any-agents", "a-tool").UsedBy; !slices.Equal(used, []string{"b"}) {
			t.Errorf("used by = %v", used)
		}
	})
}
