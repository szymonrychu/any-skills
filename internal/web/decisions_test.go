package web_test

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// decisionService serves spec alpha (S-1) with a plan that places decisions.
type decisionService struct {
	outlineService
	decisions []skills.Decision
	decideErr error
	decided   []string
	status    skills.SpecStatus
	body      string
}

func (f *decisionService) GetSpec(_ context.Context, _ skills.Principal, name string) (skills.SpecView, error) {
	if name != "alpha" && name != "S-1" {
		return skills.SpecView{}, skills.ErrNotFound
	}
	return skills.SpecView{Spec: skills.Spec{ID: 1, Name: "alpha", Title: "A", Status: f.status},
		Docs: []skills.DocMeta{{Spec: "alpha", Kind: skills.DocPlan, Version: 3}}}, nil
}

func (f *decisionService) GetDoc(_ context.Context, _ skills.Principal, spec string, kind skills.DocKind, _ int) (skills.Document, error) {
	return skills.Document{DocMeta: skills.DocMeta{Spec: spec, Kind: kind, Version: 3}, Body: f.body}, nil
}

func (f *decisionService) ListApprovals(context.Context, skills.Principal, string) ([]skills.Approval, error) {
	return nil, nil
}

func (f *decisionService) ListDecisions(_ context.Context, _ skills.Principal, fl skills.DecisionFilter) ([]skills.Decision, error) {
	if fl.Spec != "alpha" {
		return nil, nil
	}
	var out []skills.Decision
	for _, d := range f.decisions {
		if fl.Open == nil || *fl.Open == d.Open() {
			out = append(out, d)
		}
	}
	return out, nil
}

func (f *decisionService) Decide(_ context.Context, _ skills.Principal, id int64, in skills.DecideInput) (skills.Decision, error) {
	f.decided = append(f.decided, strings.Join([]string{itoa(id), itoa(int64(*in.Chosen)), in.Note}, "|"))
	return skills.Decision{ID: id}, f.decideErr
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func newDecisionService() *decisionService {
	at := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	return &decisionService{
		status: skills.SpecReview,
		body:   "Intro **text**.\n\n[[decision:1]]\n\nMiddle.\n\n[[decision:2]]\n\n[[decision:99]]\n",
		decisions: []skills.Decision{
			{ID: 1, Spec: "alpha", Question: "Which <b>image</b>?", Options: []string{"own", "existing"}, Recommended: 0, Chosen: -1, Note: "context note"},
			{ID: 2, Spec: "alpha", Question: "Who answers?", Options: []string{"writers", "approvers"}, Recommended: 0, Chosen: 1,
				Note: "kept <i>note</i>", DecidedBy: "owner", DecidedAt: &at},
		},
		outlineService: outlineService{tree: []skills.OutlineNode{node(1, "Root", "Before.\n\n[[decision:1]]")}},
	}
}

func TestPublishedDocShowsDecisionsAtTheirMarkers(t *testing.T) {
	f := newDecisionService()
	_, body := get(t, start(t, f, local())+"/specs/alpha/docs/plan")
	wantAll(t, body, "<strong>text</strong>", "Decision 1", "Which &lt;b&gt;image&lt;/b&gt;?", `name="chosen" value="0"`, `name="chosen" value="1"`,
		`action="/specs/alpha/decisions/1"`, `value="context note"`, "recommended",
		"Decision 2", "approvers", "kept &lt;i&gt;note&lt;/i&gt;", "owner", "2026-12-14", "Change answer", "[[decision:99]]")
	if strings.Contains(body, "[[decision:1]]") || strings.Contains(body, "<b>image</b>") {
		t.Errorf("marker left in or question not escaped:\n%s", body)
	}
	if i, j := strings.Index(body, "Decision 1"), strings.Index(body, "Middle."); i > j {
		t.Errorf("decision 1 is not before the text that follows its marker")
	}
}

func TestOutlineDocumentViewShowsDecisions(t *testing.T) {
	f := newDecisionService()
	_, body := get(t, start(t, f, local())+"/specs/alpha/outline/plan/doc")
	wantAll(t, body, "Before.", "Decision 1", `action="/specs/alpha/decisions/1"`)
	if strings.Contains(body, "[[decision:1]]") {
		t.Errorf("marker left in:\n%s", body)
	}
}

func TestReviewPageListsOpenThenAnsweredAndKeepsApproval(t *testing.T) {
	f := newDecisionService()
	_, body := get(t, start(t, f, local())+"/specs/S-1/approvals")
	wantAll(t, body, "1 open decision", `href="/specs/alpha/docs/plan?version=3"`, `action="/specs/alpha/decisions/1"`, "Decision 2", `name="verdict"`)
	if i, j := strings.Index(body, "Decision 1"), strings.Index(body, "Decision 2"); i < 0 || j < 0 || i > j {
		t.Errorf("open decision does not come before the answered one")
	}
}

func TestSpecPageButtonCountsOpenDecisions(t *testing.T) {
	f := newDecisionService()
	_, body := get(t, start(t, f, local())+"/specs/alpha")
	wantAll(t, body, "Review (1 open decision)")
	f.decisions = f.decisions[1:]
	_, body = get(t, start(t, f, local())+"/specs/alpha")
	if strings.Contains(body, "open decision") {
		t.Errorf("count shown with nothing open:\n%s", body)
	}
}

func TestAnsweringCallsDecideAndReturnsToThePage(t *testing.T) {
	f := newDecisionService()
	base := start(t, f, local())
	resp, _ := post(t, base+"/specs/alpha/decisions/1", url.Values{"chosen": {"1"}, "note": {"confirmed"}, "back": {"/specs/alpha/docs/plan?version=3"}}, "tok")
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/specs/alpha/docs/plan?version=3#decision-1" {
		t.Errorf("answer = %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	if len(f.decided) != 1 || f.decided[0] != "1|1|confirmed" {
		t.Errorf("Decide calls = %v", f.decided)
	}
}

func TestAnsweringRefusals(t *testing.T) {
	for _, tc := range []struct {
		name string
		path string
		form url.Values
		csrf string
		code int
	}{
		{"missing CSRF token", "/specs/alpha/decisions/1", url.Values{"chosen": {"0"}}, "", http.StatusForbidden},
		{"decision of another spec", "/specs/other/decisions/1", url.Values{"chosen": {"0"}}, "tok", http.StatusNotFound},
		{"unknown decision", "/specs/alpha/decisions/77", url.Values{"chosen": {"0"}}, "tok", http.StatusNotFound},
		{"no choice", "/specs/alpha/decisions/1", url.Values{"note": {"x"}}, "tok", http.StatusBadRequest},
		{"choice is not a number", "/specs/alpha/decisions/1", url.Values{"chosen": {"first"}}, "tok", http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newDecisionService()
			resp, _ := post(t, start(t, f, local())+tc.path, tc.form, tc.csrf)
			if resp.StatusCode != tc.code || len(f.decided) != 0 {
				t.Errorf("status %d (want %d), Decide calls %v", resp.StatusCode, tc.code, f.decided)
			}
		})
	}
}

