package engine_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/skills"
)

var planKey = skills.CardKey{Kind: skills.DocPlan}

// cardTree creates spec s with the plan tree root(a(a1), b, c) and returns
// the card ids by title.
func cardTree(t *testing.T, e *engine.Engine) map[string]int {
	t.Helper()
	must(e.CreateSpec(t.Context(), writer, skills.SpecInput{Name: "s", Title: "T"}))
	ids := map[string]int{}
	for _, c := range []struct{ title, parent string }{{"root", ""}, {"a", "root"}, {"b", "root"}, {"c", "root"}, {"a1", "a"}} {
		in := skills.CardInput{Kind: skills.DocPlan, Parent: ids[c.parent], Position: 99, Title: c.title}
		ids[c.title] = must(e.AddCard(t.Context(), writer, "s", in)).ID
	}
	return ids
}

// shape renders the outline as title(children...) and fails on positions
// that are not 0..n-1 within each sibling list.
func shape(t *testing.T, e *engine.Engine, key skills.CardKey) string {
	t.Helper()
	var walk func([]skills.OutlineNode) string
	walk = func(ns []skills.OutlineNode) string {
		var parts []string
		for i, n := range ns {
			if n.Position != i {
				t.Errorf("%s at position %d, want %d", n.Title, n.Position, i)
			}
			s := n.Title
			if len(n.Children) > 0 {
				s += "(" + walk(n.Children) + ")"
			}
			parts = append(parts, s)
		}
		return strings.Join(parts, " ")
	}
	return walk(must(e.Outline(t.Context(), writer, "s", key)))
}

func TestCardTreeHasOneRoot(t *testing.T) {
	e, _ := newEngine(t)
	ids := cardTree(t, e)
	ctx := t.Context()
	_, err := e.AddCard(ctx, writer, "s", skills.CardInput{Kind: skills.DocPlan, Title: "second root"})
	wantErr(t, err, skills.ErrInvalid)
	_, err = e.MoveCard(ctx, writer, "s", ids["root"], ids["b"], 0)
	wantErr(t, err, skills.ErrInvalid)
	_, err = e.MoveCard(ctx, writer, "s", ids["b"], 0, 0)
	wantErr(t, err, skills.ErrInvalid)
	must(e.AddCard(ctx, writer, "s", skills.CardInput{Kind: skills.DocResearch, Topic: "x", Title: "other tree root"}))
	if got := shape(t, e, planKey); got != "root(a(a1) b c)" {
		t.Fatalf("outline = %s", got)
	}
}

func TestAddCardInsertsAtPosition(t *testing.T) {
	e, _ := newEngine(t)
	ids := cardTree(t, e)
	must(e.AddCard(t.Context(), writer, "s", skills.CardInput{Kind: skills.DocPlan, Parent: ids["root"], Position: 1, Title: "new"}))
	if got := shape(t, e, planKey); got != "root(a(a1) new b c)" {
		t.Fatalf("outline = %s", got)
	}
}

func TestMoveCardTakesBranchAndRenumbers(t *testing.T) {
	cases := []struct {
		name, card, parent string
		position           int
		want               string
	}{
		{"under a later sibling, past the end", "a", "c", 9, "root(b c(a(a1)))"},
		{"down among siblings", "a", "root", 2, "root(b c a(a1))"},
		{"up among siblings", "c", "root", 0, "root(c a(a1) b)"},
		{"out of a branch", "a1", "root", 1, "root(a a1 b c)"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e, _ := newEngine(t)
			ids := cardTree(t, e)
			must(e.MoveCard(t.Context(), writer, "s", ids[c.card], ids[c.parent], c.position))
			if got := shape(t, e, planKey); got != c.want {
				t.Fatalf("outline = %s, want %s", got, c.want)
			}
		})
	}
}

