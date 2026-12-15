package web

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/szymonrychu/any-skills/internal/api"
	"github.com/szymonrychu/any-skills/internal/config"
	"github.com/szymonrychu/any-skills/internal/skills"
)

const (
	sessionCookie = "anyskills_session"
	loginCookie   = "anyskills_login"
	tenantCookie  = "anyskills_tenant"
	loginTTL      = 10 * time.Minute
	httpTimeout   = 10 * time.Second
	loginPath     = "/auth/login"
	callbackPath  = "/auth/callback"
	logoutPath    = "/auth/logout"
	tenantPath    = "/auth/tenant"
	defaultNext   = "/"
)

// OIDCConfig configures browser login (authorization code with PKCE; a public
// client, no client secret). Map, Select, Resolve and Tenants are required.
type OIDCConfig struct {
	Issuer      string
	ClientID    string
	RedirectURL string // the public URL of /auth/callback
	// SessionKey keys the cookie encryption; it is never logged or echoed.
	SessionKey  string
	SigningAlgs []string
	// Map turns the claims of the verified ID token into a principal (subject,
	// groups) at login. Select sets the tenant from the session groups and the
	// skills.TenantHeader value (else the picked tenant) and Resolve applies the
	// admin rules, both on every request.
	Map     func(claims map[string]any, subject string) skills.Principal
	Select  func(p skills.Principal, selected string) (skills.Principal, error)
	Resolve func(skills.Principal) skills.Principal
	// Tenants lists the tenants groups grant; with several the UI shows a picker.
	Tenants func(groups []string) []skills.TenantID
	// SessionTTL is how long a session (and the tenant choice) lasts from
	// sign-in, whatever the ID token's own expiry is; config.DefaultSessionTTL
	// when zero or less. The ID token is verified, expiry included, at the callback only.
	SessionTTL time.Duration
	Now        func() time.Time // time.Now when nil
}

// OIDC is the browser login: the /auth routes and the session authenticator.
// The session is an AES-GCM sealed cookie: no server state, no refresh token
// and no sliding renewal. It ends SessionTTL after sign-in, whatever the ID
// token's expiry; a group removed at the identity provider therefore keeps
// working here until then.
type OIDC struct {
	c        OIDCConfig
	oauth    *oauth2.Config
	verifier *oidc.IDTokenVerifier
	aead     cipher.AEAD
	client   *http.Client
	secure   bool
}

// NewOIDC runs discovery against the issuer and derives the cookie key.
func NewOIDC(ctx context.Context, c OIDCConfig) (*OIDC, error) {
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.SessionTTL <= 0 {
		c.SessionTTL = config.DefaultSessionTTL
	}
	client := &http.Client{Timeout: httpTimeout}
	ctx = oidc.ClientContext(ctx, client)
	p, err := oidc.NewProvider(ctx, c.Issuer)
	if err != nil {
		return nil, fmt.Errorf("oidc discovery: %w", err)
	}
	ep := p.Endpoint()
	ep.AuthStyle = oauth2.AuthStyleInParams
	key, err := hkdf.Key(sha256.New, []byte(c.SessionKey), nil, "any-skills ui session cookie v1", 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &OIDC{
		c:        c,
		oauth:    &oauth2.Config{ClientID: c.ClientID, Endpoint: ep, RedirectURL: c.RedirectURL, Scopes: []string{oidc.ScopeOpenID, "profile"}},
		verifier: p.VerifierContext(ctx, &oidc.Config{ClientID: c.ClientID, SupportedSigningAlgs: c.SigningAlgs, Now: c.Now}),
		aead:     aead,
		client:   client,
		secure:   strings.HasPrefix(c.RedirectURL, "https:"),
	}, nil
}

// session is the session cookie payload: the mapped principal (its tenant
// set only without tenancy.tenants) and when the session ends.
type session struct {
	Subject string   `json:"s"`
	Name    string   `json:"n"`
	Tenant  string   `json:"t"`
	Groups  []string `json:"g"`
	Expiry  int64    `json:"e"`
}

func (s session) principal() skills.Principal {
	return skills.Principal{Subject: s.Subject, Name: s.Name, TenantID: skills.TenantID(s.Tenant), Groups: s.Groups}
}

// origin reads who and where a form was sent from out of a session that has
// ended (the browser still sends its cookies for resendTTL after the sealed
// expiry). It authenticates nothing: it only names the login and the tenant
// that a resend must still match. ok is false when the cookies are gone, forged,
// of another key or older than resendTTL past the end.
func (o *OIDC) origin(r *http.Request) (name, subject, tenant string, ok bool) {
	var s session
	if o.open("session", r, sessionCookie, &s) != nil || s.Subject == "" || !o.c.Now().Before(time.Unix(s.Expiry, 0).Add(resendTTL)) {
		return "", "", "", false
	}
	var c tenantChoice
	selected := ""
	if o.open("tenant", r, tenantCookie, &c) == nil && c.Subject == s.Subject {
		selected = c.Tenant
	}
	if p, err := o.c.Select(s.principal(), selected); err == nil {
		tenant = string(p.TenantID)
	}
	name = s.Name
	if name == "" {
		name = s.Subject
	}
	return name, s.Subject, tenant, true
}

// tenantChoice is the picker cookie payload, bound to the subject and ending
// with the session.
type tenantChoice struct {
	Subject string `json:"s"`
	Tenant  string `json:"t"`
	Expiry  int64  `json:"e"`
}

// pending is the state of a login in progress.
type pending struct {
	State    string `json:"s"`
	Nonce    string `json:"n"`
	Verifier string `json:"v"`
	Next     string `json:"x"`
	Expiry   int64  `json:"e"`
}

// seal encrypts v for one cookie purpose: the purpose is authenticated data,
// so a login cookie is never accepted as a session.
func (o *OIDC) seal(purpose string, v any) (string, error) {
	plain, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, o.aead.NonceSize())
	_, _ = rand.Read(nonce)
	return base64.RawURLEncoding.EncodeToString(o.aead.Seal(nonce, nonce, plain, []byte(purpose))), nil
}

