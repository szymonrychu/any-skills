package web_test

import (
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

// hidden reads the hidden inputs of a page the way a browser does: entities
// decoded, so a CR or LF written as a numeric reference comes back as itself.
func hidden(body string) url.Values {
	out := url.Values{}
	for _, m := range regexp.MustCompile(`<input type="hidden" name="([^"]*)" value="([^"]*)">`).FindAllStringSubmatch(body, -1) {
		out.Add(html.UnescapeString(m[1]), html.UnescapeString(m[2]))
	}
	return out
}

// shortToken is the claim set of a login whose ID token lives 60 seconds, the
// default of a Keycloak realm.
func shortToken() map[string]any { return map[string]any{"exp": time.Now().Add(time.Minute).Unix()} }

func TestSessionLivesTheConfiguredTTLNotTheIDToken(t *testing.T) {
	clock := time.Now()
	ttl := 10 * time.Minute
	e := startLogin(t, loginOpt{now: func() time.Time { return clock }, ttl: ttl, login: shortToken(), tenancy: threeTenants, groups: []string{"ops"}})
	e.follow(t, e.base+"/")
	if code := e.pick(t, "gamma"); code != http.StatusSeeOther {
		t.Fatalf("pick = %d", code)
	}
	start := clock
	for name, at := range map[string]time.Duration{"61s": 61 * time.Second, "ttl-1s": ttl - time.Second} {
		clock = start.Add(at)
		resp, _ := e.get(t, e.base+"/")
		if resp.StatusCode != http.StatusOK || e.svc.principal().TenantID != "gamma" {
			t.Errorf("at %s: %d tenant %q, want 200 and the chosen tenant", name, resp.StatusCode, e.svc.principal().TenantID)
		}
	}
	clock = start.Add(ttl)
	resp, _ := e.get(t, e.base+"/")
	wantLoginRedirect(t, "at ttl", resp)
	if resp := e.post(t, "/_test/post", url.Values{"csrf": {e.cookie("anyskills_csrf")}}); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("POST at ttl = %d, want 401", resp.StatusCode)
	}
}

func TestSessionAndChoiceCookiesEndAtTheTTL(t *testing.T) {
	ttl := time.Hour
	e := startLogin(t, loginOpt{ttl: ttl, login: shortToken(), tenancy: threeTenants, groups: []string{"ops"}})
	before := time.Now()
	resp, _ := e.get(t, e.walkToCallback(t))
	var exp time.Time
	for _, c := range resp.Cookies() {
		if c.Name == "anyskills_session" {
			exp = c.Expires
		}
	}
	if exp.Before(before.Add(ttl-time.Second)) || exp.After(time.Now().Add(ttl+time.Second)) {
		t.Errorf("session cookie expires %s, want about %s from now", exp, ttl)
	}
	e.follow(t, e.base+"/")
	resp = e.post(t, "/auth/tenant", url.Values{"csrf": {e.cookie("anyskills_csrf")}, "tenant": {"beta"}})
	var choice time.Time
	for _, c := range resp.Cookies() {
		if c.Name == "anyskills_tenant" {
			choice = c.Expires
		}
	}
	if !choice.Equal(exp) {
		t.Errorf("tenant cookie expires %s, want the session's %s", choice, exp)
	}
}

func TestIDTokenIsStillVerifiedAtTheCallback(t *testing.T) {
	// An ID token that is already over at sign-in gives no session, whatever the TTL.
	e := startLogin(t, loginOpt{login: map[string]any{"exp": time.Now().Add(-time.Hour).Unix()}})
	resp, _ := e.get(t, e.walkToCallback(t))
	if resp.StatusCode != http.StatusBadRequest || e.cookie("anyskills_session") != "" {
		t.Errorf("expired ID token = %d, session cookie %q", resp.StatusCode, e.cookie("anyskills_session"))
	}
}

