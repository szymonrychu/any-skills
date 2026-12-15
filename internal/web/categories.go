package web

import (
	"net/http"
	"strconv"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// registerCategories adds the category forms of the home page. The role and the
// tenant come from the session, and the service checks both.
func registerCategories(page pageRegistrar) {
	page("POST /categories", (*handler).categoryCreate)
	page("POST /categories/{name}", (*handler).categoryRename)
	page("POST /categories/{name}/delete", (*handler).categoryDelete)
}

// revision reads the hidden revision field the form is based on.
func revision(r *http.Request) (int, error) {
	rev, err := strconv.Atoi(r.PostFormValue("rev"))
	if err != nil {
		return 0, skills.ErrInvalid
	}
	return rev, nil
}

// categoryDone sends the browser back to the home page, or shows the refusal on
// it when the error is one whose text may be shown.
func (h *handler) categoryDone(w http.ResponseWriter, r *http.Request, p skills.Principal, err error, first string) error {
	if err == nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return nil
	}
	if code, html, ok := h.shown(r.Context(), p, err, first); ok {
		return h.home(w, r, p, code, html)
	}
	return err
}

func (h *handler) categoryCreate(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	_, err := h.o.Service.CreateCategory(r.Context(), p, r.PostFormValue("name"))
	return h.categoryDone(w, r, p, err, "")
}

func (h *handler) categoryRename(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	rev, err := revision(r)
	if err == nil {
		_, err = h.o.Service.UpdateCategory(r.Context(), p, r.PathValue("name"), r.PostFormValue("new_name"), rev)
	}
	return h.categoryDone(w, r, p, err, "")
}

func (h *handler) categoryDelete(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	rev, err := revision(r)
	if err == nil {
		err = h.o.Service.DeleteCategory(r.Context(), p, r.PathValue("name"), rev)
	}
	return h.categoryDone(w, r, p, err, r.PathValue("name"))
}
