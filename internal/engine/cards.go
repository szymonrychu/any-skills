package engine

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/szymonrychu/any-skills/internal/skillmd"
	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

const (
	cardTitleText  = "a card title is one line of 1 to 200 characters"
	maxCardTitle   = 200
	notInThisSkill = "card %d is not a card of this skill"
)

// checkCardTitle is the title rule of C7, checked here before skillmd is
// called: one line of 1 to 200 characters.
func checkCardTitle(title string) error {
	t := strings.TrimSpace(title)
	if t == "" || utf8.RuneCountInString(t) > maxCardTitle || strings.ContainsAny(t, "\r\n\u0085  ") {
		return skills.Refused(skills.ErrInvalid, cardTitleText)
	}
	return nil
}

func checkTreeTitles(nodes []skills.CardNode) error {
	for _, n := range nodes {
		if err := checkCardTitle(n.Title); err != nil {
			return err
		}
		if err := checkTreeTitles(n.Children); err != nil {
			return err
		}
	}
	return nil
}

// cardEdit is the document of one skill, loaded for one change of its cards.
type cardEdit struct {
	e      *Engine
	tx     *store.Tx
	t      skills.TenantID
	s      store.Skill
	doc    skillmd.Doc
	rows   map[*skillmd.Node]store.Card
	nodes  map[skills.CardID]*skillmd.Node
	newRev map[*skillmd.Node]int
	placed map[*skillmd.Node]placement
}

type placement struct {
	pos, depth   int
	parentIsNode *skillmd.Node
}

// openSkill loads the document of the (locked) live skill s.
func (e *Engine) openSkill(ctx context.Context, tx *store.Tx, t skills.TenantID, s store.Skill) (*cardEdit, error) {
	doc, rows, err := e.loadDoc(ctx, tx, t, s)
	if err != nil {
		return nil, err
	}
	ed := &cardEdit{e: e, tx: tx, t: t, s: s, doc: doc, rows: rows, nodes: map[skills.CardID]*skillmd.Node{}}
	for n, c := range rows {
		ed.nodes[c.ID] = n
	}
	return ed, nil
}

// openCard locks the skill of card id and checks the revision of the card. A
// card of a deleted skill, or of another tenant, is not found.
func (e *Engine) openCard(ctx context.Context, tx *store.Tx, t skills.TenantID, id skills.CardID, rev int) (*cardEdit, *skillmd.Node, error) {
	c, err := tx.GetCard(ctx, t, id)
	if err != nil {
		return nil, nil, err
	}
	s, err := tx.LockSkill(ctx, t, c.Skill)
	if err != nil {
		return nil, nil, err
	}
	if err := readOnlyImport(s); err != nil {
		return nil, nil, err
	}
	if c, err = tx.GetCard(ctx, t, id); err != nil { // read again under the lock
		return nil, nil, err
	}
	if rev != 0 && c.Rev != rev {
		shown, err := e.toEditing(ctx, tx, t, c.Title, c.Body)
		if err != nil {
			return nil, nil, err
		}
		return nil, nil, &skills.StaleError{What: fmt.Sprintf("card %d", id), Got: rev, Now: c.Rev, Title: shown[0], Text: shown[1]}
	}
	ed, err := e.openSkill(ctx, tx, t, s)
	if err != nil {
		return nil, nil, err
	}
	n, ok := ed.nodes[id]
	if !ok {
		return nil, nil, skills.NotFound("card")
	}
	return ed, n, nil
}

// cardNode is the node of card id of this skill, for a card named in a request
// (a parent): another skill's card looks the same as a missing one.
func (ed *cardEdit) cardNode(id skills.CardID) (*skillmd.Node, error) {
	if id == 0 {
		return ed.doc.Root, nil
	}
	n, ok := ed.nodes[id]
	if !ok {
		return nil, skills.Refused(skills.ErrNotFound, fmt.Sprintf(notInThisSkill, id))
	}
	return n, nil
}

func sameStr(a, b *string) bool {
	return (a == nil) == (b == nil) && (a == nil || *a == *b)
}

