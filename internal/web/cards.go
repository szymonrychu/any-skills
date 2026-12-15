package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/szymonrychu/any-skills/internal/skillmd"
	"github.com/szymonrychu/any-skills/internal/skills"
)

// registerCards adds the card forms of the skill page. Role and tenant come
// from the session; the service checks both and the revision of every card.
func registerCards(page pageRegistrar) {
	page("POST /skills/{name}/cards", (*handler).cardAdd)
	page("POST /cards/{id}/save", (*handler).cardSave)
	page("POST /cards/{id}/move", (*handler).cardMove)
	page("POST /cards/{id}/split", (*handler).cardSplit)
	page("POST /cards/{id}/join", (*handler).cardJoin)
	page("POST /cards/{id}/explode", (*handler).cardExplode)
	page("POST /cards/{id}/delete", (*handler).cardDelete)
}

// cardCtx is the card a form is about, as it is now.
type cardCtx struct {
	id    skills.CardID
	card  skills.Card
	skill string
	rev   int
	r     *http.Request
	p     skills.Principal
}

func cardURL(skill string, id skills.CardID, edit bool) string {
	u := skillURL(skill) + "?card=" + strconv.FormatInt(int64(id), 10)
	if edit {
		u += "&edit=1"
	}
	return u + "#card-" + strconv.FormatInt(int64(id), 10)
}

// cardOp loads the card of the path, runs f and redirects to the card it
// returns; a refusal is shown on the skill page (or the stale page).
func (h *handler) cardOp(p skills.Principal, w http.ResponseWriter, r *http.Request, editing bool, f func(cardCtx) (skills.CardID, error)) error {
	n, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || n <= 0 {
		return skills.ErrNotFound
	}
	card, name, err := h.o.Service.GetCard(r.Context(), p, skills.CardID(n))
	if err != nil {
		return err
	}
	rev, err := revision(r)
	if err != nil {
		return err
	}
	cc := cardCtx{id: card.ID, card: card, skill: name, rev: rev, r: r, p: p}
	next, err := f(cc)
	if err != nil {
		return h.cardRefused(w, r, p, cc, editing, err)
	}
	http.Redirect(w, r, cardURL(name, next, false), http.StatusSeeOther)
	return nil
}

// cardRefused shows a refusal: a stale revision on the stale page with both
// texts, any other typed error on the skill page with the typed text kept.
func (h *handler) cardRefused(w http.ResponseWriter, r *http.Request, p skills.Principal, cc cardCtx, editing bool, err error) error {
	var typed *mine
	if editing {
		if _, ok := r.PostForm["title"]; ok {
			body, _, _ := formBody(r)
			typed = &mine{Title: r.PostFormValue("title"), Body: body}
		}
	}
	var st *skills.StaleError
	if errors.As(err, &st) {
		data := base(p, caps{}, "Nothing was saved", "")
		c, cerr := h.capsOf(r.Context(), p)
		if cerr == nil {
			data = base(p, c, "Nothing was saved", "")
		}
		data["Text"], data["Skill"], data["Back"] = err.Error(), cc.skill, skillURL(cc.skill)
		data["CardID"], data["Rev"] = cc.id, st.Now
		if typed != nil {
			data["Mine"] = map[string]any{"Title": typed.Title, "BodyField": textArea(typed.Body)}
		}
		h.render(w, r, http.StatusConflict, "stale.html", data)
		return nil
	}
	if code, html, ok := h.shown(r.Context(), p, err, ""); ok {
		if code == http.StatusNotFound { // a name typed into a card, not a missing page
			code = http.StatusBadRequest
		}
		return h.skillPage(w, r, p, pageOpts{name: cc.skill, code: code, flash: html, open: cc.id, edit: typed != nil, mine: typed})
	}
	return err
}

