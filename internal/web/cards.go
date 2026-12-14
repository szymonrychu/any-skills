package web

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// spot is where a card sits: its parent (nil for the root), the parent's own
// parent and its siblings with the card's index among them.
type spot struct {
	parent, grand *skills.OutlineNode
	sibs          []skills.OutlineNode
	idx           int
}

func locate(roots []skills.OutlineNode, parent, grand *skills.OutlineNode, id int) (spot, bool) {
	for i, n := range roots {
		if n.ID == id {
			return spot{parent, grand, roots, i}, true
		}
		if s, ok := locate(n.Children, &roots[i], parent, id); ok {
			return s, true
		}
	}
	return spot{}, false
}

// cardOpPage runs cardOp and shows a refused operation (a cycle, an invalid
// place) with the service's own message.
func (h *handler) cardOpPage(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	err := h.cardOp(p, w, r)
	if code, msg, ok := formError(err); ok {
		h.render(w, r, code, "error.html", map[string]any{"Title": "Card operation refused", "Subject": p.Subject, "Message": msg})
		return nil
	}
	return err
}

// cardOp runs one button of the outline page (add-child, add-sibling,
// up, down, indent, outdent, split, join, delete, add-root) or a drag and drop
// move (parent and position fields) and redirects back to the page with the
// resulting card active.
func (h *handler) cardOp(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	key, err := treeKey(r)
	if err != nil {
		return err
	}
	ctx, svc, spec := r.Context(), h.o.Service, r.PathValue("spec")
	id, zoom, title := intParam(r, "id"), intParam(r, "zoom"), r.PostFormValue("title")
	tree, err := svc.Outline(ctx, p, spec, key)
	if err != nil {
		return err
	}
	at, ok := locate(tree, nil, nil, id)
	if !ok && r.PathValue("op") != "add-root" {
		return fmt.Errorf("%w: card %d is not in this tree", skills.ErrNotFound, id)
	}
	add := func(parent, pos int) (skills.Card, error) {
		return svc.AddCard(ctx, p, spec, skills.CardInput{Kind: key.Kind, Topic: key.Topic, Parent: parent, Position: pos, Title: title, Body: r.PostFormValue("body")})
	}
	var c skills.Card
	next := id
	switch op := r.PathValue("op"); op {
	case "add-root":
		c, err = add(0, 0)
	case "add-child":
		c, err = add(id, 1<<30)
	case "add-sibling":
		if at.parent == nil {
			return fmt.Errorf("%w: the root has no sibling", skills.ErrInvalid)
		}
		c, err = add(at.parent.ID, at.idx+1)
	case "up", "down", "indent", "outdent", "move":
		if at.parent == nil {
			return fmt.Errorf("%w: the root cannot move", skills.ErrInvalid)
		}
		parent, pos := at.parent.ID, at.idx
		switch op {
		case "up":
			pos--
		case "down":
			pos++
		case "indent":
			if at.idx == 0 {
				return fmt.Errorf("%w: no previous sibling to indent under", skills.ErrInvalid)
			}
			prev := at.sibs[at.idx-1]
			parent, pos = prev.ID, len(prev.Children)
		case "move":
			parent, pos = intParam(r, "parent"), intParam(r, "position")
			if parent == at.parent.ID {
				// A drop as the last child of the current parent sends the
				// children count; clamp it like the engine does.
				pos = min(pos, len(at.sibs)-1)
			}
		case "outdent":
			if at.grand == nil {
				return fmt.Errorf("%w: already at the first level", skills.ErrInvalid)
			}
			parent, pos = at.grand.ID, indexOf(at.grand.Children, at.parent.ID)+1
		}
		if pos < 0 || pos >= len(at.sibs) && parent == at.parent.ID {
			return fmt.Errorf("%w: cannot move %s", skills.ErrInvalid, op)
		}
		c, err = svc.MoveCard(ctx, p, spec, id, parent, pos)
	case "split":
		c, err = svc.SplitCard(ctx, p, spec, id, intParam(r, "at"), title)
	case "join":
		c, err = svc.JoinCard(ctx, p, spec, id)
	case "delete":
		err = svc.DeleteCard(ctx, p, spec, id)
		next = 0
		if at.parent != nil {
			next = at.parent.ID
		}
		if id == zoom {
			zoom = 0
		}
	default:
		return skills.ErrNotFound
	}
	if err != nil {
		return err
	}
	switch op := r.PathValue("op"); op {
	case "add-root", "add-child", "add-sibling", "join":
		next = c.ID
	}
	// The icon buttons on a card add a placeholder card and go straight to
	// its editor.
	if r.PostFormValue("then") == "edit" && c.ID != 0 && next == c.ID {
		http.Redirect(w, r, specURL(spec)+"/outline/"+string(key.Kind)+"/cards/"+strconv.Itoa(c.ID)+"/edit"+outlineQuery(key, 0, zoom), http.StatusSeeOther)
		return nil
	}
	http.Redirect(w, r, specURL(spec)+"/outline/"+string(key.Kind)+outlineQuery(key, next, zoom), http.StatusSeeOther)
	return nil
}

