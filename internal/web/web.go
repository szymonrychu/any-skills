// Package web is the browser front end of skills.Service: server-rendered pages
// (html/template, vendored htmx, one stylesheet, all embedded). It talks only
// to skills.Service, behind the same api.Authenticator as the JSON API.
//
// Each page area lives in its own file with a register<Area> function that New
// calls once; a new area adds its file, its templates and one line to New.
package web

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/szymonrychu/any-skills/internal/api"
	"github.com/szymonrychu/any-skills/internal/skills"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

// csp forbids everything but same-origin scripts, styles and forms: the
// vendored htmx is served from /static and no page carries an inline script or style.
const csp = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; font-src 'self'; connect-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'"

// uploadMax bounds a file upload form: the largest file plus the form around it.
const uploadMax = skills.MaxFileBytes + 1<<20

// bodyLimit is the largest body a POST pattern may send.
func bodyLimit(pattern string) int64 {
	if pattern == "POST /skills/{name}/files" {
		return uploadMax
	}
	return api.MaxBody
}

const csrfCookie = "anyskills_csrf"

// Options configure New.
type Options struct {
	Service skills.Service
	// Auth is the same Authenticator the JSON API uses; every page needs it.
	Auth api.Authenticator
	// Resource, when set (token authentication), is named in the
	// WWW-Authenticate header of every 401, as the API does.
	Resource *api.ProtectedResource
	// OIDC, when set, is browser login (oidc.go): the session cookie
	// authenticates a page (a bearer header still goes to Auth).
	OIDC *OIDC
	Log  *slog.Logger
}

type handler struct {
	o    Options
	tmpl *template.Template
}

// pageFunc renders one page for the authenticated principal; a returned error
// becomes the error page (see fail).
type pageFunc func(*handler, skills.Principal, http.ResponseWriter, *http.Request) error

// pageRegistrar mounts a pageFunc behind guard.
type pageRegistrar func(pattern string, f pageFunc)

// New builds the UI handler; mount it at "/".
func New(o Options) http.Handler {
	return build(o, areas...)
}

// areas are the page areas New mounts.
var areas = []func(pageRegistrar){registerHome, registerCategories, registerNewSkill, registerGraph, registerHistory, registerSkill, registerCards, registerPanel, registerFiles, registerPublish, registerVersions, registerDeleted, registerImport}

// build mounts the given areas; tests add their own.
func build(o Options, areas ...func(pageRegistrar)) http.Handler {
	h, _ := assemble(o, areas...)
	return h
}

// assemble is build that also lists the POST patterns the areas registered.
func assemble(o Options, areas ...func(pageRegistrar)) (http.Handler, []string) {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	static, err := fs.Sub(staticFS, "static")
	if err != nil {
		panic(err)
	}
	funcs := template.FuncMap{
		"asset":   assetURLs(static),
		"fileURL": fileURL,
		"ts":      func(t time.Time) string { return t.UTC().Format("2006-01-02 15:04") },
		"ctx":     func(root map[string]any, c cardView) cardCtxView { return cardCtxView{Root: root, Card: c} },
		"mv": func(v cardCtxView, dir, label string) moveButton {
			return moveButton{ID: v.Card.ID, Rev: v.Card.Rev, Dir: dir, Label: label, CSRF: v.Root["CSRF"]}
		},
	}
	h := &handler{o: o, tmpl: template.Must(template.New("").Funcs(funcs).ParseFS(templateFS, "templates/*.html"))}
	mux := http.NewServeMux()
	mux.Handle("GET /static/", http.StripPrefix("/static/", cached(http.FileServerFS(static))))
	var posts []string
	page := func(pattern string, f pageFunc) {
		if strings.HasPrefix(pattern, "POST ") {
			posts = append(posts, pattern)
		}
		mux.HandleFunc(pattern, h.guard(f))
	}
	for _, a := range areas {
		a(page)
	}
	registerOIDC(mux, h)
	var root http.Handler = mux
	if o.OIDC != nil {
		root = o.OIDC.m.Middleware(mux) // one session resolution per request
	}
	return secure(root), posts
}

