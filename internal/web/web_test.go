package web_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/szymonrychu/any-skills/internal/api"
	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/web"
)

type fakeService struct {
	skills.Service
	roles []skills.Role
	err   error
}

func (f *fakeService) Categories(context.Context, skills.Principal) ([]skills.Category, error) {
	return nil, f.err
}

func (f *fakeService) Skills(context.Context, skills.Principal, skills.SkillFilter) ([]skills.SkillSummary, error) {
	return nil, f.err
}

func (f *fakeService) Roles(_ context.Context, _ skills.Principal) ([]skills.Role, error) {
	return f.roles, f.err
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
			t.Errorf("page lacks %q:\n%s", p, mainOf(body))
		}
	}
}

func TestHomeShowsTheCallerAndItsRoles(t *testing.T) {
	f := &fakeService{roles: []skills.Role{skills.RoleRead, skills.RoleWrite}}
	resp, body := get(t, start(t, f, local())+"/")
	if resp.StatusCode != 200 {
		t.Fatalf("status %d", resp.StatusCode)
	}
	wantAll(t, body, "<b>me</b>", "reader, writer", `href="/static/app.css?v=`)
	_, body = get(t, start(t, &fakeService{}, local())+"/")
	wantAll(t, body, "with no role")
}

func TestHomeEscapesTheSubject(t *testing.T) {
	auth := api.Local(skills.Principal{Subject: "<script>alert(1)</script>"})
	_, body := get(t, start(t, &fakeService{}, auth)+"/")
	if strings.Contains(body, "<script>alert") || !strings.Contains(body, "&lt;script&gt;") {
		t.Errorf("subject not escaped:\n%s", body)
	}
}

func TestServiceErrorsBecomeFixedErrorPages(t *testing.T) {
	for _, c := range []struct {
		err  error
		code int
		text string
	}{
		{skills.ErrForbidden, http.StatusForbidden, "forbidden"},
		{skills.ErrNotFound, http.StatusNotFound, "not found"},
		{skills.ErrConflict, http.StatusConflict, "conflict"},
		{skills.ErrInvalid, http.StatusBadRequest, "invalid input"},
		{skills.ErrNotImplemented, http.StatusNotImplemented, "not implemented"},
		{errors.New("pq: secret SQL text"), http.StatusInternalServerError, "internal error"},
	} {
		resp, body := get(t, start(t, &fakeService{err: c.err}, local())+"/")
		if resp.StatusCode != c.code || !strings.Contains(body, c.text) || strings.Contains(body, "secret") {
			t.Errorf("%v = %d %s, want %d %q", c.err, resp.StatusCode, body, c.code, c.text)
		}
	}
}

func TestSecurityHeaders(t *testing.T) {
	resp, _ := get(t, start(t, &fakeService{}, local())+"/")
	h := resp.Header
	if !strings.Contains(h.Get("Content-Security-Policy"), "frame-ancestors 'none'") || h.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("headers %v", h)
	}
}

func TestUnauthenticatedPageIs401WithoutOIDC(t *testing.T) {
	deny := func(*http.Request) (skills.Principal, error) { return skills.Principal{}, skills.ErrUnauthenticated }
	base := start(t, &fakeService{}, deny)
	for _, p := range []string{"/"} {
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
	ui.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	want := `Bearer resource_metadata="https://skills.example/.well-known/oauth-protected-resource", scope="openid profile offline_access"`
	if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") != want {
		t.Errorf("%d %q", rec.Code, rec.Header().Get("WWW-Authenticate"))
	}
}

func TestCSRFGuardOnPost(t *testing.T) {
	ts := httptest.NewServer(web.NewWithPostPage(web.Options{Service: &fakeService{}, Auth: local()}))
	t.Cleanup(ts.Close)
	resp, err := http.Get(ts.URL + "/")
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

// mainOf is the part of a page between <main> and </main>, for failure messages.
func mainOf(body string) string {
	if i := strings.Index(body, "<main>"); i >= 0 {
		body = body[i:]
	}
	if i := strings.Index(body, "</main>"); i >= 0 {
		body = body[:i]
	}
	if len(body) > 1500 {
		body = body[:1500] + "..."
	}
	return body
}
