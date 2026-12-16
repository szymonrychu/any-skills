package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/szymonrychu/any-skills/internal/api"
	"github.com/szymonrychu/any-skills/internal/oidcsession"
	"github.com/szymonrychu/any-skills/internal/skills"
)

const (
	cookieName   = "anyskills" // the prefix of the session and login cookies of oidcsession
	tenantCookie = "anyskills_tenant"
	loginPath    = "/auth/login"
	callbackPath = "/auth/callback"
	logoutPath   = "/auth/logout"
	tenantPath   = "/auth/tenant"
	defaultNext  = "/"
)

// OIDCConfig configures browser login (authorization code with PKCE; a public
// client, no client secret). Sessions, Map, Select, Resolve and Tenants are required.
type OIDCConfig struct {
	Issuer      string
	ClientID    string
	RedirectURL string // the public URL of /auth/callback
	// SessionKey keys the sealing of sessions and cookies; it is never logged or echoed.
	SessionKey  string
	SigningAlgs []string
	// Sessions keeps the sessions: they live in the database, the cookie is only
	// a handle. How long a login lasts is decided by the identity provider.
	Sessions oidcsession.Store
	// Map turns the claims of a verified ID token into a principal (subject,
	// groups), at login and again at every refresh. Select sets the tenant from
	// the session groups and the skills.TenantHeader value (else the picked
	// tenant) and Resolve applies the admin rules, both on every request.
	Map     func(claims map[string]any, subject string) skills.Principal
	Select  func(p skills.Principal, selected string) (skills.Principal, error)
	Resolve func(skills.Principal) skills.Principal
	// Tenants lists the tenants groups grant; with several the UI shows a picker.
	Tenants func(groups []string) []skills.TenantID
	Log     *slog.Logger
	Now     func() time.Time // time.Now when nil
}

// OIDC is the browser login: the /auth routes and the session authenticator,
// on an oidcsession.Manager.
type OIDC struct {
	c          OIDCConfig
	m          *oidcsession.Manager
	publicHost string
}

// NewOIDC runs discovery against the issuer.
func NewOIDC(ctx context.Context, c OIDCConfig) (*OIDC, error) {
	if c.Now == nil {
		c.Now = time.Now
	}
	pub, err := url.Parse(c.RedirectURL)
	if err != nil {
		return nil, fmt.Errorf("oidc redirect url: %w", err)
	}
	m, err := oidcsession.New(ctx, oidcsession.Config{
		Issuer: c.Issuer, ClientID: c.ClientID, RedirectURL: c.RedirectURL, Key: c.SessionKey, Name: cookieName,
		SigningAlgs: c.SigningAlgs, Store: c.Sessions, Log: c.Log, Now: c.Now,
		Map: func(claims map[string]any, subject string) (json.RawMessage, error) {
			p := c.Map(claims, subject)
			return json.Marshal(session{Subject: p.Subject, Name: p.Name, Tenant: string(p.TenantID), Groups: p.Groups})
		},
	})
	if err != nil {
		return nil, err
	}
	return &OIDC{c: c, m: m, publicHost: pub.Host}, nil
}

// session is the identity a session holds: the mapped principal (its tenant
// set only without tenancy.tenants).
type session struct {
	Subject string   `json:"s"`
	Name    string   `json:"n"`
	Tenant  string   `json:"t"`
	Groups  []string `json:"g"`
}

func (s session) principal() skills.Principal {
	return skills.Principal{Subject: s.Subject, Name: s.Name, TenantID: skills.TenantID(s.Tenant), Groups: s.Groups}
}

func identityOf(s oidcsession.Session) (session, error) {
	var id session
	if err := json.Unmarshal(s.Identity, &id); err != nil || id.Subject == "" {
		return session{}, errors.New("session identity unreadable")
	}
	return id, nil
}