// commit stores what the change did to the tree: the cards that differ get a
// new revision, new cards are added, cards that are gone are removed, the
// mentions of cards whose text changed are rewritten, and the draft revision
// grows. It does nothing when nothing differs. Every card keeps its id.
func (ed *cardEdit) commit(ctx context.Context, p skills.Principal, action string, data map[string]any) error {
	ed.placed = map[*skillmd.Node]placement{}
	ed.newRev = map[*skillmd.Node]int{}
	var order []*skillmd.Node
	var visit func(n, parent *skillmd.Node, pos, depth int)
	visit = func(n, parent *skillmd.Node, pos, depth int) {
		order = append(order, n)
		ed.placed[n] = placement{pos: pos, depth: depth, parentIsNode: parent}
		for i, c := range n.Children {
			visit(c, n, i, depth+1)
		}
	}
	visit(ed.doc.Root, nil, 0, 1)

	var added, changed []store.CardWrite
	var addedNodes, textChanged []*skillmd.Node
	addAt := map[*skillmd.Node]int{}
	changedText := map[*skillmd.Node]bool{}
	for _, n := range order {
		pl := ed.placed[n]
		w := store.Card{Position: pl.pos, Title: n.Title, Body: n.Body, Heading: n.Heading, Lead: n.Lead, Tail: n.Tail, NoHeading: n.NoHeading}
		under := 0
		if pl.parentIsNode != nil {
			if i, isNew := addAt[pl.parentIsNode]; isNew {
				under = i
			} else {
				w.Parent = ed.rows[pl.parentIsNode].ID
			}
		}
		row, exists := ed.rows[n]
		if !exists {
			added = append(added, store.CardWrite{Card: w, Under: under})
			addedNodes = append(addedNodes, n)
			addAt[n] = len(added)
			ed.newRev[n] = 1
			continue
		}
		w.ID, w.Rev = row.ID, row.Rev
		ed.newRev[n] = row.Rev
		if under == 0 && row.Parent == w.Parent && row.Position == w.Position && row.Title == w.Title && row.Body == w.Body &&
			row.NoHeading == w.NoHeading && sameStr(row.Heading, w.Heading) && sameStr(row.Lead, w.Lead) && sameStr(row.Tail, w.Tail) {
			continue
		}
		w.Rev++
		ed.newRev[n] = w.Rev
		changed = append(changed, store.CardWrite{Card: w, Under: under})
		if row.Title != w.Title || row.Body != w.Body {
			changedText[n] = true
			textChanged = append(textChanged, n)
		}
	}
	var removed []skills.CardID
	for n, row := range ed.rows {
		if _, still := ed.placed[n]; !still {
			removed = append(removed, row.ID)
		}
	}
	if len(added)+len(changed)+len(removed) == 0 {
		return nil
	}
	ids, err := ed.tx.SaveCards(ctx, ed.t, ed.s.ID, changed, removed, added)
	if err != nil {
		return err
	}
	for i, n := range addedNodes {
		ed.rows[n] = store.Card{ID: ids[i], Skill: ed.s.ID, Rev: 1}
		ed.nodes[ids[i]] = n
	}
	// Mentions follow the text: cards whose text changed and new cards.
	for _, n := range append(textChanged, addedNodes...) {
		found, err := skillmd.FindRefs(n.Title + "\n" + n.Body)
		if err != nil {
			return public(err)
		}
		var want []skills.SkillID
		for _, r := range found {
			if r.ID != 0 && !slices.Contains(want, r.ID) {
				want = append(want, r.ID)
			}
		}
		_, isNew := addAt[n]
		if len(want) == 0 && isNew {
			continue
		}
		if len(want) > 0 {
			if want, err = ed.tx.LockMentionTargets(ctx, ed.t, want); err != nil { // skills deleted meanwhile are no mention
				return err
			}
		}
		if err := ed.tx.SetDraftMentions(ctx, ed.t, ed.rows[n].ID, want); err != nil {
			return err
		}
	}
	if err := syncDraftToolRefs(ctx, ed.tx, ed.t, ed.s.ID); err != nil {
		return err
	}
	ed.s.DraftRev++
	ed.s.Changed = true
	if err := ed.tx.UpdateSkillRow(ctx, ed.t, ed.s); err != nil {
		return err
	}
	data["skill"], data["draft_rev"] = ed.s.Name, ed.s.DraftRev
	return ed.e.event(ctx, ed.tx, p, &ed.s.ID, action, data)
}

// cards shows nodes, after commit, as the caller sees cards: editing form.
func (ed *cardEdit) cards(ctx context.Context, nodes ...*skillmd.Node) ([]skills.Card, error) {
	texts := make([]string, 0, 2*len(nodes))
	for _, n := range nodes {
		texts = append(texts, n.Title, n.Body)
	}
	found, err := skillsOf(ctx, ed.tx, ed.t, texts)
	if err != nil {
		return nil, err
	}
	shown, err := ed.e.toEditing(ctx, ed.tx, ed.t, texts...)
	if err != nil {
		return nil, err
	}
	out := make([]skills.Card, len(nodes))
	for i, n := range nodes {
		pl := ed.placed[n]
		var parent skills.CardID
		if pl.parentIsNode != nil {
			parent = ed.rows[pl.parentIsNode].ID
		}
		m := mentionNames(found, n.Title, n.Body)
		if m == nil {
			m = []string{}
		}
		out[i] = skills.Card{ID: ed.rows[n].ID, Parent: parent, Position: pl.pos, Depth: pl.depth, Rev: ed.newRev[n],
			Title: shown[2*i], Body: shown[2*i+1], NoHeading: n.NoHeading, Mentions: m}
	}
	return out, nil
}

