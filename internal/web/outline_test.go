package web_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/szymonrychu/any-skills/internal/skills"
)

type outlineService struct {
	docService
	tree      []skills.OutlineNode
	key       skills.CardKey
	header    *skills.ImplPlan
	note      string
	published int
}

func (f *outlineService) Outline(_ context.Context, _ skills.Principal, _ string, key skills.CardKey) ([]skills.OutlineNode, error) {
	f.key = key
	return f.tree, nil
}

func (f *outlineService) PublishOutline(_ context.Context, _ skills.Principal, _ string, key skills.CardKey, header *skills.ImplPlan, note string) (skills.Document, error) {
	f.key, f.header, f.note, f.published = key, header, note, f.published+1
	return skills.Document{DocMeta: skills.DocMeta{Version: 4}}, nil
}

func node(id int, title, body string, kids ...skills.OutlineNode) skills.OutlineNode {
	return skills.OutlineNode{Card: skills.Card{ID: id, Title: title, Body: body}, Children: kids}
}

func TestOutlineDocRendersEachCardWithLink(t *testing.T) {
	f := &outlineService{tree: []skills.OutlineNode{
		node(1, "Root <b>idea</b>", "## sub heading\n\n<script>alert(1)</script>\n\n**bold** text",
			node(2, "Child", "child body")),
	}}
	base := start(t, f, local())
	resp, body := get(t, base+"/specs/alpha/outline/research/doc?topic=a+b")
	if resp.StatusCode != 200 {
		t.Fatalf("status %d", resp.StatusCode)
	}
	wantAll(t, body, "<h1>Root &lt;b&gt;idea&lt;/b&gt;</h1>", "<h2>Child</h2>", "<h2>sub heading</h2>", "<strong>bold</strong>",
		`href="/specs/alpha/outline/research?card=1&amp;topic=a&#43;b"`, `href="/specs/alpha/outline/research?card=2&amp;topic=a&#43;b"`)
	if strings.Contains(body, "<script>alert") {
		t.Errorf("raw script not dropped:\n%s", body)
	}
	if f.key != (skills.CardKey{Kind: skills.DocResearch, Topic: "a b"}) {
		t.Errorf("key %+v", f.key)
	}
}

func TestOutlinePublishPostsAndRedirects(t *testing.T) {
	tests := []struct {
		name   string
		kind   string
		form   url.Values
		header *skills.ImplPlan
	}{
		{"plan has no header", "plan", url.Values{"note": {"n1"}, "goal": {"ignored"}}, nil},
		{"impl_plan header", "impl_plan", url.Values{"note": {"n1"}, "goal": {"g"}, "tech_stack": {"go"}, "constraints": {"c1\n\nc2"}},
			&skills.ImplPlan{Goal: "g", TechStack: "go", Constraints: []string{"c1", "c2"}}},
		{"impl_plan empty header reuses latest", "impl_plan", url.Values{"note": {"n1"}}, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := &outlineService{}
			base := start(t, f, local())
			tc.form.Set("csrf", "t")
			resp := postDoc(t, base+"/specs/alpha/outline/"+tc.kind+"/publish", tc.form, "t")
			if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/specs/alpha/docs/"+tc.kind+"?version=4" {
				t.Fatalf("status %d location %q", resp.StatusCode, resp.Header.Get("Location"))
			}
			if f.published != 1 || f.note != "n1" || f.key.Kind != skills.DocKind(tc.kind) {
				t.Errorf("publish %d note %q key %+v", f.published, f.note, f.key)
			}
			if (f.header == nil) != (tc.header == nil) || (tc.header != nil && (f.header.Goal != tc.header.Goal || f.header.TechStack != tc.header.TechStack || strings.Join(f.header.Constraints, ",") != strings.Join(tc.header.Constraints, ","))) {
				t.Errorf("header %+v, want %+v", f.header, tc.header)
			}
		})
	}
}

func TestOutlinePublishNeedsCSRF(t *testing.T) {
	f := &outlineService{}
	resp := postDoc(t, start(t, f, local())+"/specs/alpha/outline/plan/publish", url.Values{"note": {"x"}}, "t")
	if resp.StatusCode == http.StatusSeeOther || f.published != 0 {
		t.Errorf("status %d published %d", resp.StatusCode, f.published)
	}
}

func TestOutlineDocPrefillsImplPlanHeader(t *testing.T) {
	base := start(t, &outlineService{}, local())
	_, body := get(t, base+"/specs/alpha/outline/impl_plan/doc")
	wantAll(t, body, `value="ship it"`, "c1\nc2</textarea>", `action="/specs/alpha/outline/impl_plan/publish"`, `name="csrf"`)
}