// assetURLs returns the template func that names a static file with a short
// hash of its bytes in the query, computed once, so a changed file is a new URL
// and the hour of caching on /static never keeps a deploy from a browser.
func assetURLs(static fs.FS) func(string) (string, error) {
	sums := map[string]string{}
	err := fs.WalkDir(static, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(static, p)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		sums[p] = hex.EncodeToString(sum[:5])
		return nil
	})
	if err != nil {
		panic(err)
	}
	return func(name string) (string, error) {
		v, ok := sums[name]
		if !ok {
			return "", fmt.Errorf("no static file %q", name)
		}
		return "/static/" + name + "?v=" + v, nil
	}
}

func cached(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=3600")
		next.ServeHTTP(w, r)
	})
}

// secure sets the security headers on every response.
func secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hd := w.Header()
		hd.Set("Content-Security-Policy", csp)
		hd.Set("X-Content-Type-Options", "nosniff")
		hd.Set("Referrer-Policy", "no-referrer")
		hd.Set("Vary", "HX-Request")
		next.ServeHTTP(w, r)
	})
}

// guard authenticates, bounds the body, checks CSRF on POST and maps errors.
func (h *handler) guard(f pageFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, err := h.o.Auth(r)
		if err != nil && h.sessionEnded(w, r, err) {
			return
		}
		if err == nil && r.Method == http.MethodPost {
			r.Body = http.MaxBytesReader(w, r.Body, bodyLimit(r.Pattern))
			err = h.checkCSRF(r)
		}
		if err == nil && r.Method == http.MethodPost && h.resendGate(w, r, p) {
			return
		}
		if err == nil {
			err = f(h, p, w, r)
		}
		if err != nil {
			h.failFor(w, r, p, err)
		}
	}
}

var errCSRF = errors.New("csrf token mismatch")

// errBadForm is a body that is not the form it says it is (a missing or broken
// multipart boundary, a bad encoding).
var errBadForm = skills.Refused(skills.ErrInvalid, "the form could not be read: send it again from the page")

// checkCSRF verifies the double-submit token (cookie against form field) and
// refuses requests the browser marks cross-site.
func (h *handler) checkCSRF(r *http.Request) error {
	if s := r.Header.Get("Sec-Fetch-Site"); s != "" && s != "same-origin" && s != "none" {
		return errCSRF
	}
	c, err := r.Cookie(csrfCookie)
	if err != nil || c.Value == "" {
		return errCSRF
	}
	// A multipart form (a file upload) carries the token in its own part.
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		err = r.ParseMultipartForm(1 << 20)
	} else {
		err = r.ParseForm()
	}
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return err
		}
		return errBadForm
	}
	if subtle.ConstantTimeCompare([]byte(c.Value), []byte(r.PostFormValue("csrf"))) != 1 {
		return errCSRF
	}
	return nil
}

// csrfToken returns the request's token, issuing the cookie when absent.
func csrfToken(w http.ResponseWriter, r *http.Request) string {
	if c, err := r.Cookie(csrfCookie); err == nil && c.Value != "" {
		return c.Value
	}
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	tok := base64.RawURLEncoding.EncodeToString(b)
	http.SetCookie(w, &http.Cookie{Name: csrfCookie, Value: tok, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil})
	return tok
}

// fail is failFor without a caller, for the paths before authentication.
func (h *handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	h.failFor(w, r, skills.Principal{}, err)
}

// publicText is the text of an error that is written for the caller (C7, notes
// for Tasks 8 to 14): the typed errors only. Anything else may wrap store or
// driver text and gets a fixed message.
func publicText(err error) (string, bool) {
	var (
		ref *skills.Refusal
		men *skills.MentionedError
		stl *skills.StaleError
		unk *skills.UnknownSkillError
		chk *skills.CheckError
	)
	switch {
	case errors.As(err, &ref), errors.As(err, &men), errors.As(err, &stl), errors.As(err, &unk), errors.As(err, &chk):
		return err.Error(), true
	}
	return "", false
}