// formBody is the text of the form: body_json (a JSON string) when present,
// else body. ok is false when the form carries neither.
func formBody(r *http.Request) (string, bool, error) {
	if v, ok := r.PostForm["body_json"]; ok && len(v) > 0 {
		var s string
		if err := json.Unmarshal([]byte(v[0]), &s); err != nil {
			return "", true, errBadForm
		}
		return s, true, nil
	}
	if v, ok := r.PostForm["body"]; ok && len(v) > 0 {
		return v[0], true, nil
	}
	return "", false, nil
}

// lf turns every line break into LF, as a browser's text area value does.
func lf(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

// save writes the title and text of the form when they differ from the card
// (a save without an edit changes nothing, not even the revision) and returns
// the card as it is after.
func (h *handler) save(cc cardCtx) (skills.Card, error) {
	card := cc.card
	body, hasBody, err := formBody(cc.r)
	if err != nil {
		return card, err
	}
	patch := skills.CardPatch{Rev: cc.rev}
	if t, ok := cc.r.PostForm["title"]; ok && len(t) > 0 && t[0] != card.Title {
		patch.Title = &t[0]
	}
	if hasBody && lf(body) != lf(card.Body) {
		patch.Body = &body
	}
	if patch.Title == nil && patch.Body == nil {
		return card, nil
	}
	return h.o.Service.UpdateCard(cc.r.Context(), cc.p, cc.id, patch)
}

func (h *handler) cardSave(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	return h.cardOp(p, w, r, true, func(cc cardCtx) (skills.CardID, error) {
		_, err := h.save(cc)
		return cc.id, err
	})
}

// cardSplit saves what the editor holds, then cuts the text at the offset the
// browser counted (a line break is one character). When the cut is refused
// after the save, the card gets its text back, so a refusal changes nothing.
func (h *handler) cardSplit(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	return h.cardOp(p, w, r, true, func(cc cardCtx) (skills.CardID, error) {
		at, err := strconv.Atoi(strings.TrimSpace(cc.r.PostFormValue("at")))
		if err != nil || at < 1 {
			return 0, skills.Refused(skills.ErrInvalid, "the split offset must be a whole number of characters, 1 or more: put the cursor where the text is cut")
		}
		title := strings.TrimSpace(cc.r.PostFormValue("split_title"))
		if title == "" {
			return 0, skills.Refused(skills.ErrInvalid, "the new card needs a title")
		}
		if err := h.checkSplit(cc, at, title); err != nil {
			return 0, err
		}
		card, err := h.save(cc)
		if err != nil {
			return 0, err
		}
		cut, err := h.o.Service.SplitCard(cc.r.Context(), cc.p, cc.id, card.Rev, characterOffset(card.Body, at), title)
		if err != nil {
			if card.Rev != cc.card.Rev {
				old := cc.card
				if _, rerr := h.o.Service.UpdateCard(cc.r.Context(), cc.p, cc.id, skills.CardPatch{Rev: card.Rev, Title: &old.Title, Body: &old.Body}); rerr != nil {
					return 0, rerr
				}
			}
			return 0, err
		}
		return cut[0].ID, nil
	})
}

// characterOffset turns an offset counted with every line break as one
// character into the offset in the text itself, where CRLF is two.
func characterOffset(body string, n int) int {
	norm, i := 0, 0
	rs := []rune(body)
	for ; i < len(rs); i++ {
		if norm == n {
			return i
		}
		if rs[i] == '\r' && i+1 < len(rs) && rs[i+1] == '\n' {
			i++
		}
		norm++
	}
	if norm == n {
		return utf8.RuneCountInString(body)
	}
	return n + (len(rs) - norm)
}

func (h *handler) cardJoin(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	return h.cardOp(p, w, r, false, func(cc cardCtx) (skills.CardID, error) {
		c, err := h.o.Service.JoinCard(cc.r.Context(), cc.p, cc.id, cc.rev)
		return c.ID, err
	})
}

func (h *handler) cardExplode(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	return h.cardOp(p, w, r, false, func(cc cardCtx) (skills.CardID, error) {
		_, err := h.o.Service.ExplodeCard(cc.r.Context(), cc.p, cc.id, cc.rev)
		return cc.id, err
	})
}

func (h *handler) cardDelete(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	return h.cardOp(p, w, r, false, func(cc cardCtx) (skills.CardID, error) {
		return cc.card.Parent, h.o.Service.DeleteCard(cc.r.Context(), cc.p, cc.id, cc.rev)
	})
}

// cardMove is a button (dir: up, down, in, out) or a drop (after or first_under).
func (h *handler) cardMove(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	return h.cardOp(p, w, r, false, func(cc cardCtx) (skills.CardID, error) {
		var in skills.CardMove
		var err error
		if dir := cc.r.PostFormValue("dir"); dir != "" {
			if cc.card.Parent == 0 {
				return 0, skills.Refused(skills.ErrInvalid, "the top card cannot be moved")
			}
			if in, err = h.step(cc, dir); err != nil {
				return 0, err
			}
		} else {
			if in, err = h.drop(cc); err != nil {
				return 0, err
			}
		}
		_, err = h.o.Service.MoveCard(cc.r.Context(), cc.p, cc.id, in)
		return cc.id, err
	})
}

// step works out where a button moves the card, from the draft as it is now.
func (h *handler) step(cc cardCtx, dir string) (skills.CardMove, error) {
	d, err := h.o.Service.GetDraft(cc.r.Context(), cc.p, cc.skill)
	if err != nil {
		return skills.CardMove{}, err
	}
	var sibs []skills.Card
	var parent skills.Card
	for _, c := range d.Cards {
		if c.Parent == cc.card.Parent {
			sibs = append(sibs, c)
		}
		if c.ID == cc.card.Parent {
			parent = c
		}
	}
	idx := 0
	for i, c := range sibs {
		if c.ID == cc.id {
			idx = i
		}
	}
	in := skills.CardMove{Rev: cc.rev, Parent: cc.card.Parent}
	pos := idx
	switch dir {
	case "up":
		if idx == 0 {
			return in, skills.Refused(skills.ErrInvalid, "the card is already the first of its level")
		}
		pos--
	case "down":
		if idx == len(sibs)-1 {
			return in, skills.Refused(skills.ErrInvalid, "the card is already the last of its level")
		}
		pos++
	case "in":
		if idx == 0 {
			return in, skills.Refused(skills.ErrInvalid, "there is no card before this one to move it under")
		}
		in.Parent, pos = sibs[idx-1].ID, -1
	case "out":
		if parent.Parent == 0 {
			return in, skills.Refused(skills.ErrInvalid, "the card is already at the first level under the top card")
		}
		in.Parent = parent.Parent
		pos = parent.Position + 1
	default:
		return in, skills.ErrInvalid
	}
	if pos >= 0 {
		in.Position = &pos
	}
	return in, nil
}

// cardAdd adds a card under a parent (0 for the top card of an empty skill).
func (h *handler) cardAdd(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	name := r.PathValue("name")
	parent, err := strconv.ParseInt(r.PostFormValue("parent"), 10, 64)
	if err != nil || parent < 0 {
		return skills.ErrInvalid
	}
	in := skills.CardInput{Parent: skills.CardID(parent), Title: strings.TrimSpace(r.PostFormValue("title")), Body: r.PostFormValue("body")}
	c, err := h.o.Service.AddCard(r.Context(), p, name, in)
	if err != nil {
		if code, html, ok := h.shown(r.Context(), p, err, ""); ok {
			if code == http.StatusNotFound {
				code = http.StatusBadRequest
			}
			return h.skillPage(w, r, p, pageOpts{name: name, code: code, flash: html, open: skills.CardID(parent)})
		}
		return err
	}
	http.Redirect(w, r, cardURL(name, c.ID, true), http.StatusSeeOther)
	return nil
}

// drop works out where a dropped card goes from the card it follows (after,
// with after_rev and the parent the page showed it under) or the parent it
// becomes the first child of (first_under), against the draft as it is now.
func (h *handler) drop(cc cardCtx) (skills.CardMove, error) {
	in := skills.CardMove{Rev: cc.rev}
	d, err := h.o.Service.GetDraft(cc.r.Context(), cc.p, cc.skill)
	if err != nil {
		return in, err
	}
	find := func(id skills.CardID) (skills.Card, bool) {
		for _, c := range d.Cards {
			if c.ID == id {
				return c, true
			}
		}
		return skills.Card{}, false
	}
	pos := 0
	if v := cc.r.PostFormValue("first_under"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if _, ok := find(skills.CardID(n)); err != nil || n <= 0 || !ok {
			return in, skills.ErrNotFound
		}
		in.Parent = skills.CardID(n)
	} else {
		after, err1 := strconv.ParseInt(cc.r.PostFormValue("after"), 10, 64)
		parent, err2 := strconv.ParseInt(cc.r.PostFormValue("parent"), 10, 64)
		got, err3 := strconv.Atoi(cc.r.PostFormValue("after_rev"))
		if err1 != nil || err2 != nil || err3 != nil || after <= 0 || parent < 0 {
			return in, skills.ErrInvalid
		}
		nb, ok := find(skills.CardID(after))
		if !ok {
			return in, skills.ErrNotFound
		}
		if nb.Parent != skills.CardID(parent) || nb.Rev != got {
			return in, &skills.StaleError{What: "card " + strconv.FormatInt(after, 10), Got: got, Now: nb.Rev, Title: nb.Title, Text: nb.Body}
		}
		if nb.ID == cc.id {
			return in, skills.Refused(skills.ErrInvalid, "a card cannot be placed after itself")
		}
		in.Parent, pos = nb.Parent, nb.Position+1
		if cc.card.Parent == nb.Parent && cc.card.Position < pos { // positions count without the moved card
			pos--
		}
	}
	in.Position = &pos
	return in, nil
}

// checkSplit runs the split on the text the card will have, in memory, with
// the engine's refusals, so a refused split leaves the revision and the history
// alone. The engine stays the judge: it checks again, and when it still
// refuses (the check here only has the card's text, not its place in the
// whole document) cardSplit puts the card back.
func (h *handler) checkSplit(cc cardCtx, at int, title string) error {
	body := cc.card.Body
	if b, ok, err := formBody(cc.r); err != nil {
		return err
	} else if ok && lf(b) != lf(body) {
		eol := "\n"
		if strings.Count(body, "\r\n")*2 > strings.Count(body, "\n") {
			eol = "\r\n"
		}
		body = skillmd.MergeEOL(body, b, eol)
	}
	if t := strings.TrimSpace(title); utf8.RuneCountInString(t) > 200 || strings.ContainsAny(t, "\r\n\u0085\u2028\u2029") {
		return skills.Refused(skills.ErrInvalid, "a card title is one line of 1 to 200 characters")
	}
	off := characterOffset(body, at)
	size := utf8.RuneCountInString(body)
	if off <= 0 || off >= size {
		return skills.Refused(skills.ErrInvalid, fmt.Sprintf("offset %d is not inside the text of the card (1 to %d)", off, size-1))
	}
	refs, err := skillmd.FindRefs(body)
	if err != nil {
		return nil // the engine says what is wrong with the text
	}
	for _, r := range refs {
		if start, stop := utf8.RuneCountInString(body[:r.Start]), utf8.RuneCountInString(body[:r.Stop]); off > start && off < stop {
			return skills.Refused(skills.ErrInvalid, fmt.Sprintf("offset %d is inside a reference; cut before or after it", off))
		}
	}
	d, err := skillmd.Parse("# t\n\n## c\n\n"+body+"\n", "t")
	if err != nil || d.Root == nil || len(d.Root.Children) != 1 {
		return nil
	}
	if _, err := d.Split(d.Root.Children[0], off, strings.TrimSpace(title)); err != nil {
		var ref *skills.Refusal
		if !errors.As(err, &ref) && errors.Is(err, skills.ErrInvalid) {
			return skills.Refused(skills.ErrInvalid, strings.TrimPrefix(err.Error(), skills.ErrInvalid.Error()+": "))
		}
		return err
	}
	return nil
}
