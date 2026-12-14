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
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"errors"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"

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
	return build(o, registerSpecs, registerSpecEdit, registerDocs, registerOutline, registerTasks, registerGraph, registerDecisions)
}

// build mounts the given areas; tests add their own.
func build(o Options, areas ...func(pageRegistrar)) http.Handler {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	h := &handler{o: o, tmpl: template.Must(template.New("").Funcs(template.FuncMap{
		"specURL":    specURL,
		"edgeCtx":    pair,
		"ctx":        pair,
		"docURL":     docURL,
		"markdown":   renderMarkdown,
		"specIcon":   specIcon,
		"statusIcon": statusIcon,
	}).ParseFS(templateFS, "templates/*.html"))}
	static, err := fs.Sub(staticFS, "static")
	if err != nil {
		panic(err)
	}
	mux := http.NewServeMux()
	mux.Handle("GET /static/", http.StripPrefix("/static/", cached(http.FileServerFS(static))))
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/specs", http.StatusSeeOther)
	})
	page := func(pattern string, f pageFunc) { mux.HandleFunc(pattern, h.guard(f)) }
	for _, a := range areas {
		a(page)
	}
	registerOIDC(mux, h)
	return secure(mux)
}

// pair passes the page data along with one item into a nested template.
func pair(root map[string]any, l any) map[string]any { return map[string]any{"Root": root, "Link": l} }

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
		if err == nil && r.Method == http.MethodPost {
			r.Body = http.MaxBytesReader(w, r.Body, api.MaxBody)
			err = h.checkCSRF(r)
		}
		if err == nil {
			err = f(h, p, w, r)
		}
		if err != nil {
			h.fail(w, r, err)
		}
	}
}

var errCSRF = errors.New("csrf token mismatch")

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
	if err := r.ParseForm(); err != nil {
		return err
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

// fail renders a fixed message per class; the detail is only logged.
func (h *handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	if h.o.OIDC != nil && h.o.OIDC.redirect(w, r, err) {
		return
	}
	var code int
	var msg string
	switch {
	case errors.Is(err, skills.ErrUnauthenticated):
		code, msg = http.StatusUnauthorized, "unauthenticated"
	case errors.Is(err, errCSRF):
		code, msg = http.StatusForbidden, "request rejected: missing or wrong CSRF token"
	case errors.Is(err, skills.ErrForbidden):
		code, msg = http.StatusForbidden, "forbidden"
	case errors.Is(err, skills.ErrNotFound):
		code, msg = http.StatusNotFound, "not found"
	case errors.Is(err, skills.ErrExists), errors.Is(err, skills.ErrConflict):
		code, msg = http.StatusConflict, "conflict"
	case errors.Is(err, skills.ErrInvalid):
		code, msg = http.StatusBadRequest, "invalid input"
	case errors.Is(err, skills.ErrNotImplemented):
		code, msg = http.StatusNotImplemented, "not implemented"
	default:
		code, msg = http.StatusInternalServerError, "internal error"
	}
	if code == http.StatusUnauthorized && h.o.Resource != nil {
		w.Header().Set("WWW-Authenticate", h.o.Resource.Challenge())
	}
	if code == http.StatusInternalServerError {
		h.o.Log.Error("ui request failed", "error", err)
	}
	h.render(w, r, code, "error.html", map[string]any{"Title": "Error", "Message": msg})
}

// render executes the named page into a buffer first, so a template error
// cannot leave a half-written page.
func (h *handler) render(w http.ResponseWriter, r *http.Request, code int, name string, data map[string]any) {
	if _, ok := data["Subject"]; !ok {
		data["Subject"] = ""
	}
	data["Nav"] = navSection(r.URL.Path)
	if h.o.OIDC != nil {
		data["Login"] = h.o.OIDC.header(r)
	}
	if _, ok := data["Back"]; !ok {
		data["Back"] = r.URL.RequestURI()
	}
	if _, ok := data["CSRF"]; !ok {
		data["CSRF"] = csrfToken(w, r)
	}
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

// navSection is the sidebar entry a path belongs to: specs (spec pages and
// their documents, outlines and graphs), tasks or history.
func navSection(path string) string {
	for _, s := range []string{"specs", "tasks", "history"} {
		if path == "/"+s || strings.HasPrefix(path, "/"+s+"/") {
			return s
		}
	}
	return ""
}

func isHTMX(r *http.Request) bool { return r.Header.Get("HX-Request") == "true" }