// statusOf is the HTTP status of an error and its fixed message.
func statusOf(err error) (int, string) {
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig):
		return http.StatusRequestEntityTooLarge, "the request is too large"
	case errors.Is(err, skills.ErrUnauthenticated):
		return http.StatusUnauthorized, "unauthenticated"
	case errors.Is(err, errCSRF):
		return http.StatusForbidden, "request rejected: missing or wrong CSRF token"
	case errors.Is(err, skills.ErrForbidden):
		return http.StatusForbidden, "forbidden"
	case errors.Is(err, skills.ErrNotFound):
		return http.StatusNotFound, "not found"
	case errors.Is(err, skills.ErrExists), errors.Is(err, skills.ErrConflict):
		return http.StatusConflict, "conflict"
	case errors.Is(err, skills.ErrInvalid):
		return http.StatusBadRequest, "invalid input"
	case errors.Is(err, skills.ErrNotImplemented):
		return http.StatusNotImplemented, "not implemented"
	case errors.Is(err, errSignInUnavailable):
		return http.StatusServiceUnavailable, errSignInUnavailable.Error()
	case errors.Is(err, skills.ErrUnavailable):
		return http.StatusBadGateway, "unavailable"
	}
	return http.StatusInternalServerError, "internal error"
}

// failFor renders a fixed message per class, or the text of a typed error with
// the names in it as links; the detail of anything else is only logged.
func (h *handler) failFor(w http.ResponseWriter, r *http.Request, p skills.Principal, err error) {
	if h.o.OIDC != nil && h.o.OIDC.redirect(w, r, err) {
		return
	}
	if errors.Is(err, errChooseTenant) && r.Method == http.MethodGet {
		h.render(w, r, http.StatusOK, "tenants.html", map[string]any{"Title": "Choose a tenant"})
		return
	}
	code, msg := statusOf(err)
	data := map[string]any{"Title": "Error", "Message": msg}
	if code == http.StatusServiceUnavailable {
		data["Title"] = "Sign-in service unreachable"
		w.Header().Set("Retry-After", retryAfter)
	}
	if text, ok := publicText(err); ok {
		data["Message"] = text
		if p.TenantID != "" {
			data["MessageHTML"] = h.linked(r.Context(), p, text, "")
		}
	}
	if code == http.StatusUnauthorized && h.o.Resource != nil {
		w.Header().Set("WWW-Authenticate", h.o.Resource.ChallengeFor(r))
	}
	if code == http.StatusInternalServerError {
		h.o.Log.Error("ui request failed", "error", err)
	}
	h.render(w, r, code, "error.html", data)
}

// render executes the named page into a buffer first, so a template error
// cannot leave a half-written page.
func (h *handler) render(w http.ResponseWriter, r *http.Request, code int, name string, data map[string]any) {
	if _, ok := data["Subject"]; !ok {
		data["Subject"] = ""
	}
	if h.o.OIDC != nil {
		data["Login"] = h.o.OIDC.header(r)
	}
	if _, ok := data["Nav"]; !ok {
		data["Nav"] = ""
	}
	if _, ok := data["CSRF"]; !ok {
		data["CSRF"] = csrfToken(w, r)
	}
	retargetHTMX(w, r, code)
	var buf bytes.Buffer
	if err := h.tmpl.ExecuteTemplate(&buf, name, data); err != nil {
		h.o.Log.Error("ui render failed", "page", name, "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(code)
	_, _ = w.Write(buf.Bytes())
}

// retryAfter is the Retry-After of a 503: oidcsession tries again after 5 seconds.
const retryAfter = "5"

// retargetHTMX makes a full page answer to an htmx request replace the body.
// htmx swaps no 4xx or 5xx answer unless the layout's responseHandling says so
// (it does for 401, 403 and 503), and without a target the whole layout would land inside a
// partial hx-target. Every page of those statuses goes through render.
func retargetHTMX(w http.ResponseWriter, r *http.Request, code int) {
	if isHTMX(r) && (code == http.StatusUnauthorized || code == http.StatusForbidden || code == http.StatusServiceUnavailable) {
		w.Header().Set("HX-Retarget", "body")
		w.Header().Set("HX-Reswap", "innerHTML")
	}
}

func isHTMX(r *http.Request) bool { return r.Header.Get("HX-Request") == "true" }
