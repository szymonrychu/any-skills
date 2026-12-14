package engine_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/skills"
)

func TestCommentsOnSpecAndTask(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	task := newTask(t, e, "s", "t", 0)
	must(e.AddComment(ctx, writer, "s", "spec note"))
	c := must(e.AddComment(ctx, writer, task.Ref().String(), "task note"))
	if c.Task == nil || *c.Task != task.Ref() || c.Spec != "s" || c.CreatedBy != writer.Subject {
		t.Errorf("comment = %+v", c)
	}
	if got := must(e.ListComments(ctx, writer, "s")); len(got) != 1 || got[0].Body != "spec note" {
		t.Errorf("spec comments = %+v", got)
	}
	if got := must(e.ListComments(ctx, writer, task.Ref().String())); len(got) != 1 || got[0].Body != "task note" {
		t.Errorf("task comments = %+v", got)
	}
	_, err := e.AddComment(ctx, writer, "s", "")
	wantErr(t, err, skills.ErrInvalid)
	_, err = e.AddComment(ctx, writer, "T-999", "x")
	wantErr(t, err, skills.ErrNotFound)
}

func TestDecisionLifecycle(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	task := newTask(t, e, "s", "t", 0)
	open := must(e.AddDecision(ctx, writer, task.Ref().String(), skills.DecisionInput{
		Question: "Which kagent?", Options: []string{"v0.10.7", "v1.0.2"}, Recommended: 0, Chosen: -1}))
	if !open.Open() || open.DecidedAt != nil || *open.Task != task.Ref() {
		t.Errorf("open decision = %+v", open)
	}
	taken := must(e.AddDecision(ctx, writer, "s", skills.DecisionInput{
		Question: "Path?", Options: []string{"via 1.36.8", "straight"}, Recommended: 0, Chosen: 1, Note: "imported"}))
	if taken.Open() || taken.DecidedBy != writer.Subject || taken.DecidedAt == nil {
		t.Errorf("imported decision = %+v", taken)
	}
	yes := true
	if got := must(e.ListDecisions(ctx, writer, skills.DecisionFilter{Spec: "s", Open: &yes})); len(got) != 1 || got[0].ID != open.ID {
		t.Errorf("open decisions = %+v", got)
	}
	one, five := 1, 5
	decided := must(e.Decide(ctx, writer, open.ID, skills.DecideInput{Chosen: &one, Note: "substrate wanted"}))
	if decided.Chosen != 1 || decided.Note != "substrate wanted" || decided.DecidedAt == nil {
		t.Errorf("decided = %+v", decided)
	}
	if got := must(e.ListDecisions(ctx, writer, skills.DecisionFilter{Spec: "s", Open: &yes})); len(got) != 0 {
		t.Errorf("open after decide = %+v", got)
	}
	_, err := e.Decide(ctx, writer, open.ID, skills.DecideInput{Chosen: &five})
	wantErr(t, err, skills.ErrInvalid)
	_, err = e.AddDecision(ctx, writer, "s", skills.DecisionInput{Question: "q", Options: []string{"only"}, Recommended: -1, Chosen: -1})
	wantErr(t, err, skills.ErrInvalid)
	hist := must(e.History(ctx, writer, skills.HistoryFilter{Task: task.ID}))
	if last := hist[len(hist)-1]; last.Kind != skills.EvDecision || last.Detail["chosen"] != "v1.0.2" {
		t.Errorf("history = %+v", hist)
	}
}

func decisionOn(card int) skills.DecisionInput {
	return skills.DecisionInput{Question: "Which?", Options: []string{"a", "b"}, Recommended: 0, Chosen: -1, Card: card}
}

func cardBody(t *testing.T, e *engine.Engine, id int) string {
	t.Helper()
	body, found := "", false
	skills.WalkCards(must(e.Outline(t.Context(), writer, "s", planKey)), func(_ int, n skills.OutlineNode) {
		if n.ID == id {
			body, found = n.Body, true
		}
	})
	if !found {
		t.Fatalf("card %d not found", id)
	}
	return body
}

func TestDecisionCardAppendsMarker(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	ids := cardTree(t, e)
	prose := "Some prose."
	must(e.UpdateCard(ctx, writer, "s", ids["b"], skills.CardPatch{Body: &prose}))
	d := must(e.AddDecision(ctx, writer, "s", decisionOn(ids["b"])))
	want := "Some prose.\n\n" + skills.DecisionMarker(d.ID)
	if got := cardBody(t, e, ids["b"]); got != want {
		t.Errorf("body = %q, want %q", got, want)
	}
	d2 := must(e.AddDecision(ctx, writer, "s", decisionOn(ids["c"])))
	if got := cardBody(t, e, ids["c"]); got != skills.DecisionMarker(d2.ID) {
		t.Errorf("empty body became %q", got)
	}
}

