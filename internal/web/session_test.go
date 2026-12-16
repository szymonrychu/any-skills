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

func TestSessionOutlivesManyTokensAndEndsWhenTheIssuerSaysIdle(t *testing.T) {
	clock := time.Now()
	e := startLogin(t, loginOpt{now: func() time.Time { return clock }, access: time.Minute, idle: 10 * time.Minute, tenancy: threeTenants, groups: []string{"ops"}})
	e.follow(t, e.base+"/")
	if code := e.pick(t, "gamma"); code != http.StatusSeeOther {
		t.Fatalf("pick = %d", code)
	}
	for range 40 { // twenty minutes of use: no limit of our own, only the issuer's idle time
		clock = clock.Add(30 * time.Second)
		resp, _ := e.get(t, e.base+"/")
		if resp.StatusCode != http.StatusOK || e.svc.principal().TenantID != "gamma" {
			t.Fatalf("at %s: %d tenant %q, want 200 and the chosen tenant", clock, resp.StatusCode, e.svc.principal().TenantID)
		}
	}
	if e.issuer.Refreshes() < 10 {
		t.Errorf("%d refreshes", e.issuer.Refreshes())
	}
	clock = clock.Add(11 * time.Minute) // nobody used it
	resp, _ := e.get(t, e.base+"/")
	wantLoginRedirect(t, "after the idle time", resp)
	if resp := e.post(t, "/_test/post", url.Values{"csrf": {e.cookie("anyskills_csrf")}}); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("POST after the idle time = %d, want 401", resp.StatusCode)
	}
}