// origin reads who and where a form was sent from out of a session that has
// ended (or whose renewal failed). It authenticates nothing: it only names the
// login and the tenant that a resend must still match. ok is false when the
// session is gone, unreadable or ended more than resendTTL ago.
func (o *OIDC) origin(r *http.Request) (name, subject, tenant string, ok bool) {
	os, found := o.m.Origin(r)
	if !found {
		return "", "", "", false
	}
	s, err := identityOf(os)
	if err != nil {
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

// tenantChoice is the picker cookie payload, bound to the subject: a new login
// of the same person keeps it, another person's login ignores it.
type tenantChoice struct {
	Subject string `json:"s"`
	Tenant  string `json:"t"`
}

// open reads the cookie name sealed for purpose into v.
func (o *OIDC) open(purpose string, r *http.Request, name string, v any) error {
	c, err := r.Cookie(name)
	if err != nil {
		return err
	}
	return o.m.Open(purpose, c.Value, v)
}

// resendTTL is how long a resend field stays valid, and how long oidcsession
// keeps the name of an ended session so that the "sign-in ended" page can say
// who a form was sent from. Neither authenticates anything.
const resendTTL = 24 * time.Hour

// errSignInUnavailable is a session that cannot be renewed because the
// identity provider cannot be reached: the session is kept, the page says so.
var errSignInUnavailable = errors.New("the sign-in service cannot be reached right now: your sign-in is kept, try again in a few seconds")

// session reads the live session of a request: *skills.Unauthenticated when
// there is none or it ended, errSignInUnavailable when it cannot be renewed
// now, any other error (the database) as it is.
func (o *OIDC) session(r *http.Request) (session, error) {
	s, err := o.m.Current(r)
	switch {
	case errors.Is(err, oidcsession.ErrNoSession):
		return session{}, &skills.Unauthenticated{Reason: "no session"}
	case errors.Is(err, oidcsession.ErrEnded):
		return session{}, &skills.Unauthenticated{Reason: "sign-in ended"}
	case errors.Is(err, oidcsession.ErrUnavailable):
		return session{}, errSignInUnavailable
	case err != nil:
		return session{}, err
	}
	id, err := identityOf(s)
	if err != nil {
		return session{}, &skills.Unauthenticated{Reason: "no session"}
	}
	return id, nil
}

// chosen is the tenant the picker stored for this session ("" when none). It
// is not trusted: Select rejects a choice the groups do not grant.
func (o *OIDC) chosen(r *http.Request, s session) string {
	var c tenantChoice
	if o.open("tenant", r, tenantCookie, &c) != nil || c.Subject != s.Subject {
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
	to := loginPath + "?next=" + url.QueryEscape(o.nextFor(r))
	if isHTMX(r) {
		w.Header().Set("HX-Redirect", to)
		w.WriteHeader(http.StatusUnauthorized)
		return true
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
	return true
}

// nextFor is the page to come back to after a new sign-in. For an htmx request
// that is the page the person is on (HX-Current-URL, when it is this site), not
// the URL of the fragment.
func (o *OIDC) nextFor(r *http.Request) string {
	if isHTMX(r) {
		if u, err := url.Parse(r.Header.Get("HX-Current-URL")); err == nil && u.Host != "" && u.Host == o.publicHost {
			return u.RequestURI()
		}
	}
	return r.URL.RequestURI()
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
	mux.HandleFunc("GET "+loginPath, func(w http.ResponseWriter, r *http.Request) {
		o.m.Start(w, r, safeNext(r.URL.Query().Get("next")))
	})
	mux.HandleFunc("GET "+callbackPath, func(w http.ResponseWriter, r *http.Request) {
		l, err := o.m.Callback(w, r)
		if err != nil {
			h.o.Log.Debug("ui login failed", "reason", err.Error())
			h.fail(w, r, errLogin)
			return
		}
		if l.Previous.Subject != l.Session.Subject {
			o.m.SetCookie(w, tenantCookie, "") // another person: no stored choice
		}
		http.Redirect(w, r, safeNext(l.Next), http.StatusSeeOther)
	})
	post("POST "+tenantPath, o.choose)
	post("POST "+logoutPath, func(w http.ResponseWriter, r *http.Request) error {
		to, err := o.m.Logout(w, r)
		if err != nil {
			return err
		}
		o.m.SetCookie(w, tenantCookie, "")
		h.leave(w, r, to)
		return nil
	})
}

// leave sends the browser on after a logout. A target on this site is a plain
// redirect. The issuer's end session endpoint is another origin, and a browser
// that enforces form-action 'self' on the redirects of a form POST (Chromium)
// would block it without a word, so the POST is answered with a page of this
// site that navigates there itself (a meta refresh and a link), which no form
// action covers. The logout stays a POST with a CSRF token: a cross-site GET
// cannot sign anybody out.
func (h *handler) leave(w http.ResponseWriter, r *http.Request, to string) {
	if strings.HasPrefix(to, "/") && !strings.HasPrefix(to, "//") {
		http.Redirect(w, r, to, http.StatusSeeOther)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = signedOut.Execute(w, to)
}

// signedOut is the page that carries the browser to the issuer's end session
// endpoint. It is not part of the layout: it has no session left to show.
var signedOut = template.Must(template.New("signedout").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta http-equiv="refresh" content="0;url={{.}}"><title>Signing out</title></head>
<body><p>Signing out. <a href="{{.}}">Continue</a> if nothing happens.</p></body></html>
`))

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
	v, err := o.m.Seal("tenant", tenantChoice{Subject: s.Subject, Tenant: t})
	if err != nil {
		return err
	}
	o.m.SetCookie(w, tenantCookie, v)
	http.Redirect(w, r, safeNext(r.PostFormValue("next")), http.StatusSeeOther)
	return nil
}
