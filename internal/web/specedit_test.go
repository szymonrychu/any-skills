package web_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/szymonrychu/any-skills/internal/skills"
)

type editService struct {
	skills.Service
	status    skills.SpecStatus
	created   skills.SpecInput
	patch     skills.SpecPatch
	approved  skills.ApprovalInput
	updateErr error
}

func (f *editService) CreateSpec(_ context.Context, _ skills.Principal, in skills.SpecInput) (skills.Spec, error) {
	f.created = in
	return skills.Spec{Name: in.Name}, nil
}

func (f *editService) GetSpec(_ context.Context, _ skills.Principal, name string) (skills.SpecView, error) {
	return skills.SpecView{Spec: skills.Spec{Name: name, Title: "T", Status: f.status, Labels: []string{"a"}}}, nil
}

func (f *editService) UpdateSpec(_ context.Context, _ skills.Principal, name string, p skills.SpecPatch) (skills.Spec, error) {
	f.patch = p
	return skills.Spec{Name: name}, f.updateErr
}

func (f *editService) Approve(_ context.Context, _ skills.Principal, _ string, in skills.ApprovalInput) (skills.Approval, error) {
	f.approved = in
	return skills.Approval{}, nil
}

func (f *editService) ListApprovals(context.Context, skills.Principal, string) ([]skills.Approval, error) {
	return []skills.Approval{{Verdict: skills.VerdictReject, By: "bob", Note: "<i>no</i>"}}, nil
}

// post sends a same-origin form with a matching CSRF cookie and field unless
// csrf is empty.
func post(t *testing.T, u string, form url.Values, csrf string) (*http.Response, string) {
	t.Helper()
	if csrf != "" {
		form.Set("csrf", csrf)
	}
	req, _ := http.NewRequest(http.MethodPost, u, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if csrf != "" {
		req.AddCookie(&http.Cookie{Name: "anyskills_csrf", Value: csrf})
	}
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func TestCreateSpecFormPostsAndRedirects(t *testing.T) {
	f := &editService{}
	base := start(t, f, local())
	_, body := get(t, base+"/specs/new")
	wantAll(t, body, `action="/specs"`, `name="csrf"`)
	resp, _ := post(t, base+"/specs", url.Values{"name": {"beta"}, "title": {"Beta"}, "labels": {"x, y"}}, "tok")
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/specs/beta" {
		t.Fatalf("post = %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	if f.created.Name != "beta" || f.created.Title != "Beta" || strings.Join(f.created.Labels, "|") != "x|y" {
		t.Errorf("created %+v", f.created)
	}
}

func TestPostWithoutCSRFIsRejected(t *testing.T) {
	f := &editService{status: skills.SpecReview}
	base := start(t, f, local())
	form := url.Values{"name": {"b"}, "title": {"B"}, "status": {"draft"}, "verdict": {"approve"}}
	for _, p := range []string{"/specs", "/specs/alpha", "/specs/alpha/status", "/specs/alpha/approvals"} {
		if resp, _ := post(t, base+p, form, ""); resp.StatusCode != http.StatusForbidden {
			t.Errorf("POST %s without token = %d, want 403", p, resp.StatusCode)
		}
	}
	if f.created.Name != "" || f.patch.Status != nil || f.approved.Verdict != "" {
		t.Errorf("service was called: %+v %+v %+v", f.created, f.patch, f.approved)
	}
}

func TestStatusButtonsOnlyAllowedTargets(t *testing.T) {
	f := &editService{status: skills.SpecReview}
	base := start(t, f, local())
	_, body := get(t, base+"/specs/alpha/edit")
	wantAll(t, body, `value="draft"`, `value="archived"`)
	if strings.Contains(body, `value="approved"`) || strings.Contains(body, `value="done"`) {
		t.Errorf("review page offers a forbidden target:\n%s", body)
	}
	resp, _ := post(t, base+"/specs/alpha/status", url.Values{"status": {"draft"}}, "tok")
	if resp.StatusCode != http.StatusSeeOther || f.patch.Status == nil || *f.patch.Status != skills.SpecDraft {
		t.Errorf("status post = %d patch %+v", resp.StatusCode, f.patch)
	}
}

func TestUpdateSpecSendsTitleAndLabels(t *testing.T) {
	f := &editService{}
	base := start(t, f, local())
	resp, _ := post(t, base+"/specs/alpha", url.Values{"title": {"New"}, "labels": {"p,q"}}, "tok")
	if resp.StatusCode != http.StatusSeeOther || f.patch.Title == nil || *f.patch.Title != "New" || len(*f.patch.Labels) != 2 {
		t.Errorf("update = %d patch %+v", resp.StatusCode, f.patch)
	}
}

func TestApproveFormCallsApprove(t *testing.T) {
	f := &editService{status: skills.SpecReview}
	base := start(t, f, local())
	_, body := get(t, base+"/specs/alpha/approvals")
	wantAll(t, body, `name="verdict"`, "reject by bob", "&lt;i&gt;no&lt;/i&gt;")
	resp, _ := post(t, base+"/specs/alpha/approvals", url.Values{"verdict": {"approve"}, "note": {"ok"}}, "tok")
	if resp.StatusCode != http.StatusSeeOther || f.approved.Verdict != skills.VerdictApprove || f.approved.Note != "ok" {
		t.Errorf("approve = %d %+v", resp.StatusCode, f.approved)
	}
	f.status = skills.SpecDraft
	if _, body := get(t, base+"/specs/alpha/approvals"); strings.Contains(body, `name="verdict"`) {
		t.Errorf("approval form shown outside review:\n%s", body)
	}
}

func TestConflictRerendersWithMessage(t *testing.T) {
	f := &editService{status: skills.SpecDraft, updateErr: fmt.Errorf("%w: spec cannot go from draft to done", skills.ErrConflict)}
	base := start(t, f, local())
	resp, body := post(t, base+"/specs/alpha/status", url.Values{"status": {"done"}}, "tok")
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("status %d, want 409", resp.StatusCode)
	}
	wantAll(t, body, `class="err"`, "spec cannot go from draft to done", `name="title"`)
	f.updateErr = fmt.Errorf("%w: title is empty", skills.ErrInvalid)
	if resp, body := post(t, base+"/specs/alpha", url.Values{"title": {""}}, "tok"); resp.StatusCode != http.StatusBadRequest || !strings.Contains(body, "title is empty") {
		t.Errorf("invalid = %d\n%s", resp.StatusCode, body)
	}
	f.updateErr = skills.ErrForbidden
	if resp, _ := post(t, base+"/specs/alpha", url.Values{"title": {"x"}}, "tok"); resp.StatusCode != http.StatusForbidden {
		t.Errorf("forbidden = %d", resp.StatusCode)
	}
}
