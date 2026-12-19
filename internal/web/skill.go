package web

import (
	"context"
	"html/template"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/szymonrychu/any-skills/internal/skillmd"
	"github.com/szymonrychu/any-skills/internal/skills"
)

// registerSkill adds the skill page: the cards of the draft for a writer, the
// published text for a reader.
func registerSkill(page pageRegistrar) {
	page("GET /skills/{name}", func(h *handler, p skills.Principal, w http.ResponseWriter, r *http.Request) error {
		id, _ := strconv.Atoi(r.URL.Query().Get("card"))
		return h.skillPage(w, r, p, pageOpts{name: r.PathValue("name"), code: http.StatusOK, open: skills.CardID(id), edit: r.URL.Query().Get("edit") == "1"})
	})
}

// mine is the text a refused save typed, kept in the editor.
type mine struct{ Title, Body string }

// pageOpts say how to draw the skill page: the card that is selected, whether
// its editor is open, a refusal to show and the text typed into it.
type pageOpts struct {
	name  string
	code  int
	flash template.HTML
	open  skills.CardID
	edit  bool
	mine  *mine
	set   *settingsForm // the settings a refused form typed
}

// cardView is one card of the page.
type cardView struct {
	ID, Parent             skills.CardID
	Position, Depth, Rev   int
	Title                  template.HTML
	RawTitle               string
	BodyHTML               template.HTML
	BodyField              template.HTML // the text area content, see textArea
	Top, Open, Editing     bool
	CanUp, CanDown         bool
	CanIn, CanOut, CanJoin bool
	CanExplode             bool
	Kids, Below            int
	Href                   string
}

// skillView is the page's data.
type skillView struct {
	skills.SkillSummary
	Write bool
}

// hasHeadings reports whether a body holds a heading the parser reads as one
// (not inside a code block), which is what explode turns into cards.
func hasHeadings(body string) bool {
	if !strings.Contains(body, "#") {
		return false
	}
	d, err := skillmd.Parse("x\n\n"+body, "x")
	return err == nil && d.Root != nil && len(d.Root.Children) > 0
}

// textArea is text as the content of a text area: escaped, a CR written as a
// character reference (the HTML parser would turn a literal CR into LF), and a
// newline in front, which the HTML parser drops. The newline is in the template.
func textArea(s string) template.HTML {
	return template.HTML(strings.ReplaceAll(template.HTMLEscapeString(s), "\r", "&#13;")) //nolint:gosec // escaped
}

// titleHTML shows a card title in editing form: plain text, references as links.
func titleHTML(s string) template.HTML {
	refs, err := skillmd.FindRefs(s)
	if err != nil || len(refs) == 0 {
		return template.HTML(template.HTMLEscapeString(s)) //nolint:gosec // escaped
	}
	var b strings.Builder
	pos := 0
	for _, r := range refs {
		b.WriteString(template.HTMLEscapeString(s[pos:r.Start]))
		if r.Name == "" {
			b.WriteString(template.HTMLEscapeString(s[r.Start:r.Stop]))
		} else {
			b.WriteString(`<a href="` + template.HTMLEscapeString(skillURL(r.Name)) + `"><code>` + template.HTMLEscapeString(r.Name) + `</code></a>`)
		}
		pos = r.Stop
	}
	b.WriteString(template.HTMLEscapeString(s[pos:]))
	return template.HTML(b.String()) //nolint:gosec // every piece is escaped
}

// publishedTitleHTML shows a title of a published text: a name in backticks that
// is a mention is a link, other backticks stay text.
func publishedTitleHTML(s string, mentions []string) template.HTML {
	var b strings.Builder
	for {
		i := strings.IndexByte(s, '`')
		j := -1
		if i >= 0 {
			j = strings.IndexByte(s[i+1:], '`')
		}
		if j < 0 {
			b.WriteString(template.HTMLEscapeString(s))
			break
		}
		b.WriteString(template.HTMLEscapeString(s[:i]))
		name := s[i+1 : i+1+j]
		esc := template.HTMLEscapeString(name)
		isMention := false
		for _, m := range mentions {
			isMention = isMention || m == name
		}
		if isMention {
			b.WriteString(`<a href="` + template.HTMLEscapeString(skillURL(name)) + `"><code>` + esc + `</code></a>`)
		} else {
			b.WriteString("<code>" + esc + "</code>")
		}
		s = s[i+j+2:]
	}
	return template.HTML(b.String()) //nolint:gosec // every piece is escaped
}

// draftBodyHTML renders a body of a draft: a reference is a link to the skill.
func draftBodyHTML(body string) template.HTML {
	text, err := skillmd.ReplaceRefs(body, func(r skillmd.Ref) string {
		if r.Name == "" {
			return body[r.Start:r.Stop]
		}
		return "[`" + r.Name + "`](" + skillURL(r.Name) + ")"
	})
	if err != nil {
		text = body
	}
	return renderMarkdown(text, nil)
}