// open reads the cookie name sealed for purpose into v.
func (o *OIDC) open(purpose string, r *http.Request, name string, v any) error {
	c, err := r.Cookie(name)
	if err != nil {
		return err
	}
	return o.openValue(purpose, c.Value, v)
}

// openValue reads a value sealed for purpose into v.
func (o *OIDC) openValue(purpose, value string, v any) error {
	raw, err := base64.RawURLEncoding.DecodeString(value)
	n := o.aead.NonceSize()
	if err != nil || len(raw) < n {
		return errors.New("malformed cookie")
	}
	plain, err := o.aead.Open(nil, raw[:n], raw[n:], []byte(purpose))
	if err != nil {
		return errors.New("cookie rejected")
	}
	return json.Unmarshal(plain, v)
}

// resendTTL is how long the browser keeps the session and tenant cookies past
// their sealed expiry, and how long a resend field stays valid. The sealed
// expiry alone decides whether a session is alive; the extra time only lets the
// "sign-in ended" page name who and where a form was sent from.
const resendTTL = 24 * time.Hour

// setCookie sets (or, with an empty value, clears) an HttpOnly cookie, Secure
// when the public URL is https. SameSite is Lax: the callback is a cross-site
// navigation from the issuer, and a Strict session would be withheld on the
// redirect that follows it; POSTs are covered by the CSRF token.
func (o *OIDC) setCookie(w http.ResponseWriter, name, value string, expires time.Time) {
	c := &http.Cookie{Name: name, Value: value, Path: "/", HttpOnly: true, Secure: o.secure, SameSite: http.SameSiteLaxMode}
	if value == "" {
		c.MaxAge = -1
	} else {
		c.Expires = expires
	}
	http.SetCookie(w, c)
}

// session reads the live session of a request: *skills.Unauthenticated when it
// is missing, forged or expired.
func (o *OIDC) session(r *http.Request) (session, error) {
	var s session
	if err := o.open("session", r, sessionCookie, &s); err != nil {
		return session{}, &skills.Unauthenticated{Reason: "no session"}
	}
	if s.Subject == "" || !o.c.Now().Before(time.Unix(s.Expiry, 0)) {
		return session{}, &skills.Unauthenticated{Reason: "session expired"}
	}
	return s, nil
}

// chosen is the tenant the picker stored for this session ("" when none). It
// is not trusted: Select rejects a choice the groups do not grant.
func (o *OIDC) chosen(r *http.Request, s session) string {
	var c tenantChoice
	if o.open("tenant", r, tenantCookie, &c) != nil || c.Subject != s.Subject || !o.c.Now().Before(time.Unix(c.Expiry, 0)) {
		return ""
	}
	return c.Tenant
}

