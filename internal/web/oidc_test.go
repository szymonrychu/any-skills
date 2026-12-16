package web_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/szymonrychu/any-skills/internal/api"
	"github.com/szymonrychu/any-skills/internal/auth"
	"github.com/szymonrychu/any-skills/internal/auth/authtest"
	"github.com/szymonrychu/any-skills/internal/config"
	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
	"github.com/szymonrychu/any-skills/internal/web"
)

// testKey is a placeholder session key, not a secret.
var testKey = strings.Repeat("k", 32)

// threeTenants grants acme to eng and beta and gamma to ops.
var threeTenants = config.Tenancy{Tenants: []config.TenantConfig{
	{Name: "acme", Groups: []string{"eng"}}, {Name: "beta", Groups: []string{"ops"}}, {Name: "gamma", Groups: []string{"ops"}},
}}

// principalService records the principal of the last Roles call.
type principalService struct {
	skills.Service
	mu  sync.Mutex
	got skills.Principal
}

func (s *principalService) Roles(_ context.Context, p skills.Principal) ([]skills.Role, error) {
	s.mu.Lock()
	s.got = p
	s.mu.Unlock()
	return []skills.Role{skills.RoleRead}, nil
}

// Categories and Skills are what the home page reads after Roles.
func (s *principalService) Categories(context.Context, skills.Principal) ([]skills.Category, error) {
	return nil, nil
}

func (s *principalService) Skills(context.Context, skills.Principal, skills.SkillFilter) ([]skills.SkillSummary, error) {
	return nil, nil
}

func (s *principalService) principal() skills.Principal {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.got
}

type loginOpt struct {
	now     func() time.Time
	tenancy config.Tenancy
	groups  []string          // alice's groups; eng when nil
	https   bool              // the public URL is https (the callback is then called by hand)
	login   map[string]any    // extra claims of the login ID token
	clients map[string]string // auth.agent_clients
	access  time.Duration     // the issuer's token lifetime; an hour when zero
	idle    time.Duration     // how long the issuer keeps a login unused; for ever when zero
}

type loginEnv struct {
	base   string
	client *http.Client
	issuer *authtest.Issuer
	svc    *principalService
}