func indexOf(ns []skills.OutlineNode, id int) int {
	for i, n := range ns {
		if n.ID == id {
			return i
		}
	}
	return -1
}

// cardEditData is what the full-screen editor renders with: the values in the
// form (the stored card, or what the user typed when a save failed).
func cardEditData(p skills.Principal, spec string, key skills.CardKey, id, zoom int, title, body string) map[string]any {
	base := specURL(spec) + "/outline/" + string(key.Kind)
	q := url.Values{}
	if key.Topic != "" {
		q.Set("topic", key.Topic)
	}
	action := base + "/cards/" + fmt.Sprint(id) + "/edit"
	if len(q) > 0 {
		action += "?" + q.Encode()
	}
	return map[string]any{
		"Title": "Edit card " + title, "Subject": p.Subject, "ID": id, "Zoom": zoom, "CardTitle": title, "Body": body,
		"Action": action, "Back": base + outlineQuery(key, id, zoom),
	}
}

func (h *handler) cardEditForm(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	key, err := treeKey(r)
	if err != nil {
		return err
	}
	spec := r.PathValue("spec")
	id, _ := strconv.Atoi(r.PathValue("id"))
	tree, err := h.o.Service.Outline(r.Context(), p, spec, key)
	if err != nil {
		return err
	}
	n := findCard(tree, id)
	if n == nil {
		return fmt.Errorf("%w: card %d is not in this tree", skills.ErrNotFound, id)
	}
	h.render(w, r, http.StatusOK, "cardedit.html", cardEditData(p, spec, key, id, intParam(r, "zoom"), n.Title, n.Body))
	return nil
}

// cardEditPost saves the card; with op=split it then cuts the saved body at the
// rune offset "at" into a new card titled "split_title", and with op=explode
// it turns the body's headings into child cards. A refusal re-renders the form
// with what was typed.
func (h *handler) cardEditPost(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	key, err := treeKey(r)
	if err != nil {
		return err
	}
	ctx, svc, spec := r.Context(), h.o.Service, r.PathValue("spec")
	id, _ := strconv.Atoi(r.PathValue("id"))
	title := r.PostFormValue("title")
	// Browsers submit textarea newlines as CRLF; offsets count one rune per newline.
	body := strings.ReplaceAll(r.PostFormValue("body"), "\r\n", "\n")
	zoom := intParam(r, "zoom")
	split, at := r.PostFormValue("op") == "split", 0
	if split {
		// Validate before saving so a refused split leaves no committed save behind.
		var aerr error
		if at, aerr = strconv.Atoi(r.PostFormValue("at")); aerr != nil || at < 0 {
			err = fmt.Errorf("%w: the split offset must be a whole number, 0 or more", skills.ErrInvalid)
		} else if r.PostFormValue("split_title") == "" {
			err = fmt.Errorf("%w: the new card needs a title", skills.ErrInvalid)
		} else if n := utf8.RuneCountInString(body); at > n {
			err = fmt.Errorf("%w: offset %d is outside the body (0..%d)", skills.ErrInvalid, at, n)
		} else {
			err = refuseRootSplit(ctx, svc, p, spec, key, id)
		}
		if err != nil {
			return h.formFail(w, r, err, "cardedit.html", cardEditData(p, spec, key, id, zoom, title, body))
		}
	}
	explode := r.PostFormValue("op") == "explode"
	level := 0
	if explode {
		if level, err = strconv.Atoi(r.PostFormValue("split_level")); err != nil {
			level = 0
		}
		// Check before saving so a body without headings leaves no committed save behind.
		_, nodes, perr := skills.ParseSections(body, level)
		if perr == nil && len(nodes) == 0 {
			perr = fmt.Errorf("%w: the body has no headings to split at", skills.ErrInvalid)
		}
		if perr != nil {
			return h.formFail(w, r, perr, "cardedit.html", cardEditData(p, spec, key, id, zoom, title, body))
		}
	}
	next, err := svc.UpdateCard(ctx, p, spec, id, skills.CardPatch{Title: &title, Body: &body})
	if err == nil && split {
		next, err = svc.SplitCard(ctx, p, spec, id, at, r.PostFormValue("split_title"))
	}
	if err == nil && explode {
		_, err = svc.ExplodeCard(ctx, p, spec, id, level)
	}
	if err != nil {
		return h.formFail(w, r, err, "cardedit.html", cardEditData(p, spec, key, id, zoom, title, body))
	}
	http.Redirect(w, r, specURL(spec)+"/outline/"+string(key.Kind)+outlineQuery(key, next.ID, zoom), http.StatusSeeOther)
	return nil
}

// refuseRootSplit is skills.ErrInvalid when id is the root of the tree, which
// cannot get a sibling, so a split of it is refused before the save.
func refuseRootSplit(ctx context.Context, svc skills.Service, p skills.Principal, spec string, key skills.CardKey, id int) error {
	tree, err := svc.Outline(ctx, p, spec, key)
	if err != nil {
		return err
	}
	if len(tree) > 0 && tree[0].ID == id {
		return fmt.Errorf("%w: the root cannot get a sibling", skills.ErrInvalid)
	}
	return nil
}
