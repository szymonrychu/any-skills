package web

import (
	"html/template"
	"net/http"
	"strconv"
	"strings"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// registerDeleted adds the admin page of deleted skills and the way back. Role
// and tenant come from the session; the service refuses everyone but an admin
// (and any agent login), so a writer gets 403 here.
func registerDeleted(page pageRegistrar) {
	page("GET /deleted", func(h *handler, p skills.Principal, w http.ResponseWriter, r *http.Request) error {
		return h.deletedPage(w, r, p, http.StatusOK, "", 0, skills.UndeleteInput{})
	})
	page("POST /deleted/{id}/restore", (*handler).undelete)
}

func (h *handler) deletedPage(w http.ResponseWriter, r *http.Request, p skills.Principal, code int, flash template.HTML, typedID skills.SkillID, typed skills.UndeleteInput) error {
	gone, err := h.o.Service.DeletedSkills(r.Context(), p)
	if err != nil {
		return err
	}
	c, err := h.capsOf(r.Context(), p)
	if err != nil {
		return err
	}
	data := base(p, c, "Deleted skills", "")
	data["Gone"], data["Flash"], data["TypedID"], data["Typed"] = gone, flash, typedID, typed
	h.render(w, r, code, "deleted.html", data)
	return nil
}

func (h *handler) undelete(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	n, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || n <= 0 {
		return skills.ErrNotFound
	}
	in := skills.UndeleteInput{Name: strings.TrimSpace(r.PostFormValue("name")), Category: strings.TrimSpace(r.PostFormValue("category"))}
	d, err := h.o.Service.UndeleteSkill(r.Context(), p, skills.SkillID(n), in)
	if err != nil {
		code, html, ok := h.shown(r.Context(), p, err, "")
		if !ok {
			return err
		}
		if code == http.StatusNotFound {
			code = http.StatusBadRequest
		}
		return h.deletedPage(w, r, p, code, html, skills.SkillID(n), in)
	}
	http.Redirect(w, r, skillURL(d.Name), http.StatusSeeOther)
	return nil
}