// startLogin mounts the UI with OIDC login against an in-test issuer; the
// client plays the browser (cookie jar, no automatic redirects).
func startLogin(t *testing.T, o loginOpt) *loginEnv {
	t.Helper()
	if o.tenancy.Tenants == nil {
		o.tenancy.DefaultTenant = "default"
	}
	if o.groups == nil {
		o.groups = []string{"eng"}
	}
	iss := authtest.New(t)
	if o.now != nil {
		iss.SetClock(o.now)
	}
	iss.SetRotation(true)
	if o.access > 0 {
		iss.SetLifetimes(o.access, o.idle)
	} else if o.idle > 0 {
		iss.SetLifetimes(time.Hour, o.idle)
	}
	st, err := store.Open(t.Context(), config.Database{Driver: "sqlite", URL: "file:" + filepath.Join(t.TempDir(), "s.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	claims := map[string]any{"sub": "alice", "groups": o.groups}
	for k, v := range o.login {
		claims[k] = v
	}
	iss.SetLogin(claims)
	ctx := context.Background()
	id := func(p skills.Principal) skills.Principal { return p }
	v, err := auth.New(ctx, config.Auth{OIDC: config.OIDC{Issuer: iss.URL, Audience: authtest.Audience}, Claims: config.Claims{Groups: "groups"}, AgentClients: o.clients}, o.tenancy, id)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewUnstartedServer(nil)
	scheme := "http://"
	if o.https {
		scheme = "https://"
	}
	login, err := web.NewOIDC(ctx, web.OIDCConfig{
		Issuer: iss.URL, ClientID: "any-skills-ui", RedirectURL: scheme + ts.Listener.Addr().String() + "/auth/callback",
		SessionKey: testKey, SigningAlgs: auth.SigningAlgs, Map: v.MapClaims, Select: v.Select, Tenants: v.Tenants, Resolve: id, Now: o.now, Sessions: st.Sessions(), Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	svc := &principalService{}
	ts.Config.Handler = api.New(api.Options{UI: web.NewWithPostPage(web.Options{Service: svc, Auth: v.Authenticate, OIDC: login, Resource: api.NewProtectedResource("http://"+ts.Listener.Addr().String()+"/", iss.URL)})}).Handler()
	ts.Start()
	t.Cleanup(ts.Close)
	jar, _ := cookiejar.New(nil)
	return &loginEnv{base: ts.URL, issuer: iss, svc: svc,
		client: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (e *loginEnv) do(t *testing.T, req *http.Request) (*http.Response, string) {
	t.Helper()
	resp, err := e.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func (e *loginEnv) get(t *testing.T, u string, hdr ...string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, u, nil)
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	return e.do(t, req)
}

func (e *loginEnv) post(t *testing.T, path string, form url.Values) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, e.base+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, _ := e.do(t, req)
	return resp
}

// follow walks redirects until a non-redirect response, like a browser.
func (e *loginEnv) follow(t *testing.T, u string) (*http.Response, string) {
	t.Helper()
	for range 10 {
		resp, body := e.get(t, u)
		if resp.StatusCode < 300 || resp.StatusCode > 399 {
			return resp, body
		}
		next, err := resp.Request.URL.Parse(resp.Header.Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		u = next.String()
	}
	t.Fatal("too many redirects")
	return nil, ""
}

// walkToCallback starts a login and returns the callback URL the issuer sent
// the browser to, on this server, without calling it.
func (e *loginEnv) walkToCallback(t *testing.T) string {
	t.Helper()
	u := e.base + "/auth/login"
	for range 5 {
		resp, _ := e.get(t, u)
		next, err := resp.Request.URL.Parse(resp.Header.Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		if next.Path == "/auth/callback" {
			return e.base + next.RequestURI()
		}
		u = next.String()
	}
	t.Fatal("no callback redirect")
	return ""
}

func (e *loginEnv) cookie(name string) string {
	u, _ := url.Parse(e.base)
	for _, c := range e.client.Jar.Cookies(u) {
		if c.Name == name {
			return c.Value
		}
	}
	return ""
}

func (e *loginEnv) setCookie(name, value string) {
	u, _ := url.Parse(e.base)
	e.client.Jar.SetCookies(u, []*http.Cookie{{Name: name, Value: value, Path: "/"}})
}

func (e *loginEnv) pick(t *testing.T, tenant string) int {
	t.Helper()
	return e.post(t, "/auth/tenant", url.Values{"csrf": {e.cookie("anyskills_csrf")}, "tenant": {tenant}, "next": {"/"}}).StatusCode
}

func wantLoginRedirect(t *testing.T, name string, resp *http.Response) {
	t.Helper()
	if resp.StatusCode != http.StatusSeeOther || !strings.HasPrefix(resp.Header.Get("Location"), "/auth/login") {
		t.Errorf("%s: %d Location %q, want redirect to login", name, resp.StatusCode, resp.Header.Get("Location"))
	}
}

func TestLoginCallbackSetsSessionAndRedirects(t *testing.T) {
	e := startLogin(t, loginOpt{})
	resp, _ := e.get(t, e.base+"/?label=core")
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/auth/login?next=%2F%3Flabel%3Dcore" {
		t.Fatalf("unauthenticated GET = %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	resp, body := e.follow(t, e.base+"/?label=core")
	if resp.StatusCode != http.StatusOK || resp.Request.URL.RequestURI() != "/?label=core" || !strings.Contains(body, "alice") {
		t.Fatalf("login round trip ended at %s = %d: %s", resp.Request.URL, resp.StatusCode, body)
	}
	if p := e.svc.principal(); p.Subject != "alice" || p.TenantID != "default" || len(p.Groups) != 1 || p.Groups[0] != "eng" {
		t.Errorf("principal = %+v", p)
	}
	// An off-site next falls back to /.
	if final, _ := e.follow(t, e.base+"/auth/login?next="+url.QueryEscape("//evil.example.com/x")); final.Request.URL.Host != strings.TrimPrefix(e.base, "http://") {
		t.Errorf("off-site next ended at %s", final.Request.URL)
	}

	// Cookie attributes, on an https public URL.
	s := startLogin(t, loginOpt{https: true})
	resp, _ = s.get(t, s.walkToCallback(t))
	var session *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == "anyskills_session" {
			session = c
		}
	}
	if resp.StatusCode != http.StatusSeeOther || session == nil || !session.Secure || !session.HttpOnly || session.SameSite != http.SameSiteLaxMode {
		t.Errorf("callback = %d, session cookie %+v", resp.StatusCode, session)
	}
}

func TestTamperedOrEndedSessionRedirectsToLogin(t *testing.T) {
	clock := time.Now()
	e := startLogin(t, loginOpt{now: func() time.Time { return clock }})
	e.follow(t, e.base+"/")
	good := e.cookie("anyskills_session")
	b := []byte(good)
	b[len(b)/2] ^= 1
	for name, v := range map[string]string{
		"flipped byte": string(b), "truncated": good[:len(good)/2], "garbage": "not-a-session", "old sealed cookie": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
	} {
		e.setCookie("anyskills_session", v)
		resp, _ := e.get(t, e.base+"/")
		wantLoginRedirect(t, name, resp)
	}
	e.setCookie("anyskills_session", good)
	if resp, _ := e.get(t, e.base+"/"); resp.StatusCode != http.StatusOK {
		t.Fatalf("restored session = %d", resp.StatusCode)
	}
	e.issuer.EndSessions()
	clock = clock.Add(2 * time.Hour) // the token is old: the refresh finds the session ended
	resp, _ := e.get(t, e.base+"/")
	wantLoginRedirect(t, "ended", resp)
}

func TestStateOrPKCEMismatchRejected(t *testing.T) {
	e := startLogin(t, loginOpt{})
	cb := e.walkToCallback(t)
	u, _ := url.Parse(cb)
	q := u.Query()
	q.Set("state", "nope")
	u.RawQuery = q.Encode()
	if r, _ := e.get(t, u.String()); r.StatusCode != http.StatusBadRequest {
		t.Errorf("wrong state = %d, want 400", r.StatusCode)
	}
	// A wrong state finds no login in progress and leaves the real one alone;
	// each login is used once.
	if r, _ := e.get(t, cb); r.StatusCode != http.StatusSeeOther {
		t.Errorf("the real callback after a wrong one = %d, want 303", r.StatusCode)
	}
	if r, _ := e.get(t, cb); r.StatusCode != http.StatusBadRequest {
		t.Errorf("callback used twice = %d, want 400", r.StatusCode)
	}

	// A code issued to one login, redeemed by another login's state and verifier.
	victim := e.walkToCallback(t)
	jar, _ := cookiejar.New(nil)
	attacker := &loginEnv{base: e.base, client: &http.Client{Jar: jar, CheckRedirect: e.client.CheckRedirect}}
	mine, _ := url.Parse(attacker.walkToCallback(t))
	theirs, _ := url.Parse(victim)
	q = mine.Query()
	q.Set("code", theirs.Query().Get("code"))
	mine.RawQuery = q.Encode()
	if r, _ := attacker.get(t, mine.String()); r.StatusCode != http.StatusBadRequest {
		t.Errorf("PKCE mismatch = %d, want 400", r.StatusCode)
	}
	if !e.issuer.BadChallenge() {
		t.Error("issuer saw no PKCE mismatch")
	}
	resp, _ := attacker.get(t, e.base+"/")
	wantLoginRedirect(t, "after PKCE mismatch", resp)
}

func TestManyGroupsNoLongerFillACookie(t *testing.T) {
	groups := make([]string, 400)
	for i := range groups {
		groups[i] = fmt.Sprintf("group-number-%04d", i)
	}
	e := startLogin(t, loginOpt{groups: groups})
	if resp, _ := e.follow(t, e.base+"/"); resp.StatusCode != http.StatusOK || len(e.svc.principal().Groups) != 400 {
		t.Fatalf("400 groups = %d, %d groups seen", resp.StatusCode, len(e.svc.principal().Groups))
	}
	if n := len(e.cookie("anyskills_session")); n > 100 {
		t.Errorf("session cookie is %d bytes: it should be a handle", n)
	}
}

func TestTenantPickerWhenSeveralGrants(t *testing.T) {
	one := startLogin(t, loginOpt{tenancy: threeTenants})
	if resp, body := one.follow(t, one.base+"/"); resp.StatusCode != http.StatusOK || strings.Contains(body, `name="tenant"`) || one.svc.principal().TenantID != "acme" {
		t.Errorf("one grant = %d tenant %q: %s", resp.StatusCode, one.svc.principal().TenantID, body)
	}

	e := startLogin(t, loginOpt{tenancy: threeTenants, groups: []string{"ops"}})
	resp, body := e.follow(t, e.base+"/")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("several grants without a choice = %d, want 200 with the choice page", resp.StatusCode)
	}
	wantAll(t, body, "Choose a tenant", `name="tenant"`, `value="beta"`, `value="gamma"`)
	if strings.Contains(body, `value="acme"`) || strings.Contains(body, `value="beta" selected`) || strings.Contains(body, `value="gamma" selected`) {
		t.Errorf("page offers a tenant that is not granted, or shows one as chosen: %s", body)
	}
	if !strings.Contains(body, `<option value="" selected disabled>`) {
		t.Errorf("sidebar picker shows no placeholder: %s", body)
	}
	if got := strings.Count(body, `<button type="submit" class="primary" name="tenant"`); got != 2 {
		t.Errorf("one button per granted tenant: %d, want 2", got)
	}
	if code := e.post(t, "/_test/post", url.Values{"csrf": {e.cookie("anyskills_csrf")}}).StatusCode; code != http.StatusForbidden {
		t.Errorf("POST without a tenant = %d, want 403", code)
	}
	if code := e.pick(t, "gamma"); code != http.StatusSeeOther {
		t.Fatalf("pick gamma = %d, want 303", code)
	}
	resp, body = e.get(t, e.base+"/")
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `<option value="gamma" selected>`) || e.svc.principal().TenantID != "gamma" {
		t.Errorf("after pick = %d tenant %q: %s", resp.StatusCode, e.svc.principal().TenantID, body)
	}
	if !strings.Contains(body, `<option value="gamma" selected>`) || strings.Contains(body, `value="" selected`) {
		t.Errorf("picker after a pick: %s", body)
	}
	// The selection header wins over the stored choice.
	e.get(t, e.base+"/", skills.TenantHeader, "beta")
	if got := e.svc.principal().TenantID; got != "beta" {
		t.Errorf("tenant with header = %q, want beta", got)
	}
}

func TestTenantCookieNotGrantedIsForbidden(t *testing.T) {
	// alice may use gamma here and picks it ...
	wide := startLogin(t, loginOpt{tenancy: threeTenants, groups: []string{"eng", "ops"}})
	wide.follow(t, wide.base+"/")
	if code := wide.pick(t, "gamma"); code != http.StatusSeeOther {
		t.Fatalf("pick gamma = %d", code)
	}
	// ... but where her groups grant only acme, the same sealed choice is refused.
	e := startLogin(t, loginOpt{tenancy: threeTenants})
	if resp, _ := e.follow(t, e.base+"/"); resp.StatusCode != http.StatusOK {
		t.Fatalf("login = %d", resp.StatusCode)
	}
	if code := e.pick(t, "gamma"); code != http.StatusForbidden {
		t.Errorf("pick of a tenant that is not granted = %d, want 403", code)
	}
	e.setCookie("anyskills_tenant", wide.cookie("anyskills_tenant"))
	if resp, _ := e.get(t, e.base+"/"); resp.StatusCode != http.StatusForbidden {
		t.Errorf("stored choice that is not granted = %d, want 403", resp.StatusCode)
	}
}

func TestLogoutClearsCookies(t *testing.T) {
	e := startLogin(t, loginOpt{})
	e.follow(t, e.base+"/")
	for name, form := range map[string]url.Values{"no token": {}, "wrong token": {"csrf": {"wrong"}}} {
		if resp := e.post(t, "/auth/logout", form); resp.StatusCode != http.StatusForbidden {
			t.Errorf("logout with %s = %d, want 403", name, resp.StatusCode)
		}
	}
	if resp, _ := e.get(t, e.base+"/"); resp.StatusCode != http.StatusOK {
		t.Fatalf("session did not survive a rejected logout: %d", resp.StatusCode)
	}
	resp, body := e.postRaw(t, "/auth/logout", url.Values{"csrf": {e.cookie("anyskills_csrf")}})
	cleared := map[string]bool{}
	for _, c := range resp.Cookies() {
		cleared[c.Name] = c.MaxAge < 0
	}
	if !cleared["anyskills_session"] || !cleared["anyskills_tenant"] {
		t.Errorf("logout cleared %v", cleared)
	}
	// The end session endpoint is another origin: a form POST that redirects
	// there is blocked by form-action 'self' in Chromium, so the POST answers
	// with a page of this site that carries the browser on.
	hint := e.issuer.URL + "/logout?client_id=any-skills-ui&amp;id_token_hint="
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Location") != "" || !strings.Contains(resp.Header.Get("Content-Security-Policy"), "form-action 'self'") ||
		!strings.Contains(body, `<meta http-equiv="refresh" content="0;url=`+hint) || !strings.Contains(body, `<a href="`+e.issuer.URL+"/logout?client_id=any-skills-ui&amp;id_token_hint=") {
		t.Errorf("logout = %d Location %q: %s", resp.StatusCode, resp.Header.Get("Location"), body)
	}
	if e.issuer.Revokes() != 1 {
		t.Errorf("the refresh token was revoked %d times, want 1", e.issuer.Revokes())
	}
	resp, _ = e.get(t, e.base+"/")
	wantLoginRedirect(t, "after logout", resp)
}

func TestBearerHeaderStillWorks(t *testing.T) {
	e := startLogin(t, loginOpt{})
	tok := e.issuer.Token(t, map[string]any{"sub": "bob", "groups": []string{"ops"}})
	resp, body := e.get(t, e.base+"/", "Authorization", "Bearer "+tok)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "bob") || e.svc.principal().Subject != "bob" {
		t.Fatalf("bearer GET / = %d principal %+v: %s", resp.StatusCode, e.svc.principal(), body)
	}
}

func TestUnauthenticatedHTMXRequestIsToldToRedirect(t *testing.T) {
	e := startLogin(t, loginOpt{})
	resp, _ := e.get(t, e.base+"/", "HX-Request", "true")
	if resp.StatusCode != http.StatusUnauthorized || resp.Header.Get("HX-Redirect") != "/auth/login?next=%2F" {
		t.Errorf("= %d HX-Redirect %q", resp.StatusCode, resp.Header.Get("HX-Redirect"))
	}
}

func TestWebSessionIgnoresAgentHeader(t *testing.T) {
	// The login's own client is listed, and the header is forged: neither counts for a session.
	e := startLogin(t, loginOpt{
		login:   map[string]any{"azp": "agent-proxy", "preferred_username": "alice.liddell"},
		clients: map[string]string{"agent-proxy": "agents"},
	})
	resp, _ := e.follow(t, e.base+"/")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login = %d", resp.StatusCode)
	}
	if p := e.svc.principal(); p.Name != "alice.liddell" || p.Agent != "" || p.AgentClient {
		t.Fatalf("session principal = %+v", p)
	}
	resp, _ = e.get(t, e.base+"/", skills.AgentHeader, "implementor")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET with header = %d", resp.StatusCode)
	}
	if p := e.svc.principal(); p.Name != "alice.liddell" || p.Agent != "" || p.AgentClient {
		t.Fatalf("session principal with forged header = %+v", p)
	}
	// A bearer request of a listed client does count.
	tok := e.issuer.Token(t, map[string]any{"azp": "agent-proxy"})
	e.get(t, e.base+"/", "Authorization", "Bearer "+tok, skills.AgentHeader, "implementor")
	if p := e.svc.principal(); p.Agent != "implementor" || !p.AgentClient || p.Name != "agents" {
		t.Fatalf("bearer principal = %+v", p)
	}
}
