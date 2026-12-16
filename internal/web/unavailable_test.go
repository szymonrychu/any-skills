package web_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// unreachable signs in, then makes the issuer down and moves the clock past the
// identity and its skew: the session is kept but cannot be renewed.
func unreachable(t *testing.T, o loginOpt) (*loginEnv, *time.Time) {
	t.Helper()
	clock := new(time.Time)
	*clock = time.Now()
	o.now = func() time.Time { return *clock }
	o.access = time.Minute
	e := startLogin(t, o)
	e.follow(t, e.base+"/")
	e.issuer.SetDown(true)
	*clock = clock.Add(2 * time.Minute)
	return e, clock
}

func TestIssuerDownPastTheIdentityIs503WithARetryAndTheSignInIsKept(t *testing.T) {
	e, clock := unreachable(t, loginOpt{})
	resp, body := e.get(t, e.base+"/")
	if resp.StatusCode != http.StatusServiceUnavailable || resp.Header.Get("Retry-After") != "5" {
		t.Fatalf("GET = %d Retry-After %q: %s", resp.StatusCode, resp.Header.Get("Retry-After"), body)
	}
	wantAll(t, body, "cannot be reached", "your sign-in is kept")
	hx, _ := e.get(t, e.base+"/", "HX-Request", "true")
	if hx.StatusCode != http.StatusServiceUnavailable || hx.Header.Get("HX-Retarget") != "body" || hx.Header.Get("HX-Reswap") != "innerHTML" {
		t.Errorf("htmx GET = %d %v", hx.StatusCode, hx.Header)
	}
	e.issuer.SetDown(false)
	*clock = clock.Add(6 * time.Second)
	if resp, _ := e.get(t, e.base+"/"); resp.StatusCode != http.StatusOK {
		t.Errorf("after the issuer is back = %d, want 200 without a new sign-in", resp.StatusCode)
	}
}

func TestLayoutLetsHTMXSwapA503(t *testing.T) {
	e := startLogin(t, loginOpt{})
	_, home := e.follow(t, e.base+"/")
	if !strings.Contains(home, `"code":"503","swap":true`) {
		t.Errorf("the htmx config does not swap a 503: %s", home[:min(len(home), 600)])
	}
}

func TestPostWhileTheIssuerIsDownKeepsTheTextAndSendsAgainAfterwards(t *testing.T) {
	e, clock := unreachable(t, loginOpt{})
	resp, body := e.postRaw(t, "/_test/echo", url.Values{"csrf": {e.cookie("anyskills_csrf")}, "body_json": {typed}})
	if resp.StatusCode != http.StatusServiceUnavailable || resp.Header.Get("Retry-After") != "5" || resp.Header.Get("Cache-Control") != "private, no-store" {
		t.Fatalf("POST = %d Retry-After %q: %s", resp.StatusCode, resp.Header.Get("Retry-After"), body)
	}
	wantAll(t, body, "Nothing was saved", "your sign-in is kept", "Send again", "&#13;&#10;")
	if strings.Contains(body, "Sign in in a new tab") {
		t.Errorf("a kept sign-in is told to sign in again: %s", body)
	}
	form := hidden(body)
	if form.Get("_resend") == "" || form.Get("body_json") != typed || form.Get("csrf") != e.cookie("anyskills_csrf") {
		t.Fatalf("form %q lacks the resend field, the text or the CSRF token", form)
	}
	hx, _ := e.postRaw(t, "/_test/echo", url.Values{"csrf": {e.cookie("anyskills_csrf")}, "body_json": {"x"}}, "HX-Request", "true")
	if hx.StatusCode != http.StatusServiceUnavailable || hx.Header.Get("HX-Retarget") != "body" {
		t.Errorf("htmx POST = %d %v", hx.StatusCode, hx.Header)
	}
	// Without the CSRF token nothing is echoed.
	if _, plain := e.postRaw(t, "/_test/echo", url.Values{"csrf": {"wrong"}, "body_json": {"private-text"}}); strings.Contains(plain, "private-text") {
		t.Error("echoed without the CSRF token")
	}
	e.issuer.SetDown(false)
	*clock = clock.Add(6 * time.Second)
	if resp, got := e.postRaw(t, "/_test/echo", form); resp.StatusCode != http.StatusOK || got != typed {
		t.Errorf("Send again = %d %q, want 200 and the exact text", resp.StatusCode, got)
	}
}

func TestEndedSessionOnHTMXReturnsToThePageThePersonWasOn(t *testing.T) {
	e, _ := endedWith(t, loginOpt{})
	host := strings.TrimPrefix(e.base, "http://")
	for name, c := range map[string]struct{ current, want string }{
		"this site":     {"http://" + host + "/skills/notes?card=3#x", "/auth/login?next=%2Fskills%2Fnotes%3Fcard%3D3"},
		"another site":  {"http://evil.example.com/other", "/auth/login?next=%2F%3Ffrag%3D1"},
		"no header":     {"", "/auth/login?next=%2F%3Ffrag%3D1"},
		"not a url":     {"::", "/auth/login?next=%2F%3Ffrag%3D1"},
		"scheme only":   {"//", "/auth/login?next=%2F%3Ffrag%3D1"},
		"another port":  {"http://127.0.0.1:1/x", "/auth/login?next=%2F%3Ffrag%3D1"},
		"unsafe in url": {"http://" + host + "//evil.example.com", "/auth/login?next=%2F%2Fevil.example.com"},
	} {
		hdr := []string{"HX-Request", "true"}
		if c.current != "" {
			hdr = append(hdr, "HX-Current-URL", c.current)
		}
		resp, _ := e.get(t, e.base+"/?frag=1", hdr...)
		if resp.StatusCode != http.StatusUnauthorized || resp.Header.Get("HX-Redirect") != c.want {
			t.Errorf("%s: %d HX-Redirect %q, want %q", name, resp.StatusCode, resp.Header.Get("HX-Redirect"), c.want)
		}
	}
}

