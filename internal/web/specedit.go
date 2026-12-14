package web

import (
	"errors"
	"net/http"
	"strings"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// registerSpecEdit adds creating, editing, status changes and approvals.
func registerSpecEdit(page pageRegistrar) {
	page("GET /specs/new", (*handler).specNewForm)
	page("POST /specs", (*handler).specCreate)
	page("GET /specs/{spec}/edit", (*handler).specEditForm)
	page("POST /specs/{spec}", (*handler).specUpdate)
	page("POST /specs/{spec}/status", (*handler).specStatus)
	page("GET /specs/{spec}/approvals", (*handler).approvalsPage)
	page("POST /specs/{spec}/approvals", (*handler).approvalsPost)
}

// formError maps a service error to the status and friendly message a form
// re-renders with; ok is false for errors that belong on the error page.
func formError(err error) (code int, msg string, ok bool) {
	for _, c := range []struct {
		sentinel error
		code     int
	}{{skills.ErrInvalid, http.StatusBadRequest}, {skills.ErrConflict, http.StatusConflict}, {skills.ErrExists, http.StatusConflict}} {
		if errors.Is(err, c.sentinel) {
			return c.code, strings.TrimPrefix(err.Error(), c.sentinel.Error()+": "), true
		}
	}
	if errors.Is(err, skills.ErrForbidden) {
		return http.StatusForbidden, "you are not allowed to do that", true
	}
	return 0, "", false
}

// formFail re-renders name with the error message, or hands err on.
func (h *handler) formFail(w http.ResponseWriter, r *http.Request, err error, name string, data map[string]any) error {
	code, msg, ok := formError(err)
	if !ok {
		return err
	}
	data["Error"] = msg
	h.render(w, r, code, name, data)
	return nil
}

func splitLabels(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' })
}

func editData(p skills.Principal, s skills.Spec, title string, labels string) map[string]any {
	d := map[string]any{"Title": "Edit " + s.Name, "Subject": p.Subject, "Edit": true, "Spec": s, "FormTitle": title, "FormLabels": labels}
	var targets []skills.SpecStatus
	for _, t := range specStatuses {
		if skills.SpecTransition(s.Status, t) == nil {
			targets = append(targets, t)
		}
	}
	d["Targets"] = targets
	return d
}

func (h *handler) specNewForm(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	h.render(w, r, http.StatusOK, "specform.html", map[string]any{"Title": "New spec", "Subject": p.Subject})
	return nil
}

func (h *handler) specCreate(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	in := skills.SpecInput{Name: r.PostFormValue("name"), Title: r.PostFormValue("title"), Labels: splitLabels(r.PostFormValue("labels"))}
	s, err := h.o.Service.CreateSpec(r.Context(), p, in)
	if err != nil {
		return h.formFail(w, r, err, "specform.html", map[string]any{
			"Title": "New spec", "Subject": p.Subject, "Name": in.Name, "FormTitle": in.Title, "FormLabels": r.PostFormValue("labels"),
		})
	}
	http.Redirect(w, r, specURL(s.Name), http.StatusSeeOther)
	return nil
}

func (h *handler) specEditForm(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	v, err := h.o.Service.GetSpec(r.Context(), p, r.PathValue("spec"))
	if err != nil {
		return err
	}
	h.render(w, r, http.StatusOK, "specform.html", editData(p, v.Spec, v.Spec.Title, strings.Join(v.Spec.Labels, ", ")))
	return nil
}

// specMutate applies patch to the spec and redirects to its page; a service
// refusal re-renders the edit form with the message.
func (h *handler) specMutate(p skills.Principal, w http.ResponseWriter, r *http.Request, patch skills.SpecPatch) error {
	name := r.PathValue("spec")
	if _, err := h.o.Service.UpdateSpec(r.Context(), p, name, patch); err != nil {
		v, gerr := h.o.Service.GetSpec(r.Context(), p, name)
		if gerr != nil {
			return gerr
		}
		return h.formFail(w, r, err, "specform.html", editData(p, v.Spec, r.PostFormValue("title"), r.PostFormValue("labels")))
	}
	http.Redirect(w, r, specURL(name), http.StatusSeeOther)
	return nil
}

func (h *handler) specUpdate(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	title, labels := r.PostFormValue("title"), splitLabels(r.PostFormValue("labels"))
	return h.specMutate(p, w, r, skills.SpecPatch{Title: &title, Labels: &labels})
}

func (h *handler) specStatus(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	st := skills.SpecStatus(r.PostFormValue("status"))
	return h.specMutate(p, w, r, skills.SpecPatch{Status: &st})
}

func (h *handler) approvalsData(p skills.Principal, r *http.Request) (map[string]any, error) {
	name := r.PathValue("spec")
	v, err := h.o.Service.GetSpec(r.Context(), p, name)
	if err != nil {
		return nil, err
	}
	list, err := h.o.Service.ListApprovals(r.Context(), p, name)
	if err != nil {
		return nil, err
	}
	ds, err := h.o.Service.ListDecisions(r.Context(), p, skills.DecisionFilter{Spec: v.Spec.Name})
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]skills.Decision, len(ds))
	for _, d := range ds {
		byID[d.ID] = d
	}
	var open, answered, retired []*decisionView
	for _, d := range ds {
		view := newDecisionView(d)
		if !d.Retired() {
			_, view.Replaces, _ = skills.ResolveDecision(byID, d.ID)
		}
		switch {
		case d.Retired():
			retired = append(retired, view)
		case d.Open():
			open = append(open, view)
		default:
			answered = append(answered, view)
		}
	}
	return map[string]any{"Title": "Review of " + name, "Subject": p.Subject, "Spec": v.Spec, "Approvals": list, "CanDecide": v.Spec.Status == skills.SpecReview,
		"Docs": v.Docs, "OpenDecisions": open, "AnsweredDecisions": answered, "RetiredDecisions": retired}, nil
}

func (h *handler) approvalsPage(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	d, err := h.approvalsData(p, r)
	if err != nil {
		return err
	}
	h.render(w, r, http.StatusOK, "approvals.html", d)
	return nil
}

func (h *handler) approvalsPost(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	in := skills.ApprovalInput{Verdict: skills.Verdict(r.PostFormValue("verdict")), Note: r.PostFormValue("note")}
	if _, err := h.o.Service.Approve(r.Context(), p, r.PathValue("spec"), in); err != nil {
		d, derr := h.approvalsData(p, r)
		if derr != nil {
			return derr
		}
		return h.formFail(w, r, err, "approvals.html", d)
	}
	http.Redirect(w, r, specURL(r.PathValue("spec"))+"/approvals", http.StatusSeeOther)
	return nil
}
