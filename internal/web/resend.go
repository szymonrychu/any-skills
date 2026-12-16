package web

import (
	"errors"
	"html/template"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// resendField carries, in one sealed value, who and where a form was sent
// from, so that "Send again" never saves under another login or tenant.
const (
	resendField   = "_resend"
	resendPurpose = "resend"
)

// resendToken is the payload of resendField: the login and the tenant the form
// was sent from, the path it was sent to, and when the field stops counting.
type resendToken struct {
	Subject string `json:"s"`
	Tenant  string `json:"t"`
	Path    string `json:"p"`
	Expiry  int64  `json:"e"`
}

// sessionEnded answers a POST whose browser session ended or cannot be renewed
// at the moment (or that has no chosen tenant yet, when it carries a resend
// field), so the typed text is not lost, and reports whether it did. It never
// runs for a request with an Authorization header, and it echoes the fields
// only after the CSRF check passed for this very request (the same-origin
// header and the token of the browser's own cookie): without that the answer is
// the plain error, with no field in it. A multipart form (a file upload) is not
// echoed.
func (h *handler) sessionEnded(w http.ResponseWriter, r *http.Request, err error) bool {
	if h.o.OIDC == nil || r.Method != http.MethodPost || r.Header.Get("Authorization") != "" {
		return false
	}
	chooser, unavailable := errors.Is(err, errChooseTenant), errors.Is(err, errSignInUnavailable)
	if !chooser && !unavailable && !errors.Is(err, skills.ErrUnauthenticated) {
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, bodyLimit(r.Pattern))
	if cerr := h.checkCSRF(r); cerr != nil {
		if errors.Is(cerr, errCSRF) {
			cerr = err
		}
		h.fail(w, r, cerr)
		return true
	}
	if chooser {
		h.chooserEnded(w, r, err)
		return true
	}
	code, lead := http.StatusUnauthorized, "Your sign-in ended. Nothing was saved."
	if unavailable {
		w.Header().Set("Retry-After", retryAfter)
		code, lead = http.StatusServiceUnavailable, "The sign-in service cannot be reached right now. Nothing was saved, and your sign-in is kept."
	}
	// Only a form that was not resent seals a fresh token from the cookies of
	// the session at hand. A resent one keeps the login and tenant it was first
	// typed as, or shows the text read-only.
	if r.PostForm.Get(resendField) == "" {
		h.endedPage(w, r, code, lead, nil, true)
	} else if tok, ok := h.checkedToken(r); ok {
		h.endedPage(w, r, code, lead, &tok, false)
	} else {
		h.endedPage(w, r, code, "This form could not be tied to the sign-in it was sent from. Nothing was saved.", nil, false)
	}
	return true
}

// chooserEnded answers a POST of a login in several tenants with none chosen:
// only a form with a resend field is kept, the rest stays the plain refusal.
func (h *handler) chooserEnded(w http.ResponseWriter, r *http.Request, err error) {
	tok, ok := h.checkedToken(r)
	if r.PostForm.Get(resendField) == "" {
		h.fail(w, r, err)
		return
	}
	if !ok {
		h.endedPage(w, r, http.StatusForbidden, "This form could not be tied to the sign-in it was sent from. Nothing was saved.", nil, false)
		return
	}
	h.endedPage(w, r, http.StatusForbidden, "No tenant is chosen yet in this browser. Nothing was saved.", &tok, false)
}

// checkedToken opens the resend field of the request: valid, unexpired and for
// this path.
func (h *handler) checkedToken(r *http.Request) (resendToken, bool) {
	var t resendToken
	if h.o.OIDC.m.Open(resendPurpose, r.PostForm.Get(resendField), &t) != nil || !h.o.OIDC.c.Now().Before(time.Unix(t.Expiry, 0)) || t.Path != r.URL.Path {
		return resendToken{}, false
	}
	return t, true
}

// resendGate runs after authentication and the CSRF check, before the handler:
// a form that carries a resend field is sent only by the login and in the
// tenant it was typed in. The field is removed from the form in every case, so
// no handler sees it. It reports whether it answered.
func (h *handler) resendGate(w http.ResponseWriter, r *http.Request, p skills.Principal) bool {
	if h.o.OIDC == nil || r.PostForm.Get(resendField) == "" {
		return false
	}
	tok, ok := h.checkedToken(r)
	if !ok {
		h.endedPage(w, r, http.StatusForbidden, "This form could not be tied to the sign-in it was sent from. Nothing was saved.", nil, false)
		return true
	}
	switch {
	case tok.Subject != p.Subject:
		h.endedPage(w, r, http.StatusForbidden, "You are signed in as a different login than the one this text was typed as. Nothing was saved.", &tok, false)
		return true
	case tok.Tenant != string(p.TenantID):
		h.endedPage(w, r, http.StatusForbidden, "You are in a different tenant than the one this text was typed in. Nothing was saved.", &tok, false)
		return true
	}
	delete(r.PostForm, resendField)
	delete(r.Form, resendField)
	if r.MultipartForm != nil {
		delete(r.MultipartForm.Value, resendField)
	}
	return false
}

// endedPage renders the page that keeps the posted text. With a token it names
// the login and tenant and offers Send again (re-sealing the token); fresh
// seals one from the cookies of the session that ended, and without any it
// shows the text read-only to copy. It sets no-store: the page holds typed text.
func (h *handler) endedPage(w http.ResponseWriter, r *http.Request, code int, lead string, tok *resendToken, fresh bool) {
	o := h.o.OIDC
	data := map[string]any{"Title": "Sign-in ended", "Lead": lead, "Action": safeNext(r.URL.RequestURI())}
	if code == http.StatusServiceUnavailable {
		data["Title"], data["Unavailable"] = "Sign-in service unreachable", true
	}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		data["Multipart"] = true
	} else {
		fields := url.Values{}
		for k, v := range r.PostForm {
			if k != resendField {
				fields[k] = v
			}
		}
		if fresh {
			if name, subject, tenant, ok := o.origin(r); ok && tenant != "" { // no tenant chosen: nothing a token could match
				tok = &resendToken{Subject: subject, Tenant: tenant, Path: r.URL.Path, Expiry: o.c.Now().Add(resendTTL).Unix()}
				data["Who"] = name
			}
		}
		data["Pairs"] = pairs(fields)
		if tok != nil {
			if sealed, err := o.m.Seal(resendPurpose, *tok); err == nil {
				if _, ok := data["Who"]; !ok {
					data["Who"] = tok.Subject
				}
				data["Tenant"] = tok.Tenant
				data["Fields"] = hiddenFields(fields) + template.HTML(`<input type="hidden" name="`+resendField+`" value="`+template.HTMLEscapeString(sealed)+`">`) //nolint:gosec // a literal and an escaped value
			}
		}
	}
	if code == http.StatusUnauthorized && h.o.Resource != nil {
		w.Header().Set("WWW-Authenticate", h.o.Resource.ChallengeFor(r))
	}
	w.Header().Set("Cache-Control", "private, no-store")
	h.render(w, r, code, "sessionended.html", data)
}

// pair is one posted field, shown read-only when it cannot be sent again.
type pair struct{ Name, Value string }

func pairs(form url.Values) []pair {
	var out []pair
	for _, k := range slices.Sorted(maps.Keys(form)) {
		if k == "csrf" {
			continue
		}
		for _, v := range form[k] {
			out = append(out, pair{k, v})
		}
	}
	return out
}

// hiddenFields is the posted form as hidden inputs, in key order, without the
// CSRF token (the page carries its own). Names and values are escaped by
// html/template's escaper; CR, LF and TAB are written as character references
// because a browser would otherwise normalise a raw CR or CRLF in the markup
// and the text would no longer come back byte for byte.
func hiddenFields(form url.Values) template.HTML {
	esc := strings.NewReplacer("\r", "&#13;", "\n", "&#10;", "\t", "&#9;")
	var b strings.Builder
	for _, f := range pairs(form) {
		b.WriteString(`<input type="hidden" name="` + esc.Replace(template.HTMLEscapeString(f.Name)) + `" value="` + esc.Replace(template.HTMLEscapeString(f.Value)) + `">`)
	}
	return template.HTML(b.String()) //nolint:gosec // every byte of the markup above is a literal or escaped
}