func TestTenantChoiceIsKeptForTheSamePersonAndDroppedForAnother(t *testing.T) {
	e, _ := endedWith(t, loginOpt{tenancy: threeTenants, groups: []string{"ops"}}, func(e *loginEnv) {
		if code := e.pick(t, "gamma"); code != http.StatusSeeOther {
			t.Fatalf("pick = %d", code)
		}
	})
	e.follow(t, e.base+"/") // the same person signs in again
	if resp, _ := e.get(t, e.base+"/"); resp.StatusCode != http.StatusOK || e.svc.principal().TenantID != "gamma" {
		t.Errorf("same person: %d tenant %q, want the chosen gamma", resp.StatusCode, e.svc.principal().TenantID)
	}
	e.issuer.SetLogin(map[string]any{"sub": "bob", "groups": []string{"ops"}})
	e.follow(t, e.base+"/auth/login")
	resp, body := e.get(t, e.base+"/")
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "Choose a tenant") {
		t.Errorf("another person: %d, want the tenant choice: %s", resp.StatusCode, body)
	}
}

func TestLogoutIsNotAGetAndNoRedirectIsSentToTheIssuer(t *testing.T) {
	e := startLogin(t, loginOpt{})
	e.follow(t, e.base+"/")
	if resp, _ := e.get(t, e.base+"/auth/logout"); resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusSeeOther {
		t.Errorf("GET /auth/logout = %d: a cross-site link could sign anybody out", resp.StatusCode)
	}
	if resp, _ := e.get(t, e.base+"/"); resp.StatusCode != http.StatusOK {
		t.Errorf("the session did not survive: %d", resp.StatusCode)
	}
	_, body := e.postRaw(t, "/auth/logout", url.Values{"csrf": {e.cookie("anyskills_csrf")}})
	if strings.Contains(body, "post_logout_redirect_uri") {
		t.Error("post_logout_redirect_uri is sent: Keycloak answers 400 to an unregistered one")
	}
	if got := e.issuer.LogoutHint(); got != "" {
		t.Errorf("the issuer got an end session request before the browser went there: %q", got)
	}
}

func TestLogoutOfAnEndedSessionStillGoesToTheIssuer(t *testing.T) {
	e := ended(t)
	e.get(t, e.base+"/") // the refresh finds the login ended
	resp, body := e.postRaw(t, "/auth/logout", url.Values{"csrf": {e.cookie("anyskills_csrf")}})
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, e.issuer.URL+"/logout?client_id=any-skills-ui") || strings.Contains(body, "id_token_hint") {
		t.Errorf("logout = %d: %s", resp.StatusCode, body)
	}
}

func TestTenantChoiceSurvivesAnOldRowThatIsGone(t *testing.T) {
	e, _ := endedWith(t, loginOpt{tenancy: threeTenants, groups: []string{"ops"}}, func(e *loginEnv) {
		if code := e.pick(t, "gamma"); code != http.StatusSeeOther {
			t.Fatalf("pick = %d", code)
		}
	})
	e.setCookie("anyskills_session", "") // the old row is purged or its cookie lost: no previous login is known
	e.follow(t, e.base+"/")              // the same person signs in again
	if resp, _ := e.get(t, e.base+"/"); resp.StatusCode != http.StatusOK || e.svc.principal().TenantID != "gamma" {
		t.Errorf("same person: %d tenant %q, want the chosen gamma", resp.StatusCode, e.svc.principal().TenantID)
	}
	e.setCookie("anyskills_session", "")
	e.issuer.SetLogin(map[string]any{"sub": "bob", "groups": []string{"ops"}})
	e.follow(t, e.base+"/auth/login")
	resp, body := e.get(t, e.base+"/")
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "Choose a tenant") {
		t.Errorf("another person: %d, want the tenant choice: %s", resp.StatusCode, body)
	}
}

func TestTenantChoicePageOfAnHTMXFragmentReturnsToThePageNotTheFragment(t *testing.T) {
	e := startLogin(t, loginOpt{tenancy: threeTenants, groups: []string{"ops"}})
	e.follow(t, e.base+"/")
	_, body := e.get(t, e.base+"/?fragment=1", "HX-Request", "true", "HX-Current-URL", e.base+"/skills?label=core")
	if !strings.Contains(body, `name="next" value="/skills?label=core"`) || strings.Contains(body, "fragment=1") {
		t.Errorf("the picker returns to the fragment: %s", body)
	}
}