// authenticator authenticates by the session cookie; a request carrying an
// Authorization header (scripts, tests) goes to bearer instead.
func (o *OIDC) authenticator(bearer api.Authenticator) api.Authenticator {
	return func(r *http.Request) (skills.Principal, error) {
		if r.Header.Get("Authorization") != "" {
			return bearer(r)
		}
		s, err := o.session(r)
		if err != nil {
			return skills.Principal{}, err
		}
		selected := r.Header.Get(skills.TenantHeader)
		if selected == "" {
			selected = o.chosen(r, s)
		}
		if selected == "" && len(o.c.Tenants(s.Groups)) > 1 {
			return skills.Principal{}, errChooseTenant
		}
		p, err := o.c.Select(s.principal(), selected)
		if err != nil {
			if selected == "" && errors.Is(err, skills.ErrForbidden) {
				return skills.Principal{}, errNoTenant
			}
			return skills.Principal{}, err
		}
		return o.c.Resolve(p), nil
	}
}

var (
	// errChooseTenant is a login in several tenants that has chosen none: a
	// page shows the choice, anything else is refused with this text.
	errChooseTenant = skills.Refused(skills.ErrForbidden, "choose a tenant first: open a page and pick one")
	// errNoTenant is a login whose groups grant no tenant at all.
	errNoTenant = skills.Refused(skills.ErrForbidden, "your login is in no tenant: ask an administrator to add one of your groups to a tenant")
)

// loginHeader is the layout's login data: the tenants to offer (only when
// several are granted), the one in force and the page to return to.
type loginHeader struct {
	Tenants []skills.TenantID
	Tenant  skills.TenantID
	Next    string
}

// header returns the layout data of a request with a live session, else nil.
func (o *OIDC) header(r *http.Request) *loginHeader {
	s, err := o.session(r)
	if err != nil {
		return nil
	}
	l := &loginHeader{Next: r.URL.RequestURI()}
	if granted := o.c.Tenants(s.Groups); len(granted) > 1 {
		l.Tenants = granted
		if t := skills.TenantID(o.chosen(r, s)); slices.Contains(granted, t) {
			l.Tenant = t
		}
	}
	return l
}

// redirect sends an unauthenticated browser GET to the login and reports
// whether it did.
func (o *OIDC) redirect(w http.ResponseWriter, r *http.Request, err error) bool {
	if !errors.Is(err, skills.ErrUnauthenticated) || r.Method != http.MethodGet {
		return false
	}
	to := loginPath + "?next=" + url.QueryEscape(r.URL.RequestURI())
	if isHTMX(r) {
		w.Header().Set("HX-Redirect", to)
		w.WriteHeader(http.StatusUnauthorized)
		return true
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
	return true
}

// safeNext keeps the post-login redirect on this site: a path only. Browsers
// strip TAB, CR and LF inside a Location value, so every control byte and the
// backslash are refused outright.
func safeNext(next string) string {
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.ContainsFunc(next, func(r rune) bool { return r < 0x20 || r == 0x7f || r == '\\' }) {
		return defaultNext
	}
	if u, err := url.Parse(next); err != nil || u.Scheme != "" || u.Host != "" {
		return defaultNext
	}
	return next
}

// maxCookie is the most a sealed session cookie may hold: browsers drop a
// cookie of about 4096 bytes silently, which would loop the login.
const maxCookie = 4000

// errCookieTooLarge fails a login whose session (many groups) would not fit.
var errCookieTooLarge = errors.New("session too large for a cookie")

var errLogin = fmt.Errorf("%w: login failed", skills.ErrInvalid)

// registerOIDC mounts the /auth routes and puts the session in front of the
// page authenticator when h.o.OIDC is set. Both POSTs need the CSRF token.
func registerOIDC(mux *http.ServeMux, h *handler) {
	o := h.o.OIDC
	if o == nil {
		return
	}
	h.o.Auth = o.authenticator(h.o.Auth)
	post := func(pattern string, f func(http.ResponseWriter, *http.Request) error) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, api.MaxBody)
			err := h.checkCSRF(r)
			if err == nil {
				err = f(w, r)
			}
			if err != nil {
				h.fail(w, r, err)
			}
		})
	}
	mux.HandleFunc("GET "+loginPath, o.start)
	mux.HandleFunc("GET "+callbackPath, func(w http.ResponseWriter, r *http.Request) {
		if err := o.callback(w, r); err != nil {
			h.o.Log.Debug("ui login failed", "reason", err.Error())
			if errors.Is(err, errCookieTooLarge) {
				h.render(w, r, http.StatusRequestEntityTooLarge, "error.html", map[string]any{"Title": "Error",
					"Message": "login failed: your group memberships are too many to fit in a session cookie; ask an administrator to narrow the groups claim"})
				return
			}
			h.fail(w, r, errLogin)
		}
	})
	post("POST "+tenantPath, o.choose)
	post("POST "+logoutPath, func(w http.ResponseWriter, r *http.Request) error {
		o.setCookie(w, sessionCookie, "", time.Time{})
		o.setCookie(w, tenantCookie, "", time.Time{})
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return nil
	})
}