// GetCard implements skills.Service: the card, in editing form, and the name of
// its skill. It is a draft call, so it needs a writer.
func (e *Engine) GetCard(ctx context.Context, p skills.Principal, id skills.CardID) (out skills.Card, name string, err error) {
	err = e.read(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		t := p.TenantID
		c, err := tx.GetCard(ctx, t, id)
		if err != nil {
			return err
		}
		depth := 1
		for up := c.Parent; up != 0; depth++ {
			pc, err := tx.GetCard(ctx, t, up)
			if err != nil {
				return err
			}
			up = pc.Parent
		}
		found, err := skillsOf(ctx, tx, t, []string{c.Title, c.Body})
		if err != nil {
			return err
		}
		shown, err := e.toEditing(ctx, tx, t, c.Title, c.Body)
		if err != nil {
			return err
		}
		m := mentionNames(found, c.Title, c.Body)
		if m == nil {
			m = []string{}
		}
		out = skills.Card{ID: c.ID, Parent: c.Parent, Position: c.Position, Depth: depth, Rev: c.Rev,
			Title: shown[0], Body: shown[1], NoHeading: c.NoHeading, Mentions: m}
		name = c.SkillName
		return nil
	})
	return out, name, err
}

func position(p *int) int {
	if p == nil {
		return -1
	}
	return *p
}

// AddCard implements skills.Service. Parent 0 is the top card. It needs no
// revision, as it overwrites nothing.
func (e *Engine) AddCard(ctx context.Context, p skills.Principal, name string, in skills.CardInput) (out skills.Card, err error) {
	err = e.write(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		if err := checkCardTitle(in.Title); err != nil {
			return err
		}
		if err := in.Validate(); err != nil {
			return err
		}
		t := p.TenantID
		s, err := e.editableSkill(ctx, tx, t, name)
		if err != nil {
			return err
		}
		ed, err := e.openSkill(ctx, tx, t, s)
		if err != nil {
			return err
		}
		parent, err := ed.cardNode(in.Parent)
		if err != nil {
			return err
		}
		stored, _, err := e.storedForms(ctx, tx, t, []string{in.Title, in.Body})
		if err != nil {
			return err
		}
		n := &skillmd.Node{Title: stored[0], Body: stored[1]}
		if err := ed.doc.Add(parent, position(in.Position), n); err != nil {
			return public(err)
		}
		if err := ed.commit(ctx, p, "card_added", map[string]any{}); err != nil {
			return err
		}
		cs, err := ed.cards(ctx, n)
		if err != nil {
			return err
		}
		out = cs[0]
		return nil
	})
	return out, err
}

// AddCardTree implements skills.Service: the whole tree or nothing, at most 500
// cards, appended under parent (0 is the top card).
func (e *Engine) AddCardTree(ctx context.Context, p skills.Principal, name string, parent skills.CardID, nodes []skills.CardNode) (out []skills.Card, err error) {
	err = e.write(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		if err := checkTreeTitles(nodes); err != nil {
			return err
		}
		if parent < 0 {
			return invalidf("the parent card is not valid")
		}
		if err := skills.ValidateTree(nodes); err != nil {
			return err
		}
		t := p.TenantID
		s, err := e.editableSkill(ctx, tx, t, name)
		if err != nil {
			return err
		}
		ed, err := e.openSkill(ctx, tx, t, s)
		if err != nil {
			return err
		}
		under, err := ed.cardNode(parent)
		if err != nil {
			return err
		}
		// Every title and body is converted in one pass, so the skills they
		// mention are locked once.
		var texts []string
		var flat func(ns []skills.CardNode)
		flat = func(ns []skills.CardNode) {
			for _, n := range ns {
				texts = append(texts, n.Title, n.Body)
				flat(n.Children)
			}
		}
		flat(nodes)
		stored, _, err := e.storedForms(ctx, tx, t, texts)
		if err != nil {
			return err
		}
		var all []*skillmd.Node
		var build func(ns []skills.CardNode) []*skillmd.Node
		build = func(ns []skills.CardNode) []*skillmd.Node {
			var level []*skillmd.Node
			for _, n := range ns {
				node := &skillmd.Node{Title: stored[2*len(all)], Body: stored[2*len(all)+1]}
				all = append(all, node)
				node.Children = build(n.Children)
				level = append(level, node)
			}
			return level
		}
		top := build(nodes)
		if err := addAll(&ed.doc, under, top); err != nil {
			return public(err)
		}
		if err := ed.commit(ctx, p, "card_added", map[string]any{"cards": len(all)}); err != nil {
			return err
		}
		out, err = ed.cards(ctx, all...)
		return err
	})
	return out, err
}

