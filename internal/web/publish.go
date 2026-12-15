package web

import (
	"errors"
	"html/template"
	"net/http"
	"strconv"
	"strings"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// registerPublish adds the changes page and the publish form. Publishing over
// the check is the admin's checkbox, here and in the HTTP API only.
func registerPublish(page pageRegistrar) {
	page("GET /skills/{name}/changes", func(h *handler, p skills.Principal, w http.ResponseWriter, r *http.Request) error {
		return h.changesPage(w, r, p, r.PathValue("name"), http.StatusOK, "", nil)
	})
	page("POST /skills/{name}/publish", (*handler).publish)
}

// changesPage shows what publishing would change and the publish form. A
// refusal comes in as flash; findings are listed with file, line and kind.
func (h *handler) changesPage(w http.ResponseWriter, r *http.Request, p skills.Principal, name string, code int, flash template.HTML, note *string) error {
	ctx := r.Context()
	c, err := h.capsOf(ctx, p)
	if err != nil {
		return err
	}
	ch, err := h.o.Service.Changes(ctx, p, name)
	if err != nil {
		return err
	}
	d, err := h.o.Service.GetDraft(ctx, p, name)
	if err != nil {
		return err
	}
	data := base(p, c, "Changes of "+name, "")
	data["Name"], data["Changes"], data["DraftRev"], data["Flash"] = name, ch, d.DraftRev, flash
	data["SkillHref"] = skillURL(name)
	data["Unchanged"] = !d.Changed && d.Version > 0
	if note != nil {
		data["Note"] = *note
	}
	h.render(w, r, code, "changes.html", data)
	return nil
}

func (h *handler) publish(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	name := r.PathValue("name")
	rev, err := strconv.Atoi(r.PostFormValue("draft_rev"))
	if err != nil {
		return skills.ErrInvalid
	}
	note := strings.TrimSpace(r.PostFormValue("note"))
	v, err := h.o.Service.Publish(r.Context(), p, name, skills.PublishInput{DraftRev: rev, Note: note, Override: r.PostFormValue("override") != ""})
	if err != nil {
		code, html, ok := h.shown(r.Context(), p, err, "")
		if !ok {
			return err
		}
		var chk *skills.CheckError
		if !errors.As(err, &chk) && code == http.StatusNotFound {
			code = http.StatusBadRequest
		}
		return h.changesPage(w, r, p, name, code, html, &note)
	}
	http.Redirect(w, r, skillURL(v.Skill), http.StatusSeeOther)
	return nil
}
