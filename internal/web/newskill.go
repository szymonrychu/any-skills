package web

import (
	"errors"
	"html/template"
	"io"
	"net/http"
	"path"
	"slices"
	"strings"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// registerNewSkill adds the new skill form: the fields, or one markdown file.
func registerNewSkill(page pageRegistrar) {
	page("GET /skills/new", func(h *handler, p skills.Principal, w http.ResponseWriter, r *http.Request) error {
		return h.newSkillPage(w, r, p, http.StatusOK, skills.SkillInput{Category: r.URL.Query().Get("category")}, "")
	})
	page("POST /skills", (*handler).createSkill)
}

// newSkillPage shows the form with the entered values.
func (h *handler) newSkillPage(w http.ResponseWriter, r *http.Request, p skills.Principal, code int, in skills.SkillInput, flash template.HTML) error {
	c, err := h.capsOf(r.Context(), p)
	if err != nil {
		return err
	}
	if !c.Write {
		if slices.Contains(c.Roles, skills.RoleRead) {
			return skills.Refused(skills.ErrForbidden, "this login may read skills, not change them")
		}
		return skills.ErrForbidden
	}
	cats, err := h.o.Service.Categories(r.Context(), p)
	if err != nil {
		return err
	}
	data := base(p, c, "New skill", "new")
	data["In"], data["Categories"], data["Flash"] = in, cats, flash
	h.render(w, r, code, "newskill.html", data)
	return nil
}

// markdownName is the text for a file that is not markdown (C7).
func markdownName(name string) error {
	name = path.Base(strings.ReplaceAll(name, "\\", "/"))
	switch strings.ToLower(path.Ext(name)) {
	case ".md", ".markdown":
		return nil
	}
	return skills.Refused(skills.ErrInvalid, "only markdown files (.md or .markdown) can be imported, not "+name)
}

func (h *handler) createSkill(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	in := skills.SkillInput{
		Name:        strings.TrimSpace(r.FormValue("name")),
		Category:    strings.TrimSpace(r.FormValue("category")),
		Description: strings.TrimSpace(r.FormValue("description")),
		Trigger:     strings.TrimSpace(r.FormValue("trigger")),
		Markdown:    r.FormValue("markdown"),
	}
	d, err := h.createFrom(r, p, &in)
	if err == nil {
		http.Redirect(w, r, skillURL(d.Name), http.StatusSeeOther)
		return nil
	}
	if code, html, ok := h.shown(r.Context(), p, err, ""); ok {
		if code == http.StatusNotFound { // a name typed in a field, not a missing page
			code = http.StatusBadRequest
		}
		return h.newSkillPage(w, r, p, code, in, html)
	}
	return err
}

// createFrom creates the skill; a file in the form replaces the markdown field.
func (h *handler) createFrom(r *http.Request, p skills.Principal, in *skills.SkillInput) (skills.Draft, error) {
	f, head, err := r.FormFile("file")
	switch {
	case errors.Is(err, http.ErrMissingFile):
	case err != nil:
		return skills.Draft{}, skills.ErrInvalid
	default:
		defer func() { _ = f.Close() }()
		if err := markdownName(head.Filename); err != nil {
			return skills.Draft{}, err
		}
		b, err := io.ReadAll(io.LimitReader(f, skills.MaxMarkdown+1))
		if err != nil {
			return skills.Draft{}, skills.ErrInvalid
		}
		in.Markdown = string(b)
	}
	return h.o.Service.CreateSkill(r.Context(), p, *in)
}
