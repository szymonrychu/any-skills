package web

import (
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// registerImport adds the import from GitHub pages: the form, the scan that
// lists what a repository holds at one version, and the import of the picked
// skills (C12, C14). Role and tenant come from the session; the engine refuses
// a caller that may not write.
func registerImport(page pageRegistrar) {
	page("GET /import", func(h *handler, p skills.Principal, w http.ResponseWriter, r *http.Request) error {
		q := r.URL.Query()
		return h.importPage(w, r, p, http.StatusOK, importForm{Repo: q.Get("repo"), Version: q.Get("version"), Folder: q.Get("folder")}, nil, "")
	})
	page("POST /import/scan", (*handler).importScan)
	page("POST /import", (*handler).importRun)
}

// importForm is what was typed into the repository form.
type importForm struct{ Repo, Version, Folder string }

func formOf(r *http.Request) importForm {
	return importForm{
		Repo:    strings.TrimSpace(r.PostFormValue("repo")),
		Version: strings.TrimSpace(r.PostFormValue("version")),
		Folder:  strings.TrimSpace(r.PostFormValue("folder")),
	}
}

// importURL is the import form with the repository and the folder filled in.
func importURL(repo, folder string) string {
	v := url.Values{}
	if repo != "" {
		v.Set("repo", repo)
	}
	if folder != "" && folder != "." {
		v.Set("folder", folder)
	}
	if len(v) == 0 {
		return "/import"
	}
	return "/import?" + v.Encode()
}

// scanRow is one skill of a scan with the controls it gets.
type scanRow struct {
	skills.RepoSkill
	Pick, Checked bool // a checkbox, ticked
	NeedsName     bool // taken: a free name is asked for
	CanOverwrite  bool // edited: the overwrite box
	LocalHref     string
	Head, Rest    string // the description cut at 300 characters, and the rest
}

// scanGroup is the skills of one proposed category.
type scanGroup struct {
	Category string
	ID       string // a slug that is safe in an id: "g" and the position
	Rows     []scanRow
}

type scanView struct {
	skills.RepoScan
	Short  string
	Groups []scanGroup
}

func viewOf(s skills.RepoScan) scanView {
	byCat := map[string][]scanRow{}
	for _, sk := range s.Skills {
		row := scanRow{RepoSkill: sk}
		switch sk.Status {
		case "new", "update":
			row.Pick, row.Checked = true, true
		case "edited":
			row.Pick, row.CanOverwrite = true, true
		case "taken":
			row.Pick, row.NeedsName = true, true
		}
		row.Head, row.Rest = cutText(sk.Description, descCut)
		if sk.Skill != "" {
			row.LocalHref = skillURL(sk.Skill)
		}
		byCat[sk.Category] = append(byCat[sk.Category], row)
	}
	v := scanView{RepoScan: s, Short: shortSHA(s.SHA)}
	for c, rows := range byCat {
		slices.SortFunc(rows, func(a, b scanRow) int { return strings.Compare(a.Path, b.Path) })
		v.Groups = append(v.Groups, scanGroup{Category: c, Rows: rows})
	}
	sort.Slice(v.Groups, func(i, j int) bool { return v.Groups[i].Category < v.Groups[j].Category })
	for i := range v.Groups {
		v.Groups[i].ID = "g" + strconv.Itoa(i)
	}
	return v
}

// descCut is how many characters of a description the scan page shows at once.
const descCut = 300

// cutText splits s after n characters.
func cutText(s string, n int) (head, rest string) {
	r := []rune(s)
	if len(r) <= n {
		return s, ""
	}
	return string(r[:n]), string(r[n:])
}

func shortSHA(s string) string {
	if len(s) > 7 {
		return s[:7]
	}
	return s
}

// importCaps is the writer check of every import page.
func (h *handler) importCaps(r *http.Request, p skills.Principal) (caps, error) {
	c, err := h.capsOf(r.Context(), p)
	if err != nil {
		return c, err
	}
	if !c.Write {
		if slices.Contains(c.Roles, skills.RoleRead) {
			return c, skills.Refused(skills.ErrForbidden, "this login may read skills, not change them")
		}
		return c, skills.ErrForbidden
	}
	return c, nil
}

// importPage shows the form with the typed values, the scan when there is one,
// and a refusal.
func (h *handler) importPage(w http.ResponseWriter, r *http.Request, p skills.Principal, code int, f importForm, scan *skills.RepoScan, flash template.HTML) error {
	c, err := h.importCaps(r, p)
	if err != nil {
		return err
	}
	data := base(p, c, "Import from GitHub", "import")
	data["Form"], data["Flash"] = f, flash
	if scan != nil {
		data["Scan"] = viewOf(*scan)
	}
	h.render(w, r, code, "import.html", data)
	return nil
}

// refused shows a typed error where it came from; a "not found" is a value
// typed into a field here, not a missing page.
func (h *handler) importRefused(w http.ResponseWriter, r *http.Request, p skills.Principal, err error, f importForm, hint string) error {
	code, html, ok := h.shown(r.Context(), p, err, "")
	if !ok {
		return err
	}
	if code == http.StatusNotFound {
		code = http.StatusBadRequest
	}
	if hint != "" {
		html += template.HTML(" " + template.HTMLEscapeString(hint)) //nolint:gosec // escaped
	}
	return h.importPage(w, r, p, code, f, nil, html)
}

func (h *handler) importScan(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	if _, err := h.importCaps(r, p); err != nil {
		return err
	}
	f := formOf(r)
	scan, err := h.o.Service.RepoScan(r.Context(), p, skills.RepoScanInput{Repo: f.Repo, Version: f.Version, Folder: f.Folder})
	if err != nil {
		return h.importRefused(w, r, p, err, f, "")
	}
	return h.importPage(w, r, p, http.StatusOK, f, &scan, "")
}

func (h *handler) importRun(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	c, err := h.importCaps(r, p)
	if err != nil {
		return err
	}
	f := formOf(r)
	in := skills.RepoImportInput{Repo: f.Repo, Version: f.Version, SHA: strings.TrimSpace(r.PostFormValue("sha")),
		Category: strings.TrimSpace(r.PostFormValue("category")), Publish: r.PostFormValue("publish") != ""}
	for _, path := range r.PostForm["pick"] {
		in.Skills = append(in.Skills, skills.RepoPick{
			Path:      path,
			Name:      strings.TrimSpace(r.PostFormValue("name:" + path)),
			Category:  strings.TrimSpace(r.PostFormValue("category:" + path)),
			Overwrite: r.PostFormValue("overwrite:"+path) != "",
		})
	}
	res, err := h.o.Service.RepoImport(r.Context(), p, in)
	if err != nil {
		return h.importRefused(w, r, p, err, f, "Nothing more was imported; scan again to pick from the current version.")
	}
	data := base(p, c, "Import result", "import")
	data["Form"], data["Result"], data["Short"], data["Publish"] = f, res, shortSHA(res.SHA), in.Publish
	data["Rows"] = resultRows(res)
	data["Again"] = importURL(f.Repo, f.Folder)
	h.render(w, r, http.StatusOK, "importresult.html", data)
	return nil
}

// resultRow is one result with the link to its skill.
type resultRow struct {
	skills.RepoResult
	Href string
}

func resultRows(res skills.RepoImport) []resultRow {
	out := make([]resultRow, len(res.Results))
	for i, r := range res.Results {
		out[i] = resultRow{RepoResult: r}
		if r.Skill != "" {
			out[i].Href = skillURL(r.Skill)
		}
	}
	return out
}

// sourceView is the line on a skill page that says where an imported skill
// came from.
type sourceView struct {
	skills.Source
	Link, Short, Look string
}

func newSourceView(s skills.Source) sourceView {
	return sourceView{Source: s, Link: s.URL(), Short: shortSHA(s.SHA), Look: importURL(s.Repo, s.Path)}
}