// ended signs in, loads a page for the CSRF cookie and moves the clock past the session.
func ended(t *testing.T) *loginEnv {
	t.Helper()
	clock := time.Now()
	e := startLogin(t, loginOpt{now: func() time.Time { return clock }, ttl: 5 * time.Minute, login: map[string]any{"exp": clock.Add(3 * time.Hour).Unix()}})
	e.follow(t, e.base+"/")
	clock = clock.Add(time.Hour)
	return e
}

func (e *loginEnv) postRaw(t *testing.T, path string, form url.Values, hdr ...string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, e.base+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	return e.do(t, req)
}

const typed = "line one\r\nline <two> & \"three\" 'x'\n\ttab é世\U0001F600 [[skill:a-b]]\r\n"

func TestPostAfterSessionEndKeepsTheText(t *testing.T) {
	e := ended(t)
	csrf := e.cookie("anyskills_csrf")
	resp, body := e.postRaw(t, "/_test/echo?x=1", url.Values{"csrf": {csrf}, "body_json": {typed}, "title": {"T"}})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("POST after the session ended = %d, want 401: %s", resp.StatusCode, body)
	}
	wantAll(t, body, "sign-in ended", "Nothing was saved", `target="_blank"`, `href="/auth/login`, `<form method="post" action="/_test/echo?x=1">`, "Send again", "&#13;&#10;")
	if strings.Contains(body, "\r") {
		t.Errorf("a raw CR is in the page: a browser would turn it into LF")
	}
	if strings.Contains(body, "<two>") || strings.Contains(body, "é世") && false {
		t.Errorf("posted text is not escaped: %s", body)
	}
	form := hidden(body)
	if form.Get("body_json") != typed || form.Get("title") != "T" {
		t.Errorf("echoed fields %q, want body_json %q", form, typed)
	}
	if form.Get("csrf") == "" || form.Get("csrf") != csrf {
		t.Errorf("echoed csrf %q, want the request's %q", form.Get("csrf"), csrf)
	}
	if len(form["csrf"]) != 1 {
		t.Errorf("csrf echoed %d times", len(form["csrf"]))
	}

	// Sign in again (the new tab), then send the same fields to the same path.
	e.follow(t, e.base+"/")
	resp, got := e.postRaw(t, "/_test/echo?x=1", form)
	if resp.StatusCode != http.StatusOK || got != typed {
		t.Errorf("resend = %d %q, want 200 and the exact text %q", resp.StatusCode, got, typed)
	}
}

func TestPostAfterSessionEndWithoutCSRFShowsNoField(t *testing.T) {
	const secret = "private-draft-text"
	e := ended(t)
	for name, c := range map[string]struct {
		form url.Values
		hdr  []string
	}{
		"no token":       {url.Values{"body_json": {secret}}, nil},
		"wrong token":    {url.Values{"csrf": {"wrong"}, "body_json": {secret}}, nil},
		"cross-site":     {url.Values{"csrf": {e.cookie("anyskills_csrf")}, "body_json": {secret}}, []string{"Sec-Fetch-Site", "cross-site"}},
		"cross-site htm": {url.Values{"csrf": {e.cookie("anyskills_csrf")}, "body_json": {secret}}, []string{"Sec-Fetch-Site", "cross-site", "HX-Request", "true"}},
	} {
		resp, body := e.postRaw(t, "/_test/echo", c.form, c.hdr...)
		if resp.StatusCode != http.StatusUnauthorized || strings.Contains(body, secret) || strings.Contains(body, "Send again") || !strings.Contains(body, "unauthenticated") {
			t.Errorf("%s: %d, want the plain 401 with nothing echoed: %s", name, resp.StatusCode, body)
		}
	}
	// No CSRF cookie at all.
	e.setCookie("anyskills_csrf", "")
	if _, body := e.postRaw(t, "/_test/echo", url.Values{"csrf": {""}, "body_json": {secret}}); strings.Contains(body, secret) {
		t.Errorf("echoed without a CSRF cookie: %s", body)
	}
}