func (h *handler) skillPage(w http.ResponseWriter, r *http.Request, p skills.Principal, o pageOpts) error {
	ctx := r.Context()
	c, err := h.capsOf(ctx, p)
	if err != nil {
		return err
	}
	data := base(p, c, o.name, "")
	data["Flash"] = o.flash
	var cards []cardView
	d, doc, err := h.loadSkill(ctx, p, c, o.name)
	if err != nil {
		return err
	}
	sum := doc.SkillSummary
	if c.Write {
		sum, cards = d.SkillSummary, draftCards(d, o)
		data["DraftRev"], data["Draft"] = d.DraftRev, d
	} else {
		cards = h.publishedCards(doc, o)
		data["Doc"] = doc
	}
	data["Skill"] = skillView{sum, c.Write}
	data["Edit"] = c.Write && sum.Source == nil
	if sum.Source != nil {
		data["Src"] = newSourceView(*sum.Source)
	}
	data["Cards"] = cards
	data["Selected"] = o.open
	data["CategoryHref"] = categoryURL(sum.Category)
	data["SkillHref"] = skillURL(sum.Name)
	if err := h.panelData(ctx, p, c, data, o); err != nil {
		return err
	}
	h.render(w, r, o.code, "skill.html", data)
	return nil
}

// loadSkill reads what the skill page shows: the draft for a writer, the
// published text for a reader. Only the one the caller may read is filled.
func (h *handler) loadSkill(ctx context.Context, p skills.Principal, c caps, name string) (skills.Draft, skills.SkillDoc, error) {
	if c.Write {
		d, err := h.o.Service.GetDraft(ctx, p, name)
		return d, skills.SkillDoc{}, err
	}
	doc, err := h.o.Service.GetSkill(ctx, p, name, 0)
	return skills.Draft{}, doc, err
}

// draftCards lists the cards of a draft in tree order with what each may do.
func draftCards(d skills.Draft, o pageOpts) []cardView {
	sibs := map[skills.CardID]int{} // children of each card, by parent
	for _, c := range d.Cards {
		sibs[c.Parent]++
	}
	out := make([]cardView, len(d.Cards))
	for i, c := range d.Cards {
		below := 0
		for _, n := range d.Cards[i+1:] { // depth is at most 6, so each card is passed at most 6 times
			if n.Depth <= c.Depth {
				break
			}
			below++
		}
		v := cardView{ID: c.ID, Parent: c.Parent, Position: c.Position, Depth: c.Depth, Rev: c.Rev,
			Title: titleHTML(c.Title), RawTitle: c.Title, BodyHTML: draftBodyHTML(c.Body), BodyField: textArea(c.Body),
			Top: c.Parent == 0, Open: c.ID == o.open, Below: below, Href: "?card=" + strconv.FormatInt(int64(c.ID), 10)}
		v.Kids = sibs[c.ID]
		v.Editing = v.Open && o.edit
		if v.Editing && o.mine != nil {
			v.RawTitle, v.BodyField = o.mine.Title, textArea(o.mine.Body)
		}
		if !v.Top {
			v.CanUp, v.CanDown = c.Position > 0, c.Position < sibs[c.Parent]-1
			v.CanIn, v.CanOut, v.CanJoin = c.Position > 0, c.Depth > 2, c.Position > 0
		}
		v.CanExplode = hasHeadings(c.Body)
		out[i] = v
	}
	return out
}

// publishedCards lists the cards of a published text, read only.
func (h *handler) publishedCards(doc skills.SkillDoc, o pageOpts) []cardView {
	parsed, err := skillmd.Parse(doc.Markdown, doc.Name)
	if err != nil {
		slog.Warn("published text does not parse", "skill", doc.Name, "error", err)
		return []cardView{{Title: titleHTML(doc.Name), RawTitle: doc.Name, BodyHTML: renderMarkdown(doc.Markdown, doc.Mentions), Depth: 1, Top: true}}
	}
	var out []cardView
	var walk func(n *skillmd.Node, depth int)
	walk = func(n *skillmd.Node, depth int) {
		out = append(out, cardView{Title: publishedTitleHTML(n.Title, doc.Mentions), RawTitle: n.Title, Depth: depth,
			BodyHTML: renderMarkdown(n.Body, doc.Mentions), Top: depth == 1})
		for _, c := range n.Children {
			walk(c, depth+1)
		}
	}
	walk(parsed.Root, 1)
	return out
}

// cardCtxView is a card with the page it is on, for the card templates.
type cardCtxView struct {
	Root map[string]any
	Card cardView
}

// moveButton is one of the move forms of a card.
type moveButton struct {
	ID         skills.CardID
	Rev        int
	Dir, Label string
	CSRF       any
}