type cardOpService struct {
	outlineService
	calls   []string
	moveErr error
}

func (f *cardOpService) rec(format string, a ...any) {
	f.calls = append(f.calls, fmt.Sprintf(format, a...))
}

func (f *cardOpService) AddCard(_ context.Context, _ skills.Principal, _ string, in skills.CardInput) (skills.Card, error) {
	f.key = skills.CardKey{Kind: in.Kind, Topic: in.Topic}
	f.rec("add %d@%d %s", in.Parent, in.Position, in.Title)
	return skills.Card{ID: 99}, nil
}

func (f *cardOpService) MoveCard(_ context.Context, _ skills.Principal, _ string, id, parent, position int) (skills.Card, error) {
	f.rec("move %d to %d@%d", id, parent, position)
	return skills.Card{ID: id}, f.moveErr
}

func (f *cardOpService) DeleteCard(_ context.Context, _ skills.Principal, _ string, id int) error {
	f.rec("delete %d", id)
	return nil
}

func (f *cardOpService) SplitCard(_ context.Context, _ skills.Principal, _ string, id, at int, title string) (skills.Card, error) {
	f.rec("split %d at %d %s", id, at, title)
	return skills.Card{ID: 98}, nil
}

func (f *cardOpService) ExplodeCard(_ context.Context, _ skills.Principal, _ string, id, level int) ([]skills.Card, error) {
	f.rec("explode %d level %d", id, level)
	return []skills.Card{{ID: 97}}, nil
}

func (f *cardOpService) JoinCard(_ context.Context, _ skills.Principal, _ string, id int) (skills.Card, error) {
	f.rec("join %d", id)
	return skills.Card{ID: 7}, nil
}

func (f *cardOpService) UpdateCard(_ context.Context, _ skills.Principal, _ string, id int, patch skills.CardPatch) (skills.Card, error) {
	f.rec("update %d %s/%s", id, *patch.Title, *patch.Body)
	return skills.Card{ID: id}, nil
}

// tree: 1 root; children 2 (child 5, 6), 3, 4.
func opTree() []skills.OutlineNode {
	n := func(id int, kids ...skills.OutlineNode) skills.OutlineNode {
		return node(id, fmt.Sprintf("T%d", id), "", kids...)
	}
	tree := []skills.OutlineNode{n(1, n(2, n(5), n(6)), n(3), n(4))}
	var fix func(ns []skills.OutlineNode, parent int)
	fix = func(ns []skills.OutlineNode, parent int) {
		for i := range ns {
			ns[i].Parent, ns[i].Position = parent, i
			fix(ns[i].Children, ns[i].ID)
		}
	}
	fix(tree, 0)
	return tree
}

func TestOutlineTreeTrailLinesAndZoom(t *testing.T) {
	base := start(t, &outlineService{tree: opTree()}, local())
	tests := []struct {
		name, query string
		want        []string
	}{
		{"trail to a leaf, other first-level branches dimmed", "?card=5", []string{
			`class="tree cols-3"`, `class="ol-card trail" id="card-1"`, `class="ol-card trail" id="card-2"`,
			`class="ol-card active" id="card-5" data-id="5" data-parent="2" data-position="0"`,
			`<li class="t-node hot">` + "\n" + `<article class="ol-card trail" id="card-2"`,
			`<li class="t-node hot">` + "\n" + `<article class="ol-card active" id="card-5"`,
			`<li class="t-node dim">` + "\n" + `<article class="ol-card" id="card-3"`,
			`id="form-indent"`, "delete branch", `action="/specs/alpha/outline/plan/card/add-child" class="ic add add-child"`,
		}},
		{"children of the active card are on the path", "?card=2", []string{
			`<li class="t-node hot pass">` + "\n" + `<article class="ol-card child" id="card-5"`,
			`<li class="t-node hot">` + "\n" + `<article class="ol-card child" id="card-6"`,
		}},
		{"path runs past earlier siblings", "?card=4", []string{
			`<li class="t-node pass dim">` + "\n" + `<article class="ol-card" id="card-2"`,
			`<li class="t-node pass dim">` + "\n" + `<article class="ol-card" id="card-3"`,
			`<li class="t-node hot">` + "\n" + `<article class="ol-card active" id="card-4"`,
		}},
		{"zoom shows one branch", "?zoom=2", []string{`id="card-2"`, `id="card-5"`, `name="zoom" value="2"`, "Show whole tree"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, body := get(t, base+"/specs/alpha/outline/plan"+tc.query)
			wantAll(t, body, tc.want...)
		})
	}
	_, body := get(t, base+"/specs/alpha/outline/plan?zoom=2")
	for _, gone := range []string{`id="card-1"`, `id="card-3"`} {
		if strings.Contains(body, gone) {
			t.Errorf("zoom shows %s", gone)
		}
	}
}

