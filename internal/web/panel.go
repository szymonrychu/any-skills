package web

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// registerPanel adds the forms of the side panel: settings, delete, and the
// import of a markdown file into the draft, and the download of the text.
func registerPanel(page pageRegistrar) {
	page("POST /skills/{name}/settings", (*handler).settingsSave)
	page("POST /skills/{name}/delete", (*handler).skillDelete)
	page("POST /skills/{name}/import", (*handler).skillImport)
	page("GET /skills/{name}/SKILL.md", (*handler).download)
}

// settingsForm is the settings of a skill as the form shows them.
type settingsForm struct {
	Name, Description, Trigger, Category string
	Rev                                  int
}

// panelData adds what the side panel shows: the settings form and categories
// for a writer; the lists come from the draft (writer) or the published text.
func (h *handler) panelData(ctx context.Context, p skills.Principal, c caps, data map[string]any, o pageOpts) error {
	if !c.Write {
		return nil
	}
	d, _ := data["Draft"].(skills.Draft)
	cats, err := h.o.Service.Categories(ctx, p)
	if err != nil {
		return err
	}
	data["Categories"] = cats
	set := settingsForm{d.Name, d.Description, d.Trigger, d.Category, d.Rev}
	if o.set != nil {
		set = *o.set
	}
	data["Set"] = set
	return nil
}

// settingsRefused shows a refused settings form on the skill page, with what was
// typed and the revision now (for a stale save).
func (h *handler) settingsRefused(w http.ResponseWriter, r *http.Request, p skills.Principal, name string, set settingsForm, err error) error {
	code, html, ok := h.shown(r.Context(), p, err, "")
	if !ok {
		return err
	}
	if code == http.StatusNotFound {
		code = http.StatusBadRequest
	}
	if st := (*skills.StaleError)(nil); asStale(err, &st) {
		set.Rev = st.Now
	}
	return h.skillPage(w, r, p, pageOpts{name: name, code: code, flash: html, set: &set})
}

func (h *handler) settingsSave(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	name := r.PathValue("name")
	rev, err := revision(r)
	if err != nil {
		return err
	}
	set := settingsForm{
		Name:        strings.TrimSpace(r.PostFormValue("name")),
		Description: strings.TrimSpace(r.PostFormValue("description")),
		Trigger:     strings.TrimSpace(r.PostFormValue("trigger")),
		Category:    strings.TrimSpace(r.PostFormValue("category")),
		Rev:         rev,
	}
	d, err := h.o.Service.UpdateSkill(r.Context(), p, name, skills.SkillPatch{Rev: rev, Name: &set.Name,
		Description: &set.Description, Trigger: &set.Trigger, Category: &set.Category})
	if err != nil {
		return h.settingsRefused(w, r, p, name, set, err)
	}
	http.Redirect(w, r, skillURL(d.Name), http.StatusSeeOther)
	return nil
}

func (h *handler) skillDelete(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	name := r.PathValue("name")
	rev, err := revision(r)
	if err != nil {
		return err
	}
	if err := h.o.Service.DeleteSkill(r.Context(), p, name, rev); err != nil {
		code, html, ok := h.shown(r.Context(), p, err, "")
		if !ok {
			return err
		}
		return h.skillPage(w, r, p, pageOpts{name: name, code: code, flash: html})
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
	return nil
}

// skillImport replaces the draft with an uploaded markdown file.
func (h *handler) skillImport(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	name := r.PathValue("name")
	rev, err := strconv.Atoi(r.PostFormValue("draft_rev"))
	if err != nil {
		return skills.ErrInvalid
	}
	f, head, err := r.FormFile("file")
	if err != nil {
		return h.flashOn(w, r, p, name, skills.Refused(skills.ErrInvalid, "choose a markdown file to import"))
	}
	defer func() { _ = f.Close() }()
	if err := markdownName(head.Filename); err != nil {
		return h.flashOn(w, r, p, name, err)
	}
	if head.Size > skills.MaxMarkdown {
		return h.flashOn(w, r, p, name, skills.Refused(skills.ErrInvalid, "a markdown file is at most 1 MiB"))
	}
	b, err := readAll(f, skills.MaxMarkdown)
	if err != nil {
		return h.flashOn(w, r, p, name, err)
	}
	if _, err := h.o.Service.ImportOutline(r.Context(), p, name, head.Filename, string(b), rev); err != nil {
		return h.flashOn(w, r, p, name, err)
	}
	http.Redirect(w, r, skillURL(name), http.StatusSeeOther)
	return nil
}

// flashOn shows a typed refusal on the skill page, or returns err.
func (h *handler) flashOn(w http.ResponseWriter, r *http.Request, p skills.Principal, name string, err error) error {
	code, html, ok := h.shown(r.Context(), p, err, "")
	if !ok {
		return err
	}
	if code == http.StatusNotFound {
		code = http.StatusBadRequest
	}
	return h.skillPage(w, r, p, pageOpts{name: name, code: code, flash: html})
}

// download sends the published text (or version ?version=) as SKILL.md.
func (h *handler) download(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	v := 0
	if s := r.URL.Query().Get("version"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			return skills.NotFound("version %s", s)
		}
		v = n
	}
	doc, err := h.o.Service.GetSkill(r.Context(), p, r.PathValue("name"), v)
	if err != nil {
		return err
	}
	sendBytes(w, "SKILL.md", "text/markdown; charset=utf-8", "attachment", []byte(doc.Markdown))
	return nil
}

// sendBytes writes a file with a Content-Type that never renders as a page and
// a Content-Disposition with a safe name (nosniff is set on every response).
func sendBytes(w http.ResponseWriter, path, contentType, disposition string, b []byte) {
	hd := w.Header()
	hd.Set("Content-Type", contentType)
	base := baseName(path)
	ascii := strings.Map(func(r rune) rune {
		if r < 0x80 && (r == '.' || r == '-' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			return r
		}
		return '_'
	}, base)
	hd.Set("Content-Disposition", disposition+`; filename="`+ascii+`"; filename*=UTF-8''`+url.PathEscape(base))
	hd.Set("Cache-Control", "private, no-store")
	hd.Set("Content-Length", strconv.Itoa(len(b)))
	_, _ = w.Write(b)
}

func baseName(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		p = p[i+1:]
	}
	if p == "" {
		return "file"
	}
	return p
}