func TestDecisionCardRefusals(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	ids := cardTree(t, e)
	must(e.CreateSpec(ctx, writer, skills.SpecInput{Name: "o", Title: "Other"}))
	foreign := must(e.AddCard(ctx, writer, "o", skills.CardInput{Kind: skills.DocPlan, Title: "root"})).ID
	big := strings.Repeat("x", skills.MaxBody-5)
	must(e.UpdateCard(ctx, writer, "s", ids["a"], skills.CardPatch{Body: &big}))

	_, err := e.AddDecision(ctx, writer, "s", decisionOn(foreign))
	wantErr(t, err, skills.ErrNotFound)
	_, err = e.AddDecision(ctx, writer, "s", decisionOn(9999))
	wantErr(t, err, skills.ErrNotFound)
	_, err = e.AddDecision(ctx, writer, "s", decisionOn(ids["a"]))
	wantErr(t, err, skills.ErrInvalid)
	in := decisionOn(-1)
	_, err = e.AddDecision(ctx, writer, "s", in)
	wantErr(t, err, skills.ErrInvalid)
	if got := must(e.ListDecisions(ctx, writer, skills.DecisionFilter{Spec: "s"})); len(got) != 0 {
		t.Errorf("refused calls stored decisions: %+v", got)
	}
	if got := cardBody(t, e, ids["a"]); got != big {
		t.Error("an oversized marker changed the card")
	}
	must(e.UpdateSpec(ctx, writer, "s", status(skills.SpecArchived)))
	_, err = e.AddDecision(ctx, writer, "s", decisionOn(ids["b"]))
	wantErr(t, err, skills.ErrConflict)
}

func newDecision(t *testing.T, e *engine.Engine, spec, question string) skills.Decision {
	t.Helper()
	return must(e.AddDecision(t.Context(), writer, spec, skills.DecisionInput{Question: question, Options: []string{"a", "b"}, Recommended: 0, Chosen: -1}))
}

func openIDs(t *testing.T, e *engine.Engine) []int64 {
	t.Helper()
	yes := true
	var ids []int64
	for _, d := range must(e.ListDecisions(t.Context(), writer, skills.DecisionFilter{Spec: "s", Open: &yes})) {
		ids = append(ids, d.ID)
	}
	return ids
}

func TestDecideReplacedByRetiresTheOldQuestion(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	cardTree(t, e)
	old, newer := newDecision(t, e, "s", "old?"), newDecision(t, e, "s", "new?")
	got := must(e.Decide(ctx, writer, old.ID, skills.DecideInput{ReplacedBy: newer.ID, Note: "superseded"}))
	if got.ReplacedBy != newer.ID || got.Open() || got.Chosen != -1 {
		t.Errorf("decision = %+v", got)
	}
	if ids := openIDs(t, e); len(ids) != 1 || ids[0] != newer.ID {
		t.Errorf("open decisions = %v, want only %d", ids, newer.ID)
	}
	no := false
	if all := must(e.ListDecisions(ctx, writer, skills.DecisionFilter{Spec: "s", Open: &no})); len(all) != 1 || all[0].ID != old.ID {
		t.Errorf("not-open decisions = %+v", all)
	}
	hist := must(e.History(ctx, writer, skills.HistoryFilter{Spec: "s"}))
	if last := hist[len(hist)-1]; last.Detail["op"] != "replaced" || last.Detail["replaced_by"] != strconv.FormatInt(newer.ID, 10) {
		t.Errorf("last event = %+v", last)
	}
}

func TestDecideWithdrawRetiresTheQuestion(t *testing.T) {
	e, _ := newEngine(t)
	cardTree(t, e)
	d := newDecision(t, e, "s", "q?")
	got := must(e.Decide(t.Context(), writer, d.ID, skills.DecideInput{Withdraw: true}))
	if !got.Withdrawn || got.Open() {
		t.Errorf("decision = %+v", got)
	}
	if ids := openIDs(t, e); len(ids) != 0 {
		t.Errorf("open decisions = %v", ids)
	}
	hist := must(e.History(t.Context(), writer, skills.HistoryFilter{Spec: "s"}))
	if last := hist[len(hist)-1]; last.Detail["op"] != "withdrawn" {
		t.Errorf("last event = %+v", last)
	}
}

