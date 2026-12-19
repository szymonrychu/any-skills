package web

import (
	"context"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// caps is what the caller's roles allow, for the pages and their forms.
type caps struct {
	Roles        []skills.Role
	Write, Admin bool
}

// capsOf reads the caller's roles from the service, which decides them from the
// session's groups and tenant.
func (h *handler) capsOf(ctx context.Context, p skills.Principal) (caps, error) {
	roles, err := h.o.Service.Roles(ctx, p)
	if err != nil {
		return caps{}, err
	}
	return caps{Roles: roles, Write: slices.Contains(roles, skills.RoleWrite), Admin: slices.Contains(roles, skills.RoleAdmin)}, nil
}

// base is the data every page needs: title, navigation and the caller.
func base(p skills.Principal, c caps, title, nav string) map[string]any {
	return map[string]any{"Title": title, "Nav": nav, "Subject": p.Subject, "Tenant": p.TenantID, "Roles": c.Roles, "Write": c.Write, "Admin": c.Admin}
}

func skillURL(name string) string    { return "/skills/" + url.PathEscape(name) }
func categoryURL(name string) string { return "/?category=" + url.QueryEscape(name) }

// visible lists the skills the caller may see: every live skill for a writer,
// the published ones for a reader.
func (h *handler) visible(ctx context.Context, p skills.Principal, c caps, category string) ([]skills.SkillSummary, error) {
	return h.o.Service.Skills(ctx, p, skills.SkillFilter{Category: category, Drafts: c.Write})
}

// linked escapes text and turns the skill and category names in it into links,
// so a refusal that names skills can be followed. first, when set, is a
// category name that starts the text. The names are the caller's own tenant's.
func (h *handler) linked(ctx context.Context, p skills.Principal, text, first string) template.HTML {
	type target struct{ name, href string }
	var targets []target
	if c, err := h.capsOf(ctx, p); err == nil {
		if list, err := h.visible(ctx, p, c, ""); err == nil {
			for _, s := range list {
				targets = append(targets, target{s.Name, skillURL(s.Name)})
			}
		}
		if cats, err := h.o.Service.Categories(ctx, p); err == nil {
			for _, ct := range cats {
				if !slices.ContainsFunc(targets, func(t target) bool { return t.name == ct.Name }) {
					targets = append(targets, target{ct.Name, categoryURL(ct.Name)})
				}
			}
		}
	}
	sort.SliceStable(targets, func(i, j int) bool { return len(targets[i].name) > len(targets[j].name) })
	word := func(b byte) bool { return b == '-' || (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') }
	var out strings.Builder
	plain := 0
	for i := 0; i < len(text); i++ {
		if !word(text[i]) || (i > 0 && word(text[i-1])) {
			continue
		}
		if first != "" && i == 0 && strings.HasPrefix(text, first) && (len(text) == len(first) || !word(text[len(first)])) {
			out.WriteString(template.HTMLEscapeString(text[plain:i]))
			out.WriteString(`<a href="` + template.HTMLEscapeString(categoryURL(first)) + `">` + template.HTMLEscapeString(first) + `</a>`)
			i += len(first) - 1
			plain = i + 1
			continue
		}
		for _, t := range targets {
			if strings.HasPrefix(text[i:], t.name) && (i+len(t.name) == len(text) || !word(text[i+len(t.name)])) {
				out.WriteString(template.HTMLEscapeString(text[plain:i]))
				out.WriteString(`<a href="` + template.HTMLEscapeString(t.href) + `">` + template.HTMLEscapeString(t.name) + `</a>`)
				i += len(t.name) - 1
				plain = i + 1
				break
			}
		}
	}
	out.WriteString(template.HTMLEscapeString(text[plain:]))
	return template.HTML(out.String()) //nolint:gosec // every piece is escaped above
}

// shown reports whether err is one whose text is shown on the page it came
// from (a typed error), with the status and the text, names as links.
func (h *handler) shown(ctx context.Context, p skills.Principal, err error, first string) (int, template.HTML, bool) {
	text, ok := publicText(err)
	if !ok {
		return 0, "", false
	}
	code, _ := statusOf(err)
	return code, h.linked(ctx, p, text, first), true
}

// row is one skill of a list.
type row struct {
	skills.SkillSummary
	Line  string
	Write bool // the viewer is a writer, so drafts and changes are shown
}

func rowsOf(list []skills.SkillSummary, write bool) []row {
	out := make([]row, len(list))
	for i, s := range list {
		out[i] = row{s, s.Line(), write}
	}
	return out
}

// group is one category with its skills.
type group struct {
	Category skills.Category
	Skills   []row
}

const latestPublishes = 10

type homeParts struct {
	Found     []row
	Groups    []group
	Latest    []skills.SkillSummary
	Deleted   int
	searchErr error
}

func (h *handler) homeOf(ctx context.Context, p skills.Principal, c caps, q, only string) (homeParts, error) {
	var out homeParts
	if q != "" {
		found, err := h.o.Service.SearchSkills(ctx, p, q, 50)
		out.searchErr = err
		out.Found = rowsOf(found, c.Write)
	} else {
		list, err := h.visible(ctx, p, c, only)
		if err != nil {
			return out, err
		}
		cats, err := h.o.Service.Categories(ctx, p)
		if err != nil {
			return out, err
		}
		byCat := map[string][]skills.SkillSummary{}
		for _, s := range list {
			byCat[s.Category] = append(byCat[s.Category], s)
		}
		for _, ct := range cats {
			if only != "" && ct.Name != only {
				continue
			}
			if len(byCat[ct.Name]) == 0 && !c.Write {
				continue
			}
			out.Groups = append(out.Groups, group{ct, rowsOf(byCat[ct.Name], c.Write)})
		}
		if only == "" {
			published := slices.DeleteFunc(slices.Clone(list), func(s skills.SkillSummary) bool { return s.Version == 0 })
			sort.SliceStable(published, func(i, j int) bool { return published[i].PublishedAt.After(published[j].PublishedAt) })
			if len(published) > latestPublishes {
				published = published[:latestPublishes]
			}
			out.Latest = published
		}
	}
	if c.Admin {
		gone, err := h.o.Service.DeletedSkills(ctx, p)
		if err != nil {
			return out, err
		}
		out.Deleted = len(gone)
	}
	return out, nil
}

// registerHome mounts the home page: categories with their skills, search and
// the latest publishes.
func registerHome(page pageRegistrar) {
	page("GET /{$}", func(h *handler, p skills.Principal, w http.ResponseWriter, r *http.Request) error {
		return h.home(w, r, p, http.StatusOK, "")
	})
}

// home renders the home page; flash is the text of a refused form, as HTML.
func (h *handler) home(w http.ResponseWriter, r *http.Request, p skills.Principal, code int, flash template.HTML) error {
	ctx := r.Context()
	c, err := h.capsOf(ctx, p)
	if err != nil {
		return err
	}
	data := base(p, c, "Home", "home")
	data["Flash"] = flash
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	only := r.URL.Query().Get("category")
	data["Q"], data["Only"] = q, only
	parts, err := h.homeOf(ctx, p, c, q, only)
	if err != nil {
		return err
	}
	if q != "" {
		if parts.searchErr != nil {
			if status, html, ok := h.shown(ctx, p, parts.searchErr, ""); ok {
				data["Flash"], code = html, status
			} else {
				return parts.searchErr
			}
		}
		data["Found"] = parts.Found
		data["Searched"] = true
	} else {
		data["Groups"] = parts.Groups
		if only == "" {
			data["Latest"] = parts.Latest
		}
	}
	if c.Admin {
		data["Deleted"] = strconv.Itoa(parts.Deleted)
	}
	h.render(w, r, code, "home.html", data)
	return nil
}