func TestOutlineEmptyTreeOffersRootForm(t *testing.T) {
	_, body := get(t, start(t, &outlineService{}, local())+"/specs/alpha/outline/plan")
	wantAll(t, body, `action="/specs/alpha/outline/plan/card/add-root"`, "Add root card")
}

func TestCardOpsCallServiceAndRedirect(t *testing.T) {
	tests := []struct {
		name, op string
		form     url.Values
		call     string
		loc      string
	}{
		{"add child appends", "add-child", url.Values{"id": {"2"}, "title": {"x"}}, "add 2@1073741824 x", "?card=99"},
		{"add sibling after", "add-sibling", url.Values{"id": {"3"}, "title": {"x"}}, "add 1@2 x", "?card=99"},
		{"move up", "up", url.Values{"id": {"3"}}, "move 3 to 1@0", "?card=3"},
		{"move down", "down", url.Values{"id": {"3"}}, "move 3 to 1@2", "?card=3"},
		{"indent under previous sibling as last child", "indent", url.Values{"id": {"3"}}, "move 3 to 2@2", "?card=3"},
		{"outdent right after the parent", "outdent", url.Values{"id": {"5"}}, "move 5 to 1@1", "?card=5"},
		{"split", "split", url.Values{"id": {"3"}, "at": {"4"}, "title": {"tail"}}, "split 3 at 4 tail", "?card=3"},
		{"join selects the previous sibling", "join", url.Values{"id": {"3"}}, "join 3", "?card=7"},
		{"delete selects the parent and keeps zoom", "delete", url.Values{"id": {"5"}, "zoom": {"2"}}, "delete 5", "?card=2&zoom=2"},
		{"drop moves to parent and position", "move", url.Values{"id": {"6"}, "parent": {"3"}, "position": {"0"}, "zoom": {"2"}}, "move 6 to 3@0", "?card=6&zoom=2"},
		{"drop as last child of the current parent clamps", "move", url.Values{"id": {"3"}, "parent": {"1"}, "position": {"3"}}, "move 3 to 1@2", "?card=3"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := &cardOpService{outlineService: outlineService{tree: opTree()}}
			tc.form.Set("csrf", "t")
			resp := postDoc(t, start(t, f, local())+"/specs/alpha/outline/plan/card/"+tc.op, tc.form, "t")
			if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/specs/alpha/outline/plan"+tc.loc {
				t.Fatalf("status %d location %q", resp.StatusCode, resp.Header.Get("Location"))
			}
			if len(f.calls) != 1 || f.calls[0] != tc.call {
				t.Errorf("calls %v, want %q", f.calls, tc.call)
			}
		})
	}
}

func TestCardOpTakesTopicFromPostBody(t *testing.T) {
	f := &cardOpService{outlineService: outlineService{tree: opTree()}}
	form := url.Values{"id": {"2"}, "title": {"x"}, "topic": {"a b"}, "csrf": {"t"}}
	resp := postDoc(t, start(t, f, local())+"/specs/alpha/outline/research/card/add-child", form, "t")
	if resp.StatusCode != http.StatusSeeOther || !strings.Contains(resp.Header.Get("Location"), "topic=a+b") && !strings.Contains(resp.Header.Get("Location"), "topic=a%20b") {
		t.Fatalf("status %d location %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	if want := (skills.CardKey{Kind: skills.DocResearch, Topic: "a b"}); f.key != want {
		t.Errorf("key %+v, want %+v", f.key, want)
	}
}

func TestCardIconAddOpensEditorOfNewCard(t *testing.T) {
	for _, op := range []string{"add-child", "add-sibling"} {
		t.Run(op, func(t *testing.T) {
			f := &cardOpService{outlineService: outlineService{tree: opTree()}}
			form := url.Values{"id": {"3"}, "title": {"New card"}, "then": {"edit"}, "zoom": {"2"}, "csrf": {"t"}}
			resp := postDoc(t, start(t, f, local())+"/specs/alpha/outline/plan/card/"+op, form, "t")
			if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/specs/alpha/outline/plan/cards/99/edit?zoom=2" {
				t.Fatalf("status %d location %q", resp.StatusCode, resp.Header.Get("Location"))
			}
		})
	}
}

