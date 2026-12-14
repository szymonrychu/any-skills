package web_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/szymonrychu/any-skills/internal/api"
	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/web"
)

type fakeService struct {
	skills.Service
	filter skills.SpecFilter
}

func (f *fakeService) ListSpecs(_ context.Context, _ skills.Principal, flt skills.SpecFilter) ([]skills.Spec, error) {
	f.filter = flt
	return []skills.Spec{{ID: 1, Name: "alpha", Title: "Alpha <b>spec</b>", Status: skills.SpecInProgress,
		Progress: &skills.Progress{Done: 1, Total: 4, Percent: 25}},
		{ID: 2, Name: "bravo", Title: "B", Status: skills.SpecDraft, Blocked: true},
		{ID: 3, Name: "charlie", Title: "C", Status: skills.SpecDone},
		{ID: 4, Name: "delta", Title: "D", Status: skills.SpecArchived, Blocked: true}}, nil
}

func (f *fakeService) GetSpec(_ context.Context, _ skills.Principal, name string) (skills.SpecView, error) {
	if name != "alpha" {
		return skills.SpecView{}, skills.ErrNotFound
	}
	return skills.SpecView{
		Spec:      skills.Spec{ID: 1, Name: "alpha", Title: "Alpha <b>spec</b>", Status: skills.SpecInProgress, Labels: []string{"core"}},
		Docs:      []skills.DocMeta{{Spec: "alpha", Kind: skills.DocPlan, Version: 3, CreatedBy: "ann"}},
		Progress:  skills.Progress{Done: 1, Total: 4, Percent: 25, ByStatus: map[skills.TaskStatus]int{skills.TaskDone: 1, skills.TaskTodo: 3}},
		BlockedBy: []skills.Ref{{Type: skills.NodeSpec, ID: 9}},
		Approval:  &skills.Approval{Verdict: skills.VerdictApprove, By: "bob", At: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)},
	}, nil
}

// start mounts the UI the way serve does: through api.Options.UI.
func start(t *testing.T, svc skills.Service, auth api.Authenticator) string {
	t.Helper()
	ui := web.New(web.Options{Service: svc, Auth: auth})
	ts := httptest.NewServer(api.New(api.Options{Service: svc, Auth: auth, UI: ui}).Handler())
	t.Cleanup(ts.Close)
	return ts.URL
}

func local() api.Authenticator { return api.Local(skills.Principal{Subject: "me"}) }

func get(t *testing.T, u string, hdr ...string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, u, nil)
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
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

func wantAll(t *testing.T, body string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(body, p) {
			t.Errorf("page lacks %q:\n%s", p, body)
		}
	}
}

func TestRootRedirectsToSpecs(t *testing.T) {
	resp, _ := get(t, start(t, &fakeService{}, local())+"/")
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/specs" {
		t.Fatalf("/ = %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
}

func TestSpecListRendersRows(t *testing.T) {
	f := &fakeService{}
	resp, body := get(t, start(t, f, local())+"/specs?status=in_progress&label=core")
	if resp.StatusCode != 200 {
		t.Fatalf("status %d", resp.StatusCode)
	}
	wantAll(t, body, `<a href="/specs/alpha">alpha</a>`, `href="/specs/new"`, "in_progress", "25%", "Alpha &lt;b&gt;spec&lt;/b&gt;",
		`<svg class="si si-in_progress"`, `aria-label="in_progress"`, `value="in_progress" checked`, "3 specs hidden", "Reset to default")
	if f.filter.Status != "" || f.filter.Label != "core" {
		t.Errorf("filter %+v", f.filter)
	}
}

func TestSpecListStatusFilter(t *testing.T) {
	base := start(t, &fakeService{}, local())
	for _, c := range []struct {
		query     string
		want, not []string
	}{
		// default: active statuses plus blocked; done and archived hidden
		{"", []string{"/specs/alpha", "/specs/bravo", `value="draft" checked`, `value="blocked" checked`, "Default view"}, []string{"/specs/charlie", "/specs/delta", `value="done" checked`}},
		{"?status=done&status=archived", []string{"/specs/charlie", "/specs/delta"}, []string{"/specs/alpha", "/specs/bravo"}},
		// blocked matches unfinished specs only
		{"?status=blocked", []string{"/specs/bravo", `aria-label="blocked (draft)"`}, []string{"/specs/alpha", "/specs/charlie", "/specs/delta"}},
		// a submitted form with nothing checked shows everything
		{"?filtered=1", []string{"/specs/alpha", "/specs/bravo", "/specs/charlie", "/specs/delta"}, []string{"hidden by the status filter"}},
		{"?status=bogus", []string{"/specs/alpha", "Default view"}, []string{"/specs/charlie"}},
	} {
		_, body := get(t, base+"/specs"+c.query)
		wantAll(t, body, c.want...)
		for _, n := range c.not {
			if strings.Contains(body, `"`+n+`"`) || (!strings.HasPrefix(n, "/") && strings.Contains(body, n)) {
				t.Errorf("%q: body has %q", c.query, n)
			}
		}
	}
}

func TestSpecPageShowsDocsProgressBlockers(t *testing.T) {
	base := start(t, &fakeService{}, local())
	_, body := get(t, base+"/specs/alpha")
	wantAll(t, body, `<progress max="100" value="25">`, "plan v3", `href="/specs/alpha/docs/plan?version=3"`, `href="/specs/alpha/edit"`, `href="/specs/alpha/approvals"`, "S-9", `<span class="badge approve">approve</span> by bob`, "core", `<li class="past">approved</li>`, `<li class="now" aria-current="step">in_progress</li>`, "todo: 3", "done: 1")
	if resp, _ := get(t, base+"/specs/nope"); resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown spec = %d, want 404", resp.StatusCode)
	}
}

