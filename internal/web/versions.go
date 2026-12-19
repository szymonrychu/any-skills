package web

import (
	"net/http"
	"strconv"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// registerVersions adds the list of versions, one version read only, and the
// restore form (a writer's).
func registerVersions(page pageRegistrar) {
	page("GET /skills/{name}/versions", (*handler).versionList)
	page("GET /skills/{name}/versions/{n}", (*handler).versionPage)
	page("POST /skills/{name}/restore", (*handler).restore)
}

// draftRevOf is the revision of the draft for a writer, 0 for a reader, and
// whether the writer may change the skill: not when it was imported.
func (h *handler) draftRevOf(r *http.Request, p skills.Principal, c caps, name string) (int, bool, error) {
	if !c.Write {
		return 0, false, nil
	}
	d, err := h.o.Service.GetDraft(r.Context(), p, name)
	return d.DraftRev, d.Source == nil, err
}

func (h *handler) versionList(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	name := r.PathValue("name")
	c, err := h.capsOf(r.Context(), p)
	if err != nil {
		return err
	}
	vs, err := h.o.Service.Versions(r.Context(), p, name)
	if err != nil {
		return err
	}
	rev, edit, err := h.draftRevOf(r, p, c, name)
	if err != nil {
		return err
	}
	data := base(p, c, "Versions of "+name, "")
	data["Name"], data["Versions"], data["DraftRev"], data["SkillHref"], data["Edit"] = name, vs, rev, skillURL(name), edit
	h.render(w, r, http.StatusOK, "versions.html", data)
	return nil
}

func (h *handler) versionPage(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	name := r.PathValue("name")
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil || n < 1 {
		return skills.NotFound("version %s", r.PathValue("n"))
	}
	c, err := h.capsOf(r.Context(), p)
	if err != nil {
		return err
	}
	doc, err := h.o.Service.GetSkill(r.Context(), p, name, n)
	if err != nil {
		return err
	}
	rev, edit, err := h.draftRevOf(r, p, c, name)
	if err != nil {
		return err
	}
	data := base(p, c, name+" version "+strconv.Itoa(n), "")
	data["Name"], data["N"], data["Doc"], data["DraftRev"], data["SkillHref"], data["Edit"] = name, n, doc, rev, skillURL(name), edit
	data["Cards"] = h.publishedCards(doc, pageOpts{})
	h.render(w, r, http.StatusOK, "version.html", data)
	return nil
}

// restore makes a version the draft and leads to the changes page.
func (h *handler) restore(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	name := r.PathValue("name")
	v, err1 := strconv.Atoi(r.PostFormValue("version"))
	rev, err2 := strconv.Atoi(r.PostFormValue("draft_rev"))
	if err1 != nil || err2 != nil {
		return skills.ErrInvalid
	}
	if _, err := h.o.Service.Restore(r.Context(), p, name, v, rev); err != nil {
		return h.flashOn(w, r, p, name, err)
	}
	http.Redirect(w, r, skillURL(name)+"/changes", http.StatusSeeOther)
	return nil
}