// addAll adds the cards under parent with one check of the document. When the
// check refuses, it narrows the batch by halving to the first card that makes
// it fail, so the refusal is the one adding that card alone would give, and
// costs a few checks, not one per card.
func addAll(doc *skillmd.Doc, parent *skillmd.Node, ns []*skillmd.Node) error {
	orig := parent.Children
	err := doc.AddAll(parent, -1, ns)
	if err == nil {
		return nil
	}
	lo, hi := 1, len(ns) // the first k cards fail for k = hi
	for lo < hi {
		mid := (lo + hi) / 2
		if doc.AddAll(parent, -1, ns[:mid]) != nil {
			hi = mid
		} else {
			parent.Children, lo = orig, mid+1
		}
	}
	if narrowed := doc.AddAll(parent, -1, ns[:hi]); narrowed != nil {
		return narrowed
	}
	parent.Children = orig
	return err
}

// UpdateCard implements skills.Service.
func (e *Engine) UpdateCard(ctx context.Context, p skills.Principal, id skills.CardID, in skills.CardPatch) (out skills.Card, err error) {
	err = e.write(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		if in.Title != nil {
			if err := checkCardTitle(*in.Title); err != nil {
				return err
			}
		}
		if err := in.Validate(); err != nil {
			return err
		}
		t := p.TenantID
		ed, n, err := e.openCard(ctx, tx, t, id, in.Rev)
		if err != nil {
			return err
		}
		var texts []string
		if in.Title != nil {
			texts = append(texts, *in.Title)
		}
		if in.Body != nil {
			texts = append(texts, *in.Body)
		}
		stored, _, err := e.storedForms(ctx, tx, t, texts)
		if err != nil {
			return err
		}
		if in.Title != nil {
			if err := ed.doc.Rename(n, stored[0]); err != nil {
				return public(err)
			}
			stored = stored[1:]
		}
		if in.Body != nil {
			if err := ed.doc.SetBody(n, stored[0]); err != nil {
				return public(err)
			}
		}
		if err := ed.commit(ctx, p, "card_updated", map[string]any{"card": id}); err != nil {
			return err
		}
		cs, err := ed.cards(ctx, n)
		if err != nil {
			return err
		}
		out = cs[0]
		return nil
	})
	return out, err
}

// MoveCard implements skills.Service.
func (e *Engine) MoveCard(ctx context.Context, p skills.Principal, id skills.CardID, in skills.CardMove) (out skills.Card, err error) {
	err = e.write(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		if err := in.Validate(); err != nil {
			return err
		}
		ed, n, err := e.openCard(ctx, tx, p.TenantID, id, in.Rev)
		if err != nil {
			return err
		}
		parent, err := ed.cardNode(in.Parent)
		if err != nil {
			return err
		}
		if err := ed.doc.Move(n, parent, position(in.Position)); err != nil {
			return public(err)
		}
		if err := ed.commit(ctx, p, "card_moved", map[string]any{"card": id, "parent": in.Parent}); err != nil {
			return err
		}
		cs, err := ed.cards(ctx, n)
		if err != nil {
			return err
		}
		out = cs[0]
		return nil
	})
	return out, err
}

// byteAt is the byte index of the chars-th character of s, len(s) past the end.
func byteAt(s string, chars int) int {
	for i := range s {
		if chars == 0 {
			return i
		}
		chars--
	}
	return len(s)
}

// storedOffset turns a cut at offset characters of the editing form of stored
// into the offset in characters of the stored form. A cut inside a reference is
// refused.
func storedOffset(stored string, shown func(skillmd.Ref) string, offset int) (int, error) {
	refs, err := skillmd.FindRefs(stored)
	if err != nil {
		return 0, public(err)
	}
	pos, seen := 0, 0 // bytes of stored passed, characters of the editing form passed
	for _, r := range refs {
		plain := stored[pos:r.Start]
		n := utf8.RuneCountInString(plain)
		if offset <= seen+n {
			return utf8.RuneCountInString(stored[:pos+byteAt(plain, offset-seen)]), nil
		}
		seen += n
		rn := utf8.RuneCountInString(shown(r))
		if offset < seen+rn {
			return 0, skills.Refused(skills.ErrInvalid, fmt.Sprintf("offset %d is inside a reference; cut before or after it", offset))
		}
		seen += rn
		pos = r.Stop
	}
	return utf8.RuneCountInString(stored[:pos+byteAt(stored[pos:], offset-seen)]), nil
}