func TestAnsweringARetiredDecisionConflicts(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	cardTree(t, e)
	a, b, c := newDecision(t, e, "s", "a?"), newDecision(t, e, "s", "b?"), newDecision(t, e, "s", "c?")
	must(e.Decide(ctx, writer, a.ID, skills.DecideInput{ReplacedBy: b.ID}))
	must(e.Decide(ctx, writer, c.ID, skills.DecideInput{Withdraw: true}))
	one := 1
	for _, id := range []int64{a.ID, c.ID} {
		for _, in := range []skills.DecideInput{{Chosen: &one}, {Withdraw: true}, {ReplacedBy: b.ID}} {
			_, err := e.Decide(ctx, writer, id, in)
			wantErr(t, err, skills.ErrConflict)
		}
	}
}

func TestDecideReplacementRules(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	cardTree(t, e)
	must(e.CreateSpec(ctx, writer, skills.SpecInput{Name: "o", Title: "Other"}))
	a, b := newDecision(t, e, "s", "a?"), newDecision(t, e, "s", "b?")
	foreign := newDecision(t, e, "o", "x?")
	_, err := e.Decide(ctx, writer, a.ID, skills.DecideInput{ReplacedBy: a.ID})
	wantErr(t, err, skills.ErrInvalid)
	_, err = e.Decide(ctx, writer, a.ID, skills.DecideInput{ReplacedBy: foreign.ID})
	wantErr(t, err, skills.ErrInvalid)
	_, err = e.Decide(ctx, writer, a.ID, skills.DecideInput{ReplacedBy: 9999})
	wantErr(t, err, skills.ErrNotFound)
	must(e.Decide(ctx, writer, a.ID, skills.DecideInput{ReplacedBy: b.ID}))
	// b may not be replaced by a: a is itself replaced, which would make a loop
	_, err = e.Decide(ctx, writer, b.ID, skills.DecideInput{ReplacedBy: a.ID})
	wantErr(t, err, skills.ErrConflict)
	c := newDecision(t, e, "s", "c?")
	must(e.Decide(ctx, writer, c.ID, skills.DecideInput{Withdraw: true}))
	_, err = e.Decide(ctx, writer, b.ID, skills.DecideInput{ReplacedBy: c.ID})
	wantErr(t, err, skills.ErrConflict)
}

func TestDecideNeedsExactlyOneAction(t *testing.T) {
	e, _ := newEngine(t)
	cardTree(t, e)
	d := newDecision(t, e, "s", "q?")
	_, err := e.Decide(t.Context(), writer, d.ID, skills.DecideInput{Note: "no action"})
	wantErr(t, err, skills.ErrInvalid)
}

func TestAddDecisionReplacesAnOlderOne(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	cardTree(t, e)
	old := newDecision(t, e, "s", "old?")
	in := skills.DecisionInput{Question: "new?", Options: []string{"a", "b"}, Recommended: 0, Chosen: -1, Replaces: old.ID}
	newer := must(e.AddDecision(ctx, writer, "s", in))
	got := must(e.ListDecisions(ctx, writer, skills.DecisionFilter{Spec: "s"}))
	if len(got) != 2 || got[0].ReplacedBy != newer.ID || got[0].Open() || !got[1].Open() {
		t.Errorf("decisions = %+v", got)
	}
	// the old one is retired now, so it cannot be replaced again, and nothing is stored
	_, err := e.AddDecision(ctx, writer, "s", in)
	wantErr(t, err, skills.ErrConflict)
	must(e.CreateSpec(ctx, writer, skills.SpecInput{Name: "o", Title: "Other"}))
	foreign := newDecision(t, e, "o", "x?")
	in.Replaces = foreign.ID
	_, err = e.AddDecision(ctx, writer, "s", in)
	wantErr(t, err, skills.ErrInvalid)
	in.Replaces = 9999
	_, err = e.AddDecision(ctx, writer, "s", in)
	wantErr(t, err, skills.ErrNotFound)
	if n := len(must(e.ListDecisions(ctx, writer, skills.DecisionFilter{Spec: "s"}))); n != 2 {
		t.Errorf("refused calls left %d decisions, want 2", n)
	}
}

func TestDecisionCardClosesAnOpenCodeFenceBeforeTheMarker(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	ids := cardTree(t, e)
	for name, body := range map[string]string{"backticks": "Run:\n```sh\nmake", "tildes": "~~~~\ncode"} {
		t.Run(name, func(t *testing.T) {
			must(e.UpdateCard(ctx, writer, "s", ids["b"], skills.CardPatch{Body: &body}))
			d := must(e.AddDecision(ctx, writer, "s", decisionOn(ids["b"])))
			parts := skills.SplitDecisions(cardBody(t, e, ids["b"]))
			if last := parts[len(parts)-1]; last.Decision != d.ID {
				t.Errorf("the marker is not seen after the fence: %q", cardBody(t, e, ids["b"]))
			}
			if got := cardBody(t, e, ids["b"]); !strings.HasPrefix(got, body+"\n") {
				t.Errorf("the original text changed: %q", got)
			}
		})
	}
}