func TestMoveCardRefusals(t *testing.T) {
	e, _ := newEngine(t)
	ids := cardTree(t, e)
	ctx := t.Context()
	other := must(e.AddCard(ctx, writer, "s", skills.CardInput{Kind: skills.DocRetro, Title: "retro root"}))
	must(e.CreateSpec(ctx, writer, skills.SpecInput{Name: "s2", Title: "T"}))
	foreign := must(e.AddCard(ctx, writer, "s2", skills.CardInput{Kind: skills.DocPlan, Title: "s2 root"}))
	cases := []struct {
		name         string
		card, parent int
		want         error
	}{
		{"under itself", ids["a"], ids["a"], skills.ErrConflict},
		{"under its own child", ids["a"], ids["a1"], skills.ErrConflict},
		{"into another kind's tree", ids["b"], other.ID, skills.ErrInvalid},
		{"into another spec's tree", ids["b"], foreign.ID, skills.ErrInvalid},
		{"a card of another spec", foreign.ID, ids["b"], skills.ErrNotFound},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := e.MoveCard(ctx, writer, "s", c.card, c.parent, 0)
			wantErr(t, err, c.want)
		})
	}
	if got := shape(t, e, planKey); got != "root(a(a1) b c)" {
		t.Fatalf("outline = %s", got)
	}
}

func TestDeleteCardRemovesBranch(t *testing.T) {
	e, _ := newEngine(t)
	ids := cardTree(t, e)
	if err := e.DeleteCard(t.Context(), writer, "s", ids["a"]); err != nil {
		t.Fatal(err)
	}
	if got := shape(t, e, planKey); got != "root(b c)" {
		t.Fatalf("outline = %s", got)
	}
	title := "x"
	_, err := e.UpdateCard(t.Context(), writer, "s", ids["a1"], skills.CardPatch{Title: &title})
	wantErr(t, err, skills.ErrNotFound)
}

func TestCardWritesOnArchivedSpecConflict(t *testing.T) {
	e, _ := newEngine(t)
	ids := cardTree(t, e)
	ctx := t.Context()
	must(e.UpdateSpec(ctx, writer, "s", status(skills.SpecArchived)))
	title := "x"
	_, addErr := e.AddCard(ctx, writer, "s", skills.CardInput{Kind: skills.DocPlan, Parent: ids["root"], Title: "x"})
	_, updErr := e.UpdateCard(ctx, writer, "s", ids["a"], skills.CardPatch{Title: &title})
	_, movErr := e.MoveCard(ctx, writer, "s", ids["a"], ids["b"], 0)
	for _, err := range []error{addErr, updErr, movErr, e.DeleteCard(ctx, writer, "s", ids["a"])} {
		wantErr(t, err, skills.ErrConflict)
	}
}

func TestCardWritesRecordEvents(t *testing.T) {
	e, _ := newEngine(t)
	ids := cardTree(t, e)
	ctx := t.Context()
	body := "b"
	must(e.UpdateCard(ctx, writer, "s", ids["b"], skills.CardPatch{Body: &body}))
	must(e.MoveCard(ctx, writer, "s", ids["b"], ids["a"], 0))
	if err := e.DeleteCard(ctx, writer, "s", ids["c"]); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, ev := range must(e.History(ctx, writer, skills.HistoryFilter{Spec: "s"})) {
		if ev.Kind == skills.EvCardChanged {
			got = append(got, ev.Detail["op"]+" "+ev.Detail["card"]+" "+ev.Detail["kind"])
		}
	}
	want := []string{"add 1 plan", "add 2 plan", "add 3 plan", "add 4 plan", "add 5 plan", "update 3 plan", "move 3 plan", "delete 4 plan"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("events = %q, want %q", got, want)
	}
}

func TestCompile(t *testing.T) {
	node := func(title, body string, children ...skills.OutlineNode) skills.OutlineNode {
		return skills.OutlineNode{Card: skills.Card{Title: title, Body: body}, Children: children}
	}
	deep := node("h6", "six", node("h7", "capped"))
	tree := []skills.OutlineNode{node("Root", "Idea.\n", node("A", "", node("A1", "line 1\nline 2", node("h4", "", node("h5", "", deep)))), node("B", "b body"))}
	want := "# Root\n\nIdea.\n\n## A\n\n### A1\n\nline 1\nline 2\n\n#### h4\n\n##### h5\n\n###### h6\n\nsix\n\n###### h7\n\ncapped\n\n## B\n\nb body\n"
	if got := engine.Compile(tree); got != want {
		t.Fatalf("Compile =\n%s\nwant\n%s", got, want)
	}
	if got := engine.Compile(nil); got != "" {
		t.Fatalf("empty tree = %q", got)
	}
}