// SplitCard implements skills.Service: offset counts characters of the card's
// body as the caller sees it. It returns the card and the new card after it.
func (e *Engine) SplitCard(ctx context.Context, p skills.Principal, id skills.CardID, rev, offset int, title string) (out []skills.Card, err error) {
	err = e.write(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		if err := checkCardTitle(title); err != nil {
			return err
		}
		if err := checkRevision(rev); err != nil {
			return err
		}
		t := p.TenantID
		ed, n, err := e.openCard(ctx, tx, t, id, rev)
		if err != nil {
			return err
		}
		stored, _, err := e.storedForms(ctx, tx, t, []string{title})
		if err != nil {
			return err
		}
		found, err := skillsOf(ctx, tx, t, []string{n.Body})
		if err != nil {
			return err
		}
		tools, err := toolsOf(ctx, tx, []string{n.Body})
		if err != nil {
			return err
		}
		shown := func(r skillmd.Ref) string {
			if r.Tool && r.ToolID != 0 {
				return editingTool(tools[r.ToolID])
			}
			if s := found[r.ID]; s.Name != "" && s.DeletedAt.IsZero() {
				return "[[skill:" + s.Name + "]]"
			}
			return plainName(found[r.ID])
		}
		editing, err := skillmd.ReplaceRefs(n.Body, shown)
		if err != nil {
			return public(err)
		}
		size := utf8.RuneCountInString(editing)
		if offset <= 0 || offset >= size {
			return skills.Refused(skills.ErrInvalid, fmt.Sprintf("offset %d is not inside the text of the card (1 to %d)", offset, size-1))
		}
		at, err := storedOffset(n.Body, shown, offset)
		if err != nil {
			return err
		}
		m, err := ed.doc.Split(n, at, stored[0])
		if err != nil {
			return public(err)
		}
		if err := ed.commit(ctx, p, "card_split", map[string]any{"card": id}); err != nil {
			return err
		}
		out, err = ed.cards(ctx, n, m)
		return err
	})
	return out, err
}

// JoinCard implements skills.Service: the card goes into the card before it at
// its level, which is returned.
func (e *Engine) JoinCard(ctx context.Context, p skills.Principal, id skills.CardID, rev int) (out skills.Card, err error) {
	err = e.write(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		if err := checkRevision(rev); err != nil {
			return err
		}
		ed, n, err := e.openCard(ctx, tx, p.TenantID, id, rev)
		if err != nil {
			return err
		}
		prev, err := ed.doc.Join(n)
		if err != nil {
			return public(err)
		}
		if err := ed.commit(ctx, p, "card_joined", map[string]any{"card": id}); err != nil {
			return err
		}
		cs, err := ed.cards(ctx, prev)
		if err != nil {
			return err
		}
		out = cs[0]
		return nil
	})
	return out, err
}

// ExplodeCard implements skills.Service: the headings in the body become cards,
// which are returned. The compiled text does not change.
func (e *Engine) ExplodeCard(ctx context.Context, p skills.Principal, id skills.CardID, rev int) (out []skills.Card, err error) {
	err = e.write(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		if err := checkRevision(rev); err != nil {
			return err
		}
		ed, n, err := e.openCard(ctx, tx, p.TenantID, id, rev)
		if err != nil {
			return err
		}
		made, err := ed.doc.Explode(n)
		if err != nil {
			return public(err)
		}
		if err := ed.commit(ctx, p, "card_exploded", map[string]any{"card": id, "cards": len(made)}); err != nil {
			return err
		}
		out, err = ed.cards(ctx, made...)
		return err
	})
	return out, err
}

// DeleteCard implements skills.Service: the card and everything under it.
func (e *Engine) DeleteCard(ctx context.Context, p skills.Principal, id skills.CardID, rev int) error {
	return e.write(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		if err := checkRevision(rev); err != nil {
			return err
		}
		ed, n, err := e.openCard(ctx, tx, p.TenantID, id, rev)
		if err != nil {
			return err
		}
		if err := ed.doc.Remove(n); err != nil {
			return public(err)
		}
		return ed.commit(ctx, p, "card_deleted", map[string]any{"card": id})
	})
}