func TestHTMXRequestGetsPartial(t *testing.T) {
	base := start(t, &fakeService{}, local())
	_, full := get(t, base+"/specs")
	_, part := get(t, base+"/specs", "HX-Request", "true")
	if !strings.Contains(full, "<html") || strings.Contains(part, "<html") || !strings.Contains(part, "alpha") {
		t.Errorf("full has html=%v, partial:\n%s", strings.Contains(full, "<html"), part)
	}
}

func TestSecurityHeaders(t *testing.T) {
	resp, _ := get(t, start(t, &fakeService{}, local())+"/specs")
	h := resp.Header
	if !strings.Contains(h.Get("Content-Security-Policy"), "frame-ancestors 'none'") || h.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("headers %v", h)
	}
}

func TestUnauthenticatedPageIs401WithoutOIDC(t *testing.T) {
	deny := func(*http.Request) (skills.Principal, error) { return skills.Principal{}, skills.ErrUnauthenticated }
	base := start(t, &fakeService{}, deny)
	for _, p := range []string{"/specs", "/specs/alpha"} {
		if resp, _ := get(t, base+p); resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("GET %s = %d, want 401", p, resp.StatusCode)
		}
	}
	if resp, _ := get(t, base+"/static/app.css"); resp.StatusCode != http.StatusOK {
		t.Errorf("static = %d, want 200", resp.StatusCode)
	}
}

func TestUnauthenticated401CarriesWWWAuthenticate(t *testing.T) {
	deny := func(*http.Request) (skills.Principal, error) { return skills.Principal{}, skills.ErrUnauthenticated }
	ui := web.New(web.Options{Service: &fakeService{}, Auth: deny, Resource: api.NewProtectedResource("https://skills.example/", "https://idp.example")})
	rec := httptest.NewRecorder()
	ui.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/specs", nil))
	want := `Bearer resource_metadata="https://skills.example/.well-known/oauth-protected-resource", scope="openid profile offline_access"`
	if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") != want {
		t.Errorf("%d %q", rec.Code, rec.Header().Get("WWW-Authenticate"))
	}
}

func TestCSRFGuardOnPost(t *testing.T) {
	ts := httptest.NewServer(web.NewWithPostPage(web.Options{Service: &fakeService{}, Auth: local()}))
	t.Cleanup(ts.Close)
	resp, err := http.Get(ts.URL + "/specs")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	var tok string
	for _, c := range resp.Cookies() {
		if c.Name == "anyskills_csrf" {
			tok = c.Value
		}
	}
	if tok == "" {
		t.Fatal("no csrf cookie issued")
	}
	post := func(cookie, field, site string) int {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/_test/post", strings.NewReader(url.Values{"csrf": {field}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if cookie != "" {
			req.AddCookie(&http.Cookie{Name: "anyskills_csrf", Value: cookie})
		}
		if site != "" {
			req.Header.Set("Sec-Fetch-Site", site)
		}
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = r.Body.Close()
		return r.StatusCode
	}
	for name, c := range map[string]struct {
		cookie, field, site string
		want                int
	}{
		"missing cookie":  {"", tok, "", http.StatusForbidden},
		"mismatched":      {tok, "other", "", http.StatusForbidden},
		"cross-site":      {tok, tok, "cross-site", http.StatusForbidden},
		"valid":           {tok, tok, "same-origin", http.StatusOK},
		"valid no header": {tok, tok, "", http.StatusOK},
	} {
		if got := post(c.cookie, c.field, c.site); got != c.want {
			t.Errorf("%s: %d, want %d", name, got, c.want)
		}
	}
}
