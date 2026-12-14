package web_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/szymonrychu/any-sdd/internal/sdd"
)

type editService struct {
	sdd.Service
	status    sdd.SpecStatus
	created   sdd.SpecInput
	patch     sdd.SpecPatch
	approved  sdd.ApprovalInput
	updateErr error
}

func (f *editService) CreateSpec(_ context.Context, _ sdd.Principal, in sdd.SpecInput) (sdd.Spec, error) {
	f.created = in
	return sdd.Spec{Name: in.Name}, nil
}

func (f *editService) GetSpec(_ context.Context, _ sdd.Principal, name string) (sdd.SpecView, error) {
	return sdd.SpecView{Spec: sdd.Spec{Name: name, Title: "T", Status: f.status, Labels: []string{"a"}}}, nil
}

func (f *editService) UpdateSpec(_ context.Context, _ sdd.Principal, name string, p sdd.SpecPatch) (sdd.Spec, error) {
	f.patch = p
	return sdd.Spec{Name: name}, f.updateErr
}

func (f *editService) Approve(_ context.Context, _ sdd.Principal, _ string, in sdd.ApprovalInput) (sdd.Approval, error) {
	f.approved = in
	return sdd.Approval{}, nil
}

func (f *editService) ListApprovals(context.Context, sdd.Principal, string) ([]sdd.Approval, error) {
	return []sdd.Approval{{Verdict: sdd.VerdictReject, By: "bob", Note: "<i>no</i>"}}, nil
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
		req.AddCookie(&http.Cookie{Name: "anysdd_csrf", Value: csrf})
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
	f := &editService{status: sdd.SpecReview}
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
	f := &editService{status: sdd.SpecReview}
	base := start(t, f, local())
	_, body := get(t, base+"/specs/alpha/edit")
	wantAll(t, body, `value="draft"`, `value="archived"`)
	if strings.Contains(body, `value="approved"`) || strings.Contains(body, `value="done"`) {
		t.Errorf("review page offers a forbidden target:\n%s", body)
	}
	resp, _ := post(t, base+"/specs/alpha/status", url.Values{"status": {"draft"}}, "tok")
	if resp.StatusCode != http.StatusSeeOther || f.patch.Status == nil || *f.patch.Status != sdd.SpecDraft {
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
	f := &editService{status: sdd.SpecReview}
	base := start(t, f, local())
	_, body := get(t, base+"/specs/alpha/approvals")
	wantAll(t, body, `name="verdict"`, "reject by bob", "&lt;i&gt;no&lt;/i&gt;")
	resp, _ := post(t, base+"/specs/alpha/approvals", url.Values{"verdict": {"approve"}, "note": {"ok"}}, "tok")
	if resp.StatusCode != http.StatusSeeOther || f.approved.Verdict != sdd.VerdictApprove || f.approved.Note != "ok" {
		t.Errorf("approve = %d %+v", resp.StatusCode, f.approved)
	}
	f.status = sdd.SpecDraft
	if _, body := get(t, base+"/specs/alpha/approvals"); strings.Contains(body, `name="verdict"`) {
		t.Errorf("approval form shown outside review:\n%s", body)
	}
}

func TestConflictRerendersWithMessage(t *testing.T) {
	f := &editService{status: sdd.SpecDraft, updateErr: fmt.Errorf("%w: spec cannot go from draft to done", sdd.ErrConflict)}
	base := start(t, f, local())
	resp, body := post(t, base+"/specs/alpha/status", url.Values{"status": {"done"}}, "tok")
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("status %d, want 409", resp.StatusCode)
	}
	wantAll(t, body, `class="err"`, "spec cannot go from draft to done", `name="title"`)
	f.updateErr = fmt.Errorf("%w: title is empty", sdd.ErrInvalid)
	if resp, body := post(t, base+"/specs/alpha", url.Values{"title": {""}}, "tok"); resp.StatusCode != http.StatusBadRequest || !strings.Contains(body, "title is empty") {
		t.Errorf("invalid = %d\n%s", resp.StatusCode, body)
	}
	f.updateErr = sdd.ErrForbidden
	if resp, _ := post(t, base+"/specs/alpha", url.Values{"title": {"x"}}, "tok"); resp.StatusCode != http.StatusForbidden {
		t.Errorf("forbidden = %d", resp.StatusCode)
	}
}