func TestPostAfterSessionEndHTMXCanShowTheMessage(t *testing.T) {
	e := ended(t)
	resp, body := e.postRaw(t, "/_test/echo", url.Values{"csrf": {e.cookie("anyskills_csrf")}, "body_json": {"x"}}, "HX-Request", "true")
	if resp.StatusCode != http.StatusUnauthorized || resp.Header.Get("HX-Retarget") != "body" || resp.Header.Get("HX-Reswap") != "innerHTML" || !strings.Contains(body, "Send again") {
		t.Errorf("htmx POST = %d %v: %s", resp.StatusCode, resp.Header, body)
	}
	// htmx swaps no 4xx answer unless told; the layout tells it for 401.
	_, home := e.follow(t, e.base+"/")
	if !strings.Contains(home, `"code":"401","swap":true`) {
		t.Errorf("the htmx config does not swap a 401: %s", home[:min(len(home), 600)])
	}
}

func TestAuthRoutesKeepAPlainAnswerAfterSessionEnd(t *testing.T) {
	e := ended(t)
	csrf := e.cookie("anyskills_csrf")
	resp, body := e.postRaw(t, "/auth/tenant", url.Values{"csrf": {csrf}, "tenant": {"x"}, "next": {"/"}})
	if resp.StatusCode != http.StatusUnauthorized || strings.Contains(body, "Send again") || !strings.Contains(body, "unauthenticated") {
		t.Errorf("tenant after the session ended = %d: %s", resp.StatusCode, body)
	}
	resp, _ = e.postRaw(t, "/auth/logout", url.Values{"csrf": {csrf}})
	if resp.StatusCode != http.StatusSeeOther {
		t.Errorf("logout after the session ended = %d, want 303", resp.StatusCode)
	}
}

func TestPostAfterSessionEndBodyLimitAndMultipart(t *testing.T) {
	e := ended(t)
	csrf := e.cookie("anyskills_csrf")
	resp, body := e.postRaw(t, "/_test/post", url.Values{"csrf": {csrf}, "body_json": {strings.Repeat("a", 2<<20)}})
	if resp.StatusCode != http.StatusRequestEntityTooLarge || strings.Contains(body, "aaaa") {
		t.Errorf("oversized POST after the session ended = %d", resp.StatusCode)
	}
	var b strings.Builder
	b.WriteString("--XX\r\nContent-Disposition: form-data; name=\"csrf\"\r\n\r\n" + csrf + "\r\n")
	b.WriteString("--XX\r\nContent-Disposition: form-data; name=\"note\"\r\n\r\nprivate\r\n")
	b.WriteString("--XX\r\nContent-Disposition: form-data; name=\"file\"; filename=\"a.txt\"\r\nContent-Type: text/plain\r\n\r\nfile text\r\n--XX--\r\n")
	req, _ := http.NewRequest(http.MethodPost, e.base+"/_test/post", strings.NewReader(b.String()))
	req.Header.Set("Content-Type", "multipart/form-data; boundary=XX")
	resp, body = e.do(t, req)
	if resp.StatusCode != http.StatusUnauthorized || strings.Contains(body, "private") || strings.Contains(body, "file text") || !strings.Contains(body, "choose the file again") || strings.Contains(body, "Send again") {
		t.Errorf("multipart after the session ended = %d: %s", resp.StatusCode, body)
	}
}

func TestSeveralTenantsNoneChosenAndNoTenantAtAll(t *testing.T) {
	e := startLogin(t, loginOpt{tenancy: threeTenants, groups: []string{"nobody"}})
	resp, body := e.follow(t, e.base+"/")
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(body, "in no tenant") || strings.Contains(body, "Choose a tenant") {
		t.Errorf("a login in no tenant = %d: %s", resp.StatusCode, body)
	}
	// The API is unchanged: a bearer token with several tenants and no header stays 403.
	o := startLogin(t, loginOpt{tenancy: threeTenants, groups: []string{"ops"}})
	tok := o.issuer.Token(t, map[string]any{"sub": "bob", "groups": []string{"ops"}})
	if resp, _ := o.get(t, o.base+"/", "Authorization", "Bearer "+tok); resp.StatusCode != http.StatusForbidden {
		t.Errorf("bearer with several tenants = %d, want 403", resp.StatusCode)
	}
}