func TestSessionAndChoiceCookiesCarryTheBrowserMaximumNotALifetime(t *testing.T) {
	e := startLogin(t, loginOpt{tenancy: threeTenants, groups: []string{"ops"}})
	resp, _ := e.get(t, e.walkToCallback(t))
	maxAge := func(resp *http.Response, name string) int {
		for _, c := range resp.Cookies() {
			if c.Name == name {
				return c.MaxAge
			}
		}
		return 0
	}
	if got := maxAge(resp, "anyskills_session"); got != 400*24*3600 {
		t.Errorf("session cookie Max-Age %d, want 400 days", got)
	}
	e.follow(t, e.base+"/")
	resp = e.post(t, "/auth/tenant", url.Values{"csrf": {e.cookie("anyskills_csrf")}, "tenant": {"beta"}})
	if got := maxAge(resp, "anyskills_tenant"); got != 400*24*3600 {
		t.Errorf("tenant cookie Max-Age %d, want 400 days", got)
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

// ended signs in, loads a page for the CSRF cookie, has the issuer end the login
// and moves the clock past the token, so that the next use refreshes and finds out.
func ended(t *testing.T) *loginEnv {
	t.Helper()
	e, _ := endedWith(t, loginOpt{})
	return e
}

// endedWith is ended for given options (the clock and ttl are set here); it
// also returns the clock, which tests move.
func endedWith(t *testing.T, o loginOpt, prep ...func(*loginEnv)) (*loginEnv, *time.Time) {
	t.Helper()
	clock := new(time.Time)
	*clock = time.Now()
	o.now = func() time.Time { return *clock }
	e := startLogin(t, o)
	e.follow(t, e.base+"/")
	for _, f := range prep {
		f(e)
	}
	e.issuer.EndSessions() // the identity provider ended it; the next use finds out
	*clock = clock.Add(time.Hour + time.Minute)
	return e, clock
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
	wantAll(t, body, "line &lt;two&gt; &amp; &#34;three&#34; &#39;x&#39;", "[[skill:a-b]]")
	if strings.Contains(body, "<two>") || strings.Contains(body, `"three"`) {
		t.Errorf("posted text is not escaped in the raw body: %s", body)
	}
	if got := resp.Header.Get("Cache-Control"); got != "private, no-store" {
		t.Errorf("Cache-Control = %q, want private, no-store", got)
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
	if resp.StatusCode != http.StatusOK { // the page that goes on to the issuer's end session endpoint
		t.Errorf("logout after the session ended = %d, want 200", resp.StatusCode)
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

// typedForm posts the typed text to the echo path and returns the form the ended page offers.
func typedForm(t *testing.T, e *loginEnv) url.Values {
	t.Helper()
	resp, body := e.postRaw(t, "/_test/echo", url.Values{"csrf": {e.cookie("anyskills_csrf")}, "body_json": {typed}})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("typed POST = %d: %s", resp.StatusCode, body)
	}
	f := hidden(body)
	if f.Get("_resend") == "" || f.Get("body_json") != typed {
		t.Fatalf("form %q lacks the resend field or the text", f)
	}
	return f
}

// wantKept checks a refusal that keeps the text: 403, the handler did not run,
// the text is on the page, and Send again is offered only with offered.
func wantKept(t *testing.T, name string, resp *http.Response, body string, offered bool, parts ...string) {
	t.Helper()
	if resp.StatusCode != http.StatusForbidden || body == typed {
		t.Errorf("%s: %d, want 403 and no save", name, resp.StatusCode)
	}
	if resp.Header.Get("Cache-Control") != "private, no-store" {
		t.Errorf("%s: Cache-Control %q", name, resp.Header.Get("Cache-Control"))
	}
	wantAll(t, body, append([]string{"Nothing was saved", "line &lt;two&gt;"}, parts...)...)
	if has := strings.Contains(body, "Send again</button>"); has != offered {
		t.Errorf("%s: Send again offered = %v, want %v", name, has, offered)
	}
}

func TestExpiredSessionNeverAuthenticatesWithKeptCookies(t *testing.T) {
	e, _ := endedWith(t, loginOpt{tenancy: threeTenants, groups: []string{"ops"}})
	if e.cookie("anyskills_session") == "" {
		t.Fatal("the browser dropped the session cookie at the sealed expiry: it should keep it for 24 h")
	}
	before := e.svc.principal()
	resp, _ := e.get(t, e.base+"/")
	wantLoginRedirect(t, "GET page", resp)
	csrf := e.cookie("anyskills_csrf")
	for name, path := range map[string]string{"page POST": "/_test/post", "tenant choice": "/auth/tenant"} {
		resp, _ := e.postRaw(t, path, url.Values{"csrf": {csrf}, "tenant": {"beta"}, "next": {"/"}})
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s with an ended session = %d, want 401", name, resp.StatusCode)
		}
		for _, c := range resp.Cookies() {
			if c.Name == "anyskills_tenant" && c.Value != "" {
				t.Errorf("%s set a tenant choice", name)
			}
		}
	}
	if got := e.svc.principal(); got.Subject != before.Subject || got.TenantID != before.TenantID {
		t.Errorf("a service call ran for an ended session: %+v", got)
	}
}

func TestResendRefusedForAnotherLogin(t *testing.T) {
	e, _ := endedWith(t, loginOpt{})
	form := typedForm(t, e)
	e.issuer.SetLogin(map[string]any{"sub": "bob", "groups": []string{"eng"}, "exp": time.Now().Add(48 * time.Hour).Unix()})
	e.follow(t, e.base+"/")
	resp, body := e.postRaw(t, "/_test/echo", form)
	wantKept(t, "other login", resp, body, true, "different login", "alice")
}

func TestResendTenantMustMatch(t *testing.T) {
	e, _ := endedWith(t, loginOpt{tenancy: threeTenants, groups: []string{"eng", "ops"}}, func(e *loginEnv) {
		if code := e.pick(t, "beta"); code != http.StatusSeeOther {
			t.Fatalf("pick = %d", code)
		}
	})
	form := typedForm(t, e)
	wantAll(t, hiddenPage(t, e, form), "beta")
	e.follow(t, e.base+"/")             // a new sign-in of the same person keeps the choice ...
	e.setCookie("anyskills_tenant", "") // ... so the cookie is dropped by hand: none chosen

	// No tenant chosen yet: the text is kept and says what to do.
	resp, body := e.postRaw(t, "/_test/echo", form)
	wantKept(t, "no tenant chosen", resp, body, true, "No tenant is chosen yet", "beta")
	// Without the resend field the refusal stays plain.
	plain := url.Values{"csrf": form["csrf"], "body_json": {typed}}
	if resp, body := e.postRaw(t, "/_test/echo", plain); resp.StatusCode != http.StatusForbidden || strings.Contains(body, "line &lt;two&gt;") || strings.Contains(body, "Send again") {
		t.Errorf("no tenant, no resend field = %d, want the plain 403: %s", resp.StatusCode, body)
	}

	if code := e.pick(t, "gamma"); code != http.StatusSeeOther {
		t.Fatalf("pick gamma = %d", code)
	}
	resp, body = e.postRaw(t, "/_test/echo", form)
	wantKept(t, "other tenant", resp, body, true, "different tenant", "beta")

	if code := e.pick(t, "beta"); code != http.StatusSeeOther {
		t.Fatalf("pick beta = %d", code)
	}
	if resp, got := e.postRaw(t, "/_test/echo", form); resp.StatusCode != http.StatusOK || got != typed {
		t.Errorf("same login and tenant = %d %q, want the exact text", resp.StatusCode, got)
	}
}

// hiddenPage returns the body of the ended page for form (a second look at it).
func hiddenPage(t *testing.T, e *loginEnv, form url.Values) string {
	t.Helper()
	_, body := e.postRaw(t, "/_test/echo", url.Values{"csrf": form["csrf"], "body_json": {"x"}})
	return body
}

func TestResendFieldTamperedOrForeignIsRefused(t *testing.T) {
	e, _ := endedWith(t, loginOpt{})
	form := typedForm(t, e)
	e.follow(t, e.base+"/") // signed in again as the same login
	// Intact: accepted.
	if resp, got := e.postRaw(t, "/_test/echo", form); resp.StatusCode != http.StatusOK || got != typed {
		t.Fatalf("intact resend = %d %q", resp.StatusCode, got)
	}
	b := []byte(form.Get("_resend"))
	b[len(b)/2] ^= 1
	bad := url.Values{"csrf": form["csrf"], "body_json": form["body_json"], "_resend": {string(b)}}
	resp, body := e.postRaw(t, "/_test/echo", bad)
	wantKept(t, "tampered", resp, body, false, "could not be tied", "<textarea readonly")
	// Made for another path.
	resp, body = e.postRaw(t, "/_test/post", form)
	wantKept(t, "other path", resp, body, false, "could not be tied")
	// A missing value is not "no field": it is refused too when the name is there.
	resp, body = e.postRaw(t, "/_test/echo", url.Values{"csrf": form["csrf"], "body_json": form["body_json"], "_resend": {"x"}})
	wantKept(t, "garbage", resp, body, false, "could not be tied")
}

func TestResendFieldNeverReachesTheHandler(t *testing.T) {
	e, _ := endedWith(t, loginOpt{})
	resp, body := e.postRaw(t, "/_test/seen", url.Values{"csrf": {e.cookie("anyskills_csrf")}, "body_json": {typed}})
	form := hidden(body)
	if resp.StatusCode != http.StatusUnauthorized || form.Get("_resend") == "" {
		t.Fatalf("setup: %d %s", resp.StatusCode, body)
	}
	e.follow(t, e.base+"/")
	if resp, got := e.postRaw(t, "/_test/seen", form); resp.StatusCode != http.StatusOK || got != "seen:" {
		t.Errorf("handler saw the resend field: %d %q", resp.StatusCode, got)
	}
}

func TestEndedPageWithoutReadableCookieShowsTextReadOnly(t *testing.T) {
	e := ended(t)
	csrf := e.cookie("anyskills_csrf")
	e.setCookie("anyskills_session", "not-a-session")
	resp, body := e.postRaw(t, "/_test/echo", url.Values{"csrf": {csrf}, "body_json": {typed}})
	if resp.StatusCode != http.StatusUnauthorized || strings.Contains(body, "Send again</button>") || strings.Contains(body, `name="_resend"`) {
		t.Fatalf("unreadable cookie = %d, want 401 with no Send again: %s", resp.StatusCode, body)
	}
	wantAll(t, body, "Nothing was saved", "<textarea readonly", "line &lt;two&gt;")
	if resp.Header.Get("Cache-Control") != "private, no-store" {
		t.Errorf("Cache-Control = %q", resp.Header.Get("Cache-Control"))
	}
}

func TestHTMXErrorPagesRetargetTheBody(t *testing.T) {
	e := startLogin(t, loginOpt{})
	e.follow(t, e.base+"/")
	for _, hx := range []bool{true, false} {
		var hdr []string
		if hx {
			hdr = []string{"HX-Request", "true"}
		}
		resp, _ := e.postRaw(t, "/_test/post", url.Values{"csrf": {"wrong"}}, hdr...)
		got := resp.Header.Get("HX-Retarget") == "body" && resp.Header.Get("HX-Reswap") == "innerHTML"
		if resp.StatusCode != http.StatusForbidden || got != hx {
			t.Errorf("htmx=%v wrong CSRF: %d headers %v, want 403 and retarget=%v", hx, resp.StatusCode, resp.Header, hx)
		}
	}
	// A reader posting a change (the site harness: reader r may not write).
	s := newSite(t)
	u := s.as("r")
	form := url.Values{"name": {"nope"}, "csrf": {u.token()}}
	req, _ := http.NewRequest(http.MethodPost, s.base+"/categories", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	resp, hxBody := u.do(req)
	if resp.StatusCode != http.StatusForbidden || resp.Header.Get("HX-Retarget") != "body" {
		t.Errorf("reader POST via htmx = %d %v %s", resp.StatusCode, resp.Header, hxBody)
	}
}

// bobSignsIn signs bob in, in the browser that held alice.
func bobSignsIn(t *testing.T, e *loginEnv) {
	t.Helper()
	e.issuer.SetLogin(map[string]any{"sub": "bob", "groups": []string{"eng"}})
	e.follow(t, e.base+"/")
}

func TestResendThatMeetsAnEndedSessionKeepsItsOriginalLogin(t *testing.T) {
	e, clock := endedWith(t, loginOpt{})
	form := typedForm(t, e) // typed as alice
	bobSignsIn(t, e)
	e.issuer.EndSessions()
	*clock = clock.Add(time.Hour + time.Minute) // bob's session ended too

	resp, body := e.postRaw(t, "/_test/echo", form)
	if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(body, "alice") || strings.Contains(body, "bob") {
		t.Fatalf("resend into a second ended session = %d, want 401 naming alice only: %s", resp.StatusCode, body)
	}
	again := hidden(body)
	if again.Get("_resend") == "" || again.Get("body_json") != typed {
		t.Fatalf("form %q lacks the resend field or the text", again)
	}
	// The token still opens to alice: as bob it is refused, as alice it saves.
	bobSignsIn(t, e)
	resp, body = e.postRaw(t, "/_test/echo", again)
	wantKept(t, "token of alice under bob", resp, body, true, "different login", "alice")
	e.issuer.EndSessions()
	*clock = clock.Add(time.Hour + time.Minute) // bob's session ended: alice signs in
	e.issuer.SetLogin(map[string]any{"sub": "alice", "groups": []string{"eng"}})
	e.follow(t, e.base+"/")
	if resp, got := e.postRaw(t, "/_test/echo", again); resp.StatusCode != http.StatusOK || got != typed {
		t.Errorf("resend as alice = %d %q, want the exact text", resp.StatusCode, got)
	}
}

func TestResendThatMeetsAnUnreachableIssuerKeepsItsOriginalLogin(t *testing.T) {
	clock := new(time.Time)
	*clock = time.Now()
	e := startLogin(t, loginOpt{now: func() time.Time { return *clock }, access: time.Minute})
	e.follow(t, e.base+"/")
	e.issuer.EndSessions()
	*clock = clock.Add(2 * time.Minute)
	form := typedForm(t, e) // typed as alice, her session ended
	bobSignsIn(t, e)
	e.issuer.SetDown(true)
	*clock = clock.Add(2 * time.Minute) // bob's session cannot be renewed

	resp, body := e.postRaw(t, "/_test/echo", form)
	if resp.StatusCode != http.StatusServiceUnavailable || !strings.Contains(body, "alice") || strings.Contains(body, "bob") {
		t.Fatalf("resend while the issuer is down = %d, want 503 naming alice only: %s", resp.StatusCode, body)
	}
	again := hidden(body)
	if again.Get("_resend") == "" {
		t.Fatalf("form %q lacks the resend field", again)
	}
	e.issuer.SetDown(false)
	*clock = clock.Add(6 * time.Second)
	resp, body = e.postRaw(t, "/_test/echo", again) // bob is signed in: alice's text must not be saved as bob
	wantKept(t, "token of alice under bob", resp, body, true, "different login", "alice")

	e.issuer.SetDown(true)
	*clock = clock.Add(2 * time.Minute)
	broken := url.Values{"csrf": form["csrf"], "body_json": form["body_json"], "_resend": {"x"}}
	resp, body = e.postRaw(t, "/_test/echo", broken)
	if resp.StatusCode != http.StatusServiceUnavailable || strings.Contains(body, `name="_resend"`) || strings.Contains(body, "Send again</button>") ||
		!strings.Contains(body, "could not be tied") || !strings.Contains(body, "<textarea readonly") {
		t.Errorf("broken token while the issuer is down = %d, want 503 read-only: %s", resp.StatusCode, body)
	}
}

func TestEndedSessionWithSeveralTenantsAndNoneChosenIsShownReadOnly(t *testing.T) {
	e, _ := endedWith(t, loginOpt{tenancy: threeTenants, groups: []string{"eng", "ops"}})
	resp, body := e.postRaw(t, "/_test/echo", url.Values{"csrf": {e.cookie("anyskills_csrf")}, "body_json": {typed}})
	if resp.StatusCode != http.StatusUnauthorized || strings.Contains(body, `name="_resend"`) || strings.Contains(body, "Send again</button>") ||
		!strings.Contains(body, "<textarea readonly") || !strings.Contains(body, "line &lt;two&gt;") {
		t.Errorf("no tenant was chosen = %d, want 401 with the text read-only: %s", resp.StatusCode, body)
	}
}

func TestOnlyThe401OfTheEndedPageChallenges(t *testing.T) {
	e := ended(t)
	resp, _ := e.postRaw(t, "/_test/echo", url.Values{"csrf": {e.cookie("anyskills_csrf")}, "body_json": {typed}})
	if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(resp.Header.Get("WWW-Authenticate"), "resource_metadata=") {
		t.Errorf("ended page = %d, WWW-Authenticate %q, want a challenge", resp.StatusCode, resp.Header.Get("WWW-Authenticate"))
	}

	three, _ := endedWith(t, loginOpt{tenancy: threeTenants, groups: []string{"eng", "ops"}}, func(e *loginEnv) { e.pick(t, "beta") })
	form := typedForm(t, three)
	three.follow(t, three.base+"/")
	three.setCookie("anyskills_tenant", "") // none chosen: the page is a 403
	if resp, _ := three.postRaw(t, "/_test/echo", form); resp.StatusCode != http.StatusForbidden || resp.Header.Get("WWW-Authenticate") != "" {
		t.Errorf("403 of the ended page: %d %q, want no challenge", resp.StatusCode, resp.Header.Get("WWW-Authenticate"))
	}

	down, _ := unreachable(t, loginOpt{})
	if resp, _ := down.postRaw(t, "/_test/echo", url.Values{"csrf": {down.cookie("anyskills_csrf")}, "body_json": {typed}}); resp.StatusCode != http.StatusServiceUnavailable || resp.Header.Get("WWW-Authenticate") != "" {
		t.Errorf("503 of the ended page: %d %q, want no challenge", resp.StatusCode, resp.Header.Get("WWW-Authenticate"))
	}
}