func TestAnsweringIgnoresForeignReturnAddress(t *testing.T) {
	for _, back := range []string{"https://evil.example.com/x", "//evil.example.com", ""} {
		f := newDecisionService()
		resp, _ := post(t, start(t, f, local())+"/specs/alpha/decisions/1", url.Values{"chosen": {"0"}, "back": {back}}, "tok")
		if got := resp.Header.Get("Location"); got != "/specs/alpha/approvals#decision-1" {
			t.Errorf("back %q: redirect to %q", back, got)
		}
	}
}

func TestAnsweringWithoutTheWriteRoleIsForbidden(t *testing.T) {
	f := newDecisionService()
	f.decideErr = skills.ErrForbidden
	resp, body := post(t, start(t, f, local())+"/specs/alpha/decisions/1", url.Values{"chosen": {"0"}}, "tok")
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(body, "forbidden") {
		t.Errorf("status %d body %s", resp.StatusCode, body)
	}
}

func TestMarkerOfAReplacedDecisionShowsTheNewestOne(t *testing.T) {
	f := newDecisionService()
	f.body = "[[decision:11]]\n"
	f.decisions = []skills.Decision{
		{ID: 11, Spec: "alpha", Question: "Old question?", Options: []string{"a", "b"}, Chosen: -1, ReplacedBy: 15},
		{ID: 15, Spec: "alpha", Question: "New question?", Options: []string{"a", "b"}, Chosen: -1},
	}
	_, body := get(t, start(t, f, local())+"/specs/alpha/docs/plan")
	wantAll(t, body, "Decision 15", "New question?", "replaces decision 11", `action="/specs/alpha/decisions/15"`)
	if strings.Contains(body, "Old question?") || strings.Contains(body, `decisions/11"`) {
		t.Errorf("the replaced decision is shown:\n%s", body)
	}
}

func TestMarkerOfAWithdrawnDecisionShowsNoForm(t *testing.T) {
	f := newDecisionService()
	f.body = "[[decision:12]]\n"
	f.decisions = []skills.Decision{{ID: 12, Spec: "alpha", Question: "Dropped?", Options: []string{"a", "b"}, Chosen: -1, Withdrawn: true}}
	_, body := get(t, start(t, f, local())+"/specs/alpha/docs/plan")
	wantAll(t, body, "Decision 12", "withdrawn", "Dropped?")
	if strings.Contains(body, "<form") {
		t.Errorf("a withdrawn decision has a form:\n%s", body)
	}
}

func TestReviewPageListsRetiredDecisionsApart(t *testing.T) {
	f := newDecisionService()
	f.decisions = append(f.decisions,
		skills.Decision{ID: 5, Spec: "alpha", Question: "Replaced one?", Options: []string{"a", "b"}, Chosen: -1, ReplacedBy: 1},
		skills.Decision{ID: 6, Spec: "alpha", Question: "Withdrawn one?", Options: []string{"a", "b"}, Chosen: -1, Withdrawn: true})
	_, body := get(t, start(t, f, local())+"/specs/alpha/approvals")
	wantAll(t, body, "1 open decision", "Replaced one?", "replaced by decision 1", "Withdrawn one?", "withdrawn")
	if strings.Contains(body, `decisions/5"`) || strings.Contains(body, `decisions/6"`) {
		t.Errorf("a retired decision has an answer form:\n%s", body)
	}
}