// choose stores the picked tenant; one the session's groups do not grant is
// skills.ErrForbidden and nothing is stored.
func (o *OIDC) choose(w http.ResponseWriter, r *http.Request) error {
	s, err := o.session(r)
	if err != nil {
		return err
	}
	t := r.PostFormValue("tenant")
	if !slices.Contains(o.c.Tenants(s.Groups), skills.TenantID(t)) {
		return fmt.Errorf("%w: tenant is not granted", skills.ErrForbidden)
	}
	v, err := o.seal("tenant", tenantChoice{Subject: s.Subject, Tenant: t, Expiry: s.Expiry})
	if err != nil {
		return err
	}
	o.setCookie(w, tenantCookie, v, time.Unix(s.Expiry, 0).Add(resendTTL))
	http.Redirect(w, r, safeNext(r.PostFormValue("next")), http.StatusSeeOther)
	return nil
}

func (o *OIDC) start(w http.ResponseWriter, r *http.Request) {
	p := pending{State: rand.Text(), Nonce: rand.Text(), Verifier: oauth2.GenerateVerifier(),
		Next: safeNext(r.URL.Query().Get("next")), Expiry: o.c.Now().Add(loginTTL).Unix()}
	v, err := o.seal("login", p)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	o.setCookie(w, loginCookie, v, time.Unix(p.Expiry, 0))
	http.Redirect(w, r, o.oauth.AuthCodeURL(p.State, oauth2.S256ChallengeOption(p.Verifier), oidc.Nonce(p.Nonce)), http.StatusSeeOther)
}

// callback completes the login. Errors name a category only: they are logged
// at Debug and never carry codes, tokens or claim values.
func (o *OIDC) callback(w http.ResponseWriter, r *http.Request) error {
	var p pending
	if err := o.open("login", r, loginCookie, &p); err != nil || !o.c.Now().Before(time.Unix(p.Expiry, 0)) {
		return errors.New("no login in progress")
	}
	o.setCookie(w, loginCookie, "", time.Time{}) // one attempt per login
	q := r.URL.Query()
	if q.Get("error") != "" {
		return errors.New("issuer refused the login")
	}
	if subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(p.State)) != 1 || q.Get("code") == "" {
		return errors.New("state mismatch")
	}
	ctx := context.WithValue(r.Context(), oauth2.HTTPClient, o.client)
	tok, err := o.oauth.Exchange(ctx, q.Get("code"), oauth2.VerifierOption(p.Verifier))
	if err != nil {
		return errors.New("code exchange failed")
	}
	raw, _ := tok.Extra("id_token").(string)
	id, err := o.verifier.Verify(ctx, raw)
	if err != nil || id.Nonce != p.Nonce || id.Subject == "" {
		return errors.New("id token rejected")
	}
	var claims map[string]any
	if err := id.Claims(&claims); err != nil {
		return errors.New("id token claims unreadable")
	}
	pr := o.c.Map(claims, id.Subject)
	// The ID token is verified above, expiry included; the session then lasts
	// SessionTTL from now, whatever the token's own (often 60 s) expiry is.
	end := o.c.Now().Add(o.c.SessionTTL)
	v, err := o.seal("session", session{Subject: pr.Subject, Name: pr.Name, Tenant: string(pr.TenantID), Groups: pr.Groups, Expiry: end.Unix()})
	if err != nil {
		return err
	}
	if len(v) > maxCookie {
		return errCookieTooLarge
	}
	o.setCookie(w, sessionCookie, v, end.Add(resendTTL))
	o.setCookie(w, tenantCookie, "", time.Time{}) // a new login starts without a stored choice
	http.Redirect(w, r, p.Next, http.StatusSeeOther)
	return nil
}
