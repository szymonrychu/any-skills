package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// registerDocs adds the document pages: view, versions, edit form and save.
func registerDocs(page pageRegistrar) {
	page("GET /specs/{spec}/docs/{kind}", (*handler).docPage)
	page("GET /specs/{spec}/docs/{kind}/versions", (*handler).docVersions)
	page("GET /specs/{spec}/docs/{kind}/edit", (*handler).docForm)
	page("POST /specs/{spec}/docs/{kind}", (*handler).docSave)
}

// docKind returns the kind in the path, or ErrNotFound for an unknown one.
func docKind(r *http.Request) (skills.DocKind, error) {
	k := skills.DocKind(r.PathValue("kind"))
	if skills.ValidDocKind(k) != nil {
		return "", skills.ErrNotFound
	}
	return k, nil
}

// splitLines turns a one-per-line textarea into a list, dropping blank lines.
func splitLines(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

func (h *handler) docPage(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	kind, err := docKind(r)
	if err != nil {
		return err
	}
	v := r.URL.Query().Get("version")
	n := 0
	if v != "" {
		if n, err = strconv.Atoi(v); err != nil || n < 1 {
			return skills.ErrInvalid
		}
	}
	spec := r.PathValue("spec")
	d, err := h.o.Service.GetDoc(r.Context(), p, spec, kind, n)
	if err != nil {
		return err
	}
	byID, err := h.decisionsByID(r, p, spec)
	if err != nil {
		return err
	}
	h.render(w, r, http.StatusOK, "doc.html", map[string]any{
		"Title": spec + " " + string(kind), "Subject": p.Subject, "Spec": spec, "Kind": kind, "Doc": d, "Parts": bodyParts(d.Body, byID),
	})
	return nil
}

func (h *handler) docVersions(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	kind, err := docKind(r)
	if err != nil {
		return err
	}
	spec := r.PathValue("spec")
	vs, err := h.o.Service.ListDocs(r.Context(), p, spec, kind)
	if err != nil {
		return err
	}
	h.render(w, r, http.StatusOK, "docversions.html", map[string]any{
		"Title": spec + " " + string(kind) + " versions", "Subject": p.Subject, "Spec": spec, "Kind": kind, "Versions": vs,
	})
	return nil
}

// redirectPlanOutline sends a plan form request to the plan outline: a plan
// is authored as cards, never as a whole body.
func redirectPlanOutline(w http.ResponseWriter, r *http.Request, spec string) {
	http.Redirect(w, r, specURL(spec)+"/outline/plan", http.StatusSeeOther)
}

// docForm prefills the form with the latest version; a kind with no version
// yet gets an empty form. The plan has no form: it redirects to its outline.
func (h *handler) docForm(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	kind, err := docKind(r)
	if err != nil {
		return err
	}
	spec := r.PathValue("spec")
	if kind == skills.DocPlan {
		redirectPlanOutline(w, r, spec)
		return nil
	}
	d, err := h.o.Service.GetDoc(r.Context(), p, spec, kind, 0)
	if err != nil && !errors.Is(err, skills.ErrNotFound) {
		return err
	}
	h.renderForm(w, r, http.StatusOK, p, r.PathValue("spec"), kind, d, "")
	return nil
}

// renderForm shows the edit form for d; msg, when set, is a validation error.
func (h *handler) renderForm(w http.ResponseWriter, r *http.Request, code int, p skills.Principal, spec string, kind skills.DocKind, d skills.Document, msg string) {
	ip := skills.ImplPlan{}
	if d.ImplPlan != nil {
		ip = *d.ImplPlan
	}
	h.render(w, r, code, "docform.html", map[string]any{
		"Title": "Edit " + spec + " " + string(kind), "Subject": p.Subject, "Spec": spec, "Kind": kind, "Doc": d, "Error": msg,
		"Plan": ip, "Constraints": strings.Join(ip.Constraints, "\n"), "ReviewFocus": strings.Join(ip.ReviewFocus, "\n"),
	})
}

func (h *handler) docSave(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	kind, err := docKind(r)
	if err != nil {
		return err
	}
	if kind == skills.DocPlan {
		redirectPlanOutline(w, r, r.PathValue("spec"))
		return nil
	}
	in := skills.DocInput{Kind: kind, Body: r.PostFormValue("body"), Note: r.PostFormValue("note")}
	switch kind {
	case skills.DocResearch:
		in.Topic = r.PostFormValue("topic")
	case skills.DocImplPlan:
		in.ImplPlan = &skills.ImplPlan{
			Goal:         r.PostFormValue("goal"),
			Architecture: r.PostFormValue("architecture"),
			TechStack:    r.PostFormValue("tech_stack"),
			Constraints:  splitLines(r.PostFormValue("constraints")),
			ReviewFocus:  splitLines(r.PostFormValue("review_focus")),
		}
	}
	spec := r.PathValue("spec")
	if _, err := h.o.Service.PutDoc(r.Context(), p, spec, in); err != nil {
		if errors.Is(err, skills.ErrInvalid) {
			d := skills.Document{DocMeta: skills.DocMeta{Topic: in.Topic}, Body: in.Body, ImplPlan: in.ImplPlan}
			h.renderForm(w, r, http.StatusBadRequest, p, spec, kind, d, err.Error())
			return nil
		}
		return err
	}
	http.Redirect(w, r, specURL(spec)+"/docs/"+string(kind), http.StatusSeeOther)
	return nil
}