func TestCardOpsRefuseImpossibleMoves(t *testing.T) {
	for _, tc := range []struct{ op, id string }{{"indent", "2"}, {"up", "2"}, {"down", "4"}, {"outdent", "2"}, {"up", "1"}} {
		t.Run(tc.op+tc.id, func(t *testing.T) {
			f := &cardOpService{outlineService: outlineService{tree: opTree()}}
			resp := postDoc(t, start(t, f, local())+"/specs/alpha/outline/plan/card/"+tc.op, url.Values{"id": {tc.id}, "csrf": {"t"}}, "t")
			if resp.StatusCode != http.StatusBadRequest || len(f.calls) != 0 {
				t.Errorf("status %d calls %v", resp.StatusCode, f.calls)
			}
		})
	}
}

func TestCardOpNeedsCSRF(t *testing.T) {
	f := &cardOpService{outlineService: outlineService{tree: opTree()}}
	resp := postDoc(t, start(t, f, local())+"/specs/alpha/outline/plan/card/delete", url.Values{"id": {"3"}}, "t")
	if resp.StatusCode == http.StatusSeeOther || len(f.calls) != 0 {
		t.Errorf("status %d calls %v", resp.StatusCode, f.calls)
	}
}

func TestOutlineKeyboardHooks(t *testing.T) {
	base := start(t, &outlineService{tree: opTree()}, local())
	_, body := get(t, base+"/specs/alpha/outline/plan?card=5")
	wantAll(t, body, `<script src="/static/outline.js"`, `id="outline"`, `aria-current="true" tabindex="0"`, `id="link-edit"`,
		`id="form-up"`, `id="form-down"`, `id="form-indent"`, `id="form-outdent"`, `id="ol-keys"`)
	resp, js := get(t, base+"/static/outline.js")
	if resp.StatusCode != 200 {
		t.Fatalf("outline.js status %d", resp.StatusCode)
	}
	wantAll(t, js, "form-up", "form-outdent", "link-edit")
}

func TestCardMoveIntoOwnBranchShowsConflict(t *testing.T) {
	f := &cardOpService{outlineService: outlineService{tree: opTree()},
		moveErr: fmt.Errorf("%w: card 2 cannot move under its own branch", skills.ErrConflict)}
	resp, body := post(t, start(t, f, local())+"/specs/alpha/outline/plan/card/move", url.Values{"id": {"2"}, "parent": {"5"}, "position": {"0"}}, "t")
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("status %d, want 409", resp.StatusCode)
	}
	wantAll(t, body, `class="err"`, "card 2 cannot move under its own branch")
}

func TestOutlineDragHooks(t *testing.T) {
	base := start(t, &outlineService{tree: opTree()}, local())
	_, body := get(t, base+"/specs/alpha/outline/plan?card=5")
	wantAll(t, body, `id="form-move"`, `action="/specs/alpha/outline/plan/card/move"`, `name="parent"`, `name="position"`,
		`id="card-1" data-id="1" data-parent="0" data-position="0" data-children-count="3">`,
		`id="card-2" data-id="2" data-parent="1" data-position="0" data-children-count="2" draggable="true"`)
}

func TestOutlineCardsShowTheWholeBody(t *testing.T) {
	long := strings.Repeat("A very long card title that must never be cut off ", 8)
	var paras []string
	for i := 1; i <= 12; i++ {
		paras = append(paras, fmt.Sprintf("Paragraph %d of the body %s end%d.", i, strings.Repeat("lorem ipsum ", 30), i))
	}
	url := "https://example.com/" + strings.Repeat("unbroken", 40)
	bodyText := strings.Join(paras, "\n\n") + "\n\n- item one\n- item two\n\n```\ncode line\n```\n\n" + url + "\n\nLast paragraph.\n\n[[decision:1]]"
	f := newDecisionService()
	f.tree = []skills.OutlineNode{node(1, long, bodyText)}
	_, page := get(t, start(t, f, local())+"/specs/alpha/outline/plan")
	for i := 1; i <= 12; i++ {
		wantAll(t, page, fmt.Sprintf("end%d.", i))
	}
	wantAll(t, page, strings.TrimSpace(long), "<li>item two</li>", "code line", url, "Last paragraph.", "Decision 1", "Which &lt;b&gt;image&lt;/b&gt;?", "existing")
	if strings.Contains(page, "[[decision:1]]") {
		t.Errorf("marker left raw in the card")
	}
}