func setBody(t *testing.T, e *engine.Engine, id int, body string) {
	t.Helper()
	must(e.UpdateCard(t.Context(), writer, "s", id, skills.CardPatch{Body: &body}))
}

// firstChildBody returns the body of the root's first child.
func firstChildBody(t *testing.T, e *engine.Engine) string {
	t.Helper()
	return must(e.Outline(t.Context(), writer, "s", planKey))[0].Children[0].Body
}

func TestSplitCard(t *testing.T) {
	cases := []struct {
		name, card string
		at         int
		title      string
		want       error
		head, tail string
	}{
		{"in the middle, by runes", "a", 6, "new", nil, "héllo ", "world"},
		{"at the start", "a", 0, "new", nil, "", "héllo world"},
		{"at the end", "a", 11, "new", nil, "héllo world", ""},
		{"negative offset", "a", -1, "new", skills.ErrInvalid, "", ""},
		{"offset past the end", "a", 12, "new", skills.ErrInvalid, "", ""},
		{"the root", "root", 0, "new", skills.ErrInvalid, "", ""},
		{"empty title", "a", 0, "", skills.ErrInvalid, "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e, _ := newEngine(t)
			ids := cardTree(t, e)
			setBody(t, e, ids["a"], "héllo world")
			got, err := e.SplitCard(t.Context(), writer, "s", ids[c.card], c.at, c.title)
			if c.want != nil {
				wantErr(t, err, c.want)
				if got := shape(t, e, planKey); got != "root(a(a1) b c)" {
					t.Fatalf("outline after refusal = %s", got)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if outline := shape(t, e, planKey); outline != "root(a(a1) new b c)" {
				t.Fatalf("outline = %s", outline)
			}
			if head, tail := firstChildBody(t, e), got.Body; head != c.head || tail != c.tail {
				t.Fatalf("bodies = %q, %q, want %q, %q", head, tail, c.head, c.tail)
			}
		})
	}
}

func TestJoinCard(t *testing.T) {
	cases := []struct {
		name, card string
		want       error
		outline    string
	}{
		{"into the previous sibling, children appended", "b", nil, "root(a(a1 b1 b2) c)"},
		{"first child has no previous sibling", "a", skills.ErrInvalid, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e, _ := newEngine(t)
			ids := cardTree(t, e)
			for _, title := range []string{"b1", "b2"} {
				must(e.AddCard(t.Context(), writer, "s", skills.CardInput{Kind: skills.DocPlan, Parent: ids["b"], Position: 9, Title: title}))
			}
			setBody(t, e, ids["a"], "a body")
			setBody(t, e, ids["b"], "b body")
			_, err := e.JoinCard(t.Context(), writer, "s", ids[c.card])
			if c.want != nil {
				wantErr(t, err, c.want)
				if got := shape(t, e, planKey); got != "root(a(a1) b(b1 b2) c)" {
					t.Fatalf("outline after refusal = %s", got)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := shape(t, e, planKey); got != c.outline {
				t.Fatalf("outline = %s, want %s", got, c.outline)
			}
			if got := firstChildBody(t, e); got != "a body\n\nb\n\nb body" {
				t.Fatalf("joined body = %q", got)
			}
		})
	}
}

func TestAddCardTree(t *testing.T) {
	node := func(title string, children ...skills.CardNode) skills.CardNode {
		return skills.CardNode{Title: title, Children: children}
	}
	many := make([]skills.CardNode, skills.MaxCardTreeNodes+1)
	for i := range many {
		many[i] = node("n")
	}
	cases := []struct {
		name     string
		parent   string
		position int
		nodes    []skills.CardNode
		want     error
		outline  string
	}{
		{"nested at a position", "root", 1, []skills.CardNode{node("x", node("x1"), node("x2")), node("y")}, nil, "root(a(a1) x(x1 x2) y b c)"},
		{"second root", "", 0, []skills.CardNode{node("x")}, skills.ErrInvalid, ""},
		{"invalid nested node", "root", 0, []skills.CardNode{node("x", node(""))}, skills.ErrInvalid, ""},
		{"too many nodes", "root", 0, many, skills.ErrInvalid, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e, _ := newEngine(t)
			ids := cardTree(t, e)
			_, err := e.AddCardTree(t.Context(), writer, "s", planKey, ids[c.parent], c.position, c.nodes)
			want := c.outline
			if c.want != nil {
				wantErr(t, err, c.want)
				want = "root(a(a1) b c)"
			} else if err != nil {
				t.Fatal(err)
			}
			if got := shape(t, e, planKey); got != want {
				t.Fatalf("outline = %s, want %s", got, want)
			}
		})
	}
	e, _ := newEngine(t)
	must(e.CreateSpec(t.Context(), writer, skills.SpecInput{Name: "s", Title: "T"}))
	must(e.AddCardTree(t.Context(), writer, "s", planKey, 0, 0, []skills.CardNode{node("root", node("a"))}))
	if got := shape(t, e, planKey); got != "root(a)" {
		t.Fatalf("root tree = %s", got)
	}
}

func TestPublishOutline(t *testing.T) {
	e, _ := newEngine(t)
	ids := cardTree(t, e)
	ctx := t.Context()
	must(e.PutDoc(ctx, writer, "s", skills.DocInput{Kind: skills.DocResearch, Body: "v1"}))
	d := must(e.PublishOutline(ctx, writer, "s", planKey, nil, "n"))
	want := engine.Compile(must(e.Outline(ctx, writer, "s", planKey)))
	if d.Version != 1 || d.Body != want || d.Note != "n" {
		t.Fatalf("published = v%d %q %q, want v1 %q", d.Version, d.Body, d.Note, want)
	}
	_, err := e.PublishOutline(ctx, writer, "s", skills.CardKey{Kind: skills.DocRetro}, nil, "")
	wantErr(t, err, skills.ErrInvalid)
	setBody(t, e, ids["a"], strings.Repeat("x", skills.MaxBody))
	_, err = e.PublishOutline(ctx, writer, "s", planKey, nil, "")
	wantErr(t, err, skills.ErrInvalid)
}

func TestPublishImplPlanHeader(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	must(e.CreateSpec(ctx, writer, skills.SpecInput{Name: "s", Title: "T"}))
	key := skills.CardKey{Kind: skills.DocImplPlan}
	must(e.AddCard(ctx, writer, "s", skills.CardInput{Kind: skills.DocImplPlan, Title: "steps"}))
	_, err := e.PublishOutline(ctx, writer, "s", key, nil, "")
	wantErr(t, err, skills.ErrInvalid)
	header := &skills.ImplPlan{Goal: "g"}
	must(e.PublishOutline(ctx, writer, "s", key, header, ""))
	if d := must(e.PublishOutline(ctx, writer, "s", key, nil, "")); d.Version != 2 || d.ImplPlan.Goal != "g" {
		t.Fatalf("second publish = v%d %+v, want v2 reusing the header", d.Version, d.ImplPlan)
	}
}

func TestReviewAutoPublishesChangedTrees(t *testing.T) {
	e, _ := newEngine(t)
	ids := cardTree(t, e)
	ctx := t.Context()
	for _, topic := range []string{"x", "y"} {
		key := skills.CardKey{Kind: skills.DocResearch, Topic: topic}
		must(e.AddCard(ctx, writer, "s", skills.CardInput{Kind: skills.DocResearch, Topic: topic, Title: topic}))
		must(e.PublishOutline(ctx, writer, "s", key, nil, ""))
	}
	must(e.PublishOutline(ctx, writer, "s", planKey, nil, ""))
	setBody(t, e, ids["a"], "changed")
	must(e.AddCard(ctx, writer, "s", skills.CardInput{Kind: skills.DocRetro, Title: "retro"}))
	must(e.UpdateSpec(ctx, writer, "s", status(skills.SpecReview)))
	versions := map[skills.DocKind]string{}
	for _, k := range skills.DocKinds {
		for _, m := range must(e.ListDocs(ctx, writer, "s", k)) {
			versions[k] += fmt.Sprintf("v%d:%s ", m.Version, m.Note)
		}
	}
	want := map[skills.DocKind]string{
		skills.DocPlan:     "v2:auto publish on review v1: ",
		skills.DocResearch: "v2: v1: ",
		skills.DocRetro:    "v1:auto publish on review ",
	}
	if fmt.Sprint(versions) != fmt.Sprint(want) {
		t.Fatalf("versions = %q, want %q", versions, want)
	}
}

func TestReviewRefusedWithoutImplPlanHeader(t *testing.T) {
	e, _ := newEngine(t)
	cardTree(t, e)
	ctx := t.Context()
	must(e.AddCard(ctx, writer, "s", skills.CardInput{Kind: skills.DocImplPlan, Title: "steps"}))
	_, err := e.UpdateSpec(ctx, writer, "s", status(skills.SpecReview))
	wantErr(t, err, skills.ErrInvalid)
	if !strings.Contains(err.Error(), "impl_plan tree") {
		t.Fatalf("error %q does not name the tree", err)
	}
	v := must(e.GetSpec(ctx, writer, "s"))
	if v.Spec.Status != skills.SpecDraft || len(v.Docs) != 0 {
		t.Fatalf("after refusal: status %s, docs %v, want draft and none", v.Spec.Status, v.Docs)
	}
}

// A plan pasted as one card, like a migrated document, splits at its headings.
func TestExplodeCardSplitsBodyAtHeadings(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	ids := cardTree(t, e)
	body := "Research first.\n\n## Goal\n\nShip.\n\n## Phases\n\n```mermaid\n# not a heading\n```\n\n### Phase 1\n\nVAP.\n\n#### 1a\n\nWarn then Deny.\n"
	must(e.UpdateCard(ctx, writer, "s", ids["b"], skills.CardPatch{Body: &body}))
	added := must(e.ExplodeCard(ctx, writer, "s", ids["b"], 3))
	if len(added) != 3 {
		t.Fatalf("added = %+v", added)
	}
	if got, want := shape(t, e, planKey), "root(a(a1) b(Goal Phases(Phase 1)) c)"; got != want {
		t.Errorf("shape = %s, want %s", got, want)
	}
	b := must(e.Outline(ctx, writer, "s", planKey))[0].Children[1]
	if b.Body != "Research first." || b.Children[1].Children[0].Body != "VAP.\n\n#### 1a\n\nWarn then Deny." {
		t.Errorf("bodies: b %q phase 1 %q", b.Body, b.Children[1].Children[0].Body)
	}
	_, err := e.ExplodeCard(ctx, writer, "s", ids["c"], 0)
	wantErr(t, err, skills.ErrInvalid)
}

// Exploding a card that already has children appends the new cards after them.
func TestExplodeCardAppendsAfterChildrenAndRecordsEvent(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	ids := cardTree(t, e)
	setBody(t, e, ids["a"], "Intro.\n\n## X\n\nx body\n\n## Y\n\ny body\n")
	added := must(e.ExplodeCard(ctx, writer, "s", ids["a"], 0))
	if len(added) != 2 || added[0].Title != "X" || added[1].Title != "Y" {
		t.Fatalf("added = %+v", added)
	}
	if got, want := shape(t, e, planKey), "root(a(a1 X Y) b c)"; got != want {
		t.Errorf("shape = %s, want %s", got, want)
	}
	var ops []string
	for _, ev := range must(e.History(ctx, writer, skills.HistoryFilter{Spec: "s"})) {
		if ev.Kind == skills.EvCardChanged && ev.Detail["op"] == "explode" {
			ops = append(ops, ev.Detail["card"]+" "+ev.Detail["kind"])
		}
	}
	if want := []string{fmt.Sprint(ids["a"]) + " plan"}; fmt.Sprint(ops) != fmt.Sprint(want) {
		t.Errorf("explode events = %q, want %q", ops, want)
	}
}
