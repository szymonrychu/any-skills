package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/szymonrychu/any-sdd/internal/sdd"
	"github.com/szymonrychu/any-sdd/internal/store"
)

// AddCard adds a card to the tree of in.Kind and in.Topic. The first card
// without a parent becomes the root; a second one is sdd.ErrInvalid. A
// position past the end appends.
func (e *Engine) AddCard(ctx context.Context, p sdd.Principal, ref string, in sdd.CardInput) (c sdd.Card, err error) {
	if err = e.allow(p, sdd.RoleWrite); err != nil {
		return c, err
	}
	if err = in.Validate(); err != nil {
		return c, err
	}
	key := sdd.CardKey{Kind: in.Kind, Topic: in.Topic}
	err = e.write(ctx, p, sdd.RoleWrite, func(tx *store.Tx) error {
		s, err := writableSpec(ctx, tx, p.TenantID, ref)
		if err != nil {
			return err
		}
		cards, err := tx.ListCards(ctx, p.TenantID, s.ID, key)
		if err != nil {
			return err
		}
		if in.Parent == 0 && len(cards) > 0 {
			return fmt.Errorf("%w: the tree already has a root; add under a parent", sdd.ErrInvalid)
		}
		if in.Parent != 0 && !hasCard(cards, in.Parent) {
			return fmt.Errorf("%w: parent %d is not in this tree", sdd.ErrInvalid, in.Parent)
		}
		in.Position = min(in.Position, len(children(cards, in.Parent, 0)))
		if err := tx.ShiftCards(ctx, p.TenantID, s.ID, key, in.Parent, in.Position, 1); err != nil {
			return err
		}
		if c, err = tx.InsertCard(ctx, p.TenantID, s.ID, in, p.Subject); err != nil {
			return err
		}
		return cardEvent(ctx, tx, p, s, "add", c)
	})
	return c, err
}

// UpdateCard changes the title or body of a card.
func (e *Engine) UpdateCard(ctx context.Context, p sdd.Principal, ref string, id int, patch sdd.CardPatch) (c sdd.Card, err error) {
	if err = e.allow(p, sdd.RoleWrite); err != nil {
		return c, err
	}
	if err = patch.Validate(); err != nil {
		return c, err
	}
	err = e.write(ctx, p, sdd.RoleWrite, func(tx *store.Tx) error {
		s, _, err := cardOf(ctx, tx, p.TenantID, ref, id)
		if err != nil {
			return err
		}
		if err := tx.UpdateCardFields(ctx, p.TenantID, id, patch); err != nil {
			return err
		}
		if c, err = tx.GetCard(ctx, p.TenantID, id); err != nil {
			return err
		}
		return cardEvent(ctx, tx, p, s, "update", c)
	})
	return c, err
}

// MoveCard moves a card and its branch under parent at position (past the
// end appends). The root cannot move and gets no sibling; parent must be in
// the same tree (sdd.ErrInvalid) and outside the moved branch (sdd.ErrConflict).
func (e *Engine) MoveCard(ctx context.Context, p sdd.Principal, ref string, id, parent, position int) (c sdd.Card, err error) {
	if err = e.allow(p, sdd.RoleWrite); err != nil {
		return c, err
	}
	if position < 0 {
		return c, fmt.Errorf("%w: position must not be negative", sdd.ErrInvalid)
	}
	err = e.write(ctx, p, sdd.RoleWrite, func(tx *store.Tx) error {
		s, old, err := cardOf(ctx, tx, p.TenantID, ref, id)
		if err != nil {
			return err
		}
		if old.Parent == 0 || parent == 0 {
			return fmt.Errorf("%w: the root cannot move or get a sibling", sdd.ErrInvalid)
		}
		key := sdd.CardKey{Kind: old.Kind, Topic: old.Topic}
		cards, err := tx.ListCards(ctx, p.TenantID, s.ID, key)
		if err != nil {
			return err
		}
		if !hasCard(cards, parent) {
			return fmt.Errorf("%w: parent %d is not in this tree", sdd.ErrInvalid, parent)
		}
		for _, b := range branch(cards, id) {
			if b == parent {
				return fmt.Errorf("%w: card %d cannot move under its own branch", sdd.ErrConflict, id)
			}
		}
		if err := tx.ShiftCards(ctx, p.TenantID, s.ID, key, old.Parent, old.Position+1, -1); err != nil {
			return err
		}
		position = min(position, len(children(cards, parent, id)))
		if err := tx.ShiftCards(ctx, p.TenantID, s.ID, key, parent, position, 1); err != nil {
			return err
		}
		if err := tx.SetCardPlace(ctx, p.TenantID, id, parent, position); err != nil {
			return err
		}
		if c, err = tx.GetCard(ctx, p.TenantID, id); err != nil {
			return err
		}
		return cardEvent(ctx, tx, p, s, "move", c)
	})
	return c, err
}

// DeleteCard removes a card and its whole branch.
func (e *Engine) DeleteCard(ctx context.Context, p sdd.Principal, ref string, id int) error {
	return e.write(ctx, p, sdd.RoleWrite, func(tx *store.Tx) error {
		s, c, err := cardOf(ctx, tx, p.TenantID, ref, id)
		if err != nil {
			return err
		}
		key := sdd.CardKey{Kind: c.Kind, Topic: c.Topic}
		cards, err := tx.ListCards(ctx, p.TenantID, s.ID, key)
		if err != nil {
			return err
		}
		if _, err := tx.DeleteCards(ctx, p.TenantID, branch(cards, id)); err != nil {
			return err
		}
		if err := tx.ShiftCards(ctx, p.TenantID, s.ID, key, c.Parent, c.Position+1, -1); err != nil {
			return err
		}
		return cardEvent(ctx, tx, p, s, "delete", c)
	})
}

// Outline returns the tree of key nested from its root; an empty tree has no nodes.
func (e *Engine) Outline(ctx context.Context, p sdd.Principal, ref string, key sdd.CardKey) (out []sdd.OutlineNode, err error) {
	if err = e.allow(p, sdd.RoleRead); err != nil {
		return nil, err
	}
	if err = key.Validate(); err != nil {
		return nil, err
	}
	err = e.read(ctx, p, sdd.RoleRead, func(tx *store.Tx) error {
		s, err := spec(ctx, tx, p.TenantID, ref)
		if err != nil {
			return err
		}
		cards, err := tx.ListCards(ctx, p.TenantID, s.ID, key)
		if err != nil {
			return err
		}
		out = nest(cards, 0)
		return nil
	})
	return out, err
}

// SplitCard cuts the body of a card at rune offset at: the card keeps the
// text before it and a new sibling titled title, right after the card, gets
// the rest. An offset outside the body or a root card is sdd.ErrInvalid.
func (e *Engine) SplitCard(ctx context.Context, p sdd.Principal, ref string, id, at int, title string) (c sdd.Card, err error) {
	err = e.write(ctx, p, sdd.RoleWrite, func(tx *store.Tx) error {
		s, old, err := cardOf(ctx, tx, p.TenantID, ref, id)
		if err != nil {
			return err
		}
		body := []rune(old.Body)
		if at < 0 || at > len(body) {
			return fmt.Errorf("%w: offset %d is outside the body (0..%d)", sdd.ErrInvalid, at, len(body))
		}
		if old.Parent == 0 {
			return fmt.Errorf("%w: the root cannot get a sibling", sdd.ErrInvalid)
		}
		in := sdd.CardInput{Kind: old.Kind, Topic: old.Topic, Parent: old.Parent, Position: old.Position + 1, Title: title, Body: string(body[at:])}
		if err := in.Validate(); err != nil {
			return err
		}
		head := string(body[:at])
		if err := tx.UpdateCardFields(ctx, p.TenantID, id, sdd.CardPatch{Body: &head}); err != nil {
			return err
		}
		key := sdd.CardKey{Kind: old.Kind, Topic: old.Topic}
		if err := tx.ShiftCards(ctx, p.TenantID, s.ID, key, old.Parent, in.Position, 1); err != nil {
			return err
		}
		if c, err = tx.InsertCard(ctx, p.TenantID, s.ID, in, p.Subject); err != nil {
			return err
		}
		return cardEvent(ctx, tx, p, s, "split", old)
	})
	return c, err
}

// ExplodeCard turns the headings in a card's body (up to splitLevel, 0 for
// all) into child cards, nested by level and appended after its existing
// children; the card keeps its title and the text before the first heading.
// A body without headings is sdd.ErrInvalid. It returns the new cards depth
// first.
func (e *Engine) ExplodeCard(ctx context.Context, p sdd.Principal, ref string, id, splitLevel int) (out []sdd.Card, err error) {
	err = e.write(ctx, p, sdd.RoleWrite, func(tx *store.Tx) error {
		s, old, err := cardOf(ctx, tx, p.TenantID, ref, id)
		if err != nil {
			return err
		}
		pre, nodes, err := sdd.ParseSections(old.Body, splitLevel)
		if err != nil {
			return err
		}
		if len(nodes) == 0 {
			return fmt.Errorf("%w: card %d has no headings to split at", sdd.ErrInvalid, id)
		}
		if err := sdd.ValidateCardTree(nodes); err != nil {
			return err
		}
		key := sdd.CardKey{Kind: old.Kind, Topic: old.Topic}
		cards, err := tx.ListCards(ctx, p.TenantID, s.ID, key)
		if err != nil {
			return err
		}
		if err := tx.UpdateCardFields(ctx, p.TenantID, id, sdd.CardPatch{Body: &pre}); err != nil {
			return err
		}
		var insert func(parent, position int, nodes []sdd.CardNode) error
		insert = func(parent, position int, nodes []sdd.CardNode) error {
			for i, n := range nodes {
				in := sdd.CardInput{Kind: key.Kind, Topic: key.Topic, Parent: parent, Position: position + i, Title: n.Title, Body: n.Body}
				c, err := tx.InsertCard(ctx, p.TenantID, s.ID, in, p.Subject)
				if err != nil {
					return err
				}
				out = append(out, c)
				if err := insert(c.ID, 0, n.Children); err != nil {
					return err
				}
			}
			return nil
		}
		if err := insert(id, len(children(cards, id, 0)), nodes); err != nil {
			return err
		}
		return cardEvent(ctx, tx, p, s, "explode", old)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// JoinCard merges a card into its previous sibling: the sibling body gets a
// blank line, the card's title line, a blank line and the card's body; the
// card's children are appended to the sibling's children and the card is
// deleted. A card without a previous sibling is sdd.ErrInvalid.
func (e *Engine) JoinCard(ctx context.Context, p sdd.Principal, ref string, id int) (c sdd.Card, err error) {
	err = e.write(ctx, p, sdd.RoleWrite, func(tx *store.Tx) error {
		s, old, err := cardOf(ctx, tx, p.TenantID, ref, id)
		if err != nil {
			return err
		}
		key := sdd.CardKey{Kind: old.Kind, Topic: old.Topic}
		cards, err := tx.ListCards(ctx, p.TenantID, s.ID, key)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(cards, func(x sdd.Card) bool { return x.Parent == old.Parent && x.Position == old.Position-1 })
		if i < 0 {
			return fmt.Errorf("%w: card %d has no previous sibling", sdd.ErrInvalid, id)
		}
		prev := cards[i]
		body := strings.Join(slices.DeleteFunc([]string{prev.Body, old.Title, old.Body}, func(x string) bool { return x == "" }), "\n\n")
		patch := sdd.CardPatch{Body: &body}
		if err := patch.Validate(); err != nil {
			return err
		}
		if err := tx.UpdateCardFields(ctx, p.TenantID, prev.ID, patch); err != nil {
			return err
		}
		n := len(children(cards, prev.ID, 0))
		for i, child := range children(cards, id, 0) {
			if err := tx.SetCardPlace(ctx, p.TenantID, child, prev.ID, n+i); err != nil {
				return err
			}
		}
		if _, err := tx.DeleteCards(ctx, p.TenantID, []int{id}); err != nil {
			return err
		}
		if err := tx.ShiftCards(ctx, p.TenantID, s.ID, key, old.Parent, old.Position+1, -1); err != nil {
			return err
		}
		if c, err = tx.GetCard(ctx, p.TenantID, prev.ID); err != nil {
			return err
		}
		return cardEvent(ctx, tx, p, s, "join", old)
	})
	return c, err
}

// AddCardTree adds nodes, with their children, under parent at position in
// one transaction: all or nothing, at most sdd.MaxCardTreeNodes nodes. Parent
// 0 adds the root of an empty tree and then takes exactly one node. It
// returns the new cards depth first.
func (e *Engine) AddCardTree(ctx context.Context, p sdd.Principal, ref string, key sdd.CardKey, parent, position int, nodes []sdd.CardNode) (out []sdd.Card, err error) {
	if err = key.Validate(); err != nil {
		return nil, err
	}
	if err = sdd.ValidateCardTree(nodes); err != nil {
		return nil, err
	}
	if parent < 0 || position < 0 {
		return nil, fmt.Errorf("%w: parent and position must not be negative", sdd.ErrInvalid)
	}
	err = e.write(ctx, p, sdd.RoleWrite, func(tx *store.Tx) error {
		s, err := writableSpec(ctx, tx, p.TenantID, ref)
		if err != nil {
			return err
		}
		cards, err := tx.ListCards(ctx, p.TenantID, s.ID, key)
		if err != nil {
			return err
		}
		if parent == 0 && (len(cards) > 0 || len(nodes) > 1) {
			return fmt.Errorf("%w: a tree has one root; add under a parent", sdd.ErrInvalid)
		}
		if parent != 0 && !hasCard(cards, parent) {
			return fmt.Errorf("%w: parent %d is not in this tree", sdd.ErrInvalid, parent)
		}
		position = min(position, len(children(cards, parent, 0)))
		if err := tx.ShiftCards(ctx, p.TenantID, s.ID, key, parent, position, len(nodes)); err != nil {
			return err
		}
		if out, err = insertTree(ctx, tx, p, s, key, parent, position, nodes); err != nil {
			return err
		}
		return cardEvent(ctx, tx, p, s, "tree", out[0])
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// insertTree inserts nodes with their children under parent from position
// (siblings already shifted) and returns the new cards depth first.
func insertTree(ctx context.Context, tx *store.Tx, p sdd.Principal, s sdd.Spec, key sdd.CardKey, parent, position int, nodes []sdd.CardNode) (out []sdd.Card, err error) {
	var insert func(parent, position int, nodes []sdd.CardNode) error
	insert = func(parent, position int, nodes []sdd.CardNode) error {
		for i, n := range nodes {
			in := sdd.CardInput{Kind: key.Kind, Topic: key.Topic, Parent: parent, Position: position + i, Title: n.Title, Body: n.Body}
			c, err := tx.InsertCard(ctx, p.TenantID, s.ID, in, p.Subject)
			if err != nil {
				return err
			}
			out = append(out, c)
			if err := insert(c.ID, 0, n.Children); err != nil {
				return err
			}
		}
		return nil
	}
	return out, insert(parent, position, nodes)
}

// PublishOutline compiles the tree of key and writes it as the next version
// of its document. An impl_plan takes header, else the latest impl_plan
// version's header. An empty tree or a missing header is sdd.ErrInvalid.
func (e *Engine) PublishOutline(ctx context.Context, p sdd.Principal, ref string, key sdd.CardKey, header *sdd.ImplPlan, note string) (d sdd.Document, err error) {
	err = e.write(ctx, p, sdd.RoleWrite, func(tx *store.Tx) error {
		s, err := writableSpec(ctx, tx, p.TenantID, ref)
		if err != nil {
			return err
		}
		d, _, err = publish(ctx, tx, p, s, key, header, note, false)
		return err
	})
	return d, err
}

// publish compiles the tree of key into a new document version. With
// ifChanged it writes nothing (and reports false) when the compiled body
// equals the latest version's.
func publish(ctx context.Context, tx *store.Tx, p sdd.Principal, s sdd.Spec, key sdd.CardKey, header *sdd.ImplPlan, note string, ifChanged bool) (sdd.Document, bool, error) {
	cards, err := tx.ListCards(ctx, p.TenantID, s.ID, key)
	if err != nil {
		return sdd.Document{}, false, err
	}
	if len(cards) == 0 {
		return sdd.Document{}, false, fmt.Errorf("%w: the %s tree is empty", sdd.ErrInvalid, treeName(key))
	}
	in := sdd.DocInput{Kind: key.Kind, Topic: key.Topic, ImplPlan: header, Body: Compile(nest(cards, 0)), Note: note}
	latest, err := tx.LatestDoc(ctx, p.TenantID, s.ID, key)
	switch {
	case errors.Is(err, sdd.ErrNotFound):
	case err != nil:
		return sdd.Document{}, false, err
	case ifChanged && latest.Body == in.Body:
		return latest, false, nil
	}
	if key.Kind == sdd.DocImplPlan && header == nil {
		if latest.ImplPlan == nil {
			return sdd.Document{}, false, fmt.Errorf("%w: impl_plan header required", sdd.ErrInvalid)
		}
		in.ImplPlan = latest.ImplPlan
	}
	if err := in.Validate(); err != nil {
		return sdd.Document{}, false, err
	}
	d, err := putDoc(ctx, tx, p, s, in)
	return d, true, err
}

func treeName(k sdd.CardKey) string { return strings.TrimSpace(string(k.Kind) + " " + k.Topic) }

// writableSpec resolves a writable spec and locks it for the rest of the
// transaction, so concurrent card writes of one spec cannot both see the same
// tree (two roots, colliding positions).
func writableSpec(ctx context.Context, tx *store.Tx, t sdd.TenantID, ref string) (sdd.Spec, error) {
	s, err := spec(ctx, tx, t, ref)
	if err != nil {
		return s, err
	}
	if err := writable(s); err != nil {
		return s, err
	}
	return s, tx.LockSpec(ctx, t, s.ID)
}

// cardOf resolves a writable spec and one of its cards; a card of another
// spec is sdd.ErrNotFound.
func cardOf(ctx context.Context, tx *store.Tx, t sdd.TenantID, ref string, id int) (sdd.Spec, sdd.Card, error) {
	s, err := writableSpec(ctx, tx, t, ref)
	if err != nil {
		return s, sdd.Card{}, err
	}
	c, err := tx.GetCard(ctx, t, id)
	if err == nil && c.Spec != s.Name {
		err = sdd.NotFound("card %d in spec %s", id, s.Name)
	}
	return s, c, err
}

func cardEvent(ctx context.Context, tx *store.Tx, p sdd.Principal, s sdd.Spec, op string, c sdd.Card) error {
	return event(ctx, tx, p, s, sdd.EvCardChanged, map[string]string{
		"op": op, "card": strconv.Itoa(c.ID), "kind": string(c.Kind), "topic": c.Topic,
	})
}

func hasCard(cards []sdd.Card, id int) bool {
	for _, c := range cards {
		if c.ID == id {
			return true
		}
	}
	return false
}

// children returns the ids of the children of parent, leaving out skip.
func children(cards []sdd.Card, parent, skip int) []int {
	var out []int
	for _, c := range cards {
		if c.Parent == parent && c.ID != skip {
			out = append(out, c.ID)
		}
	}
	return out
}

// branch returns id and the ids of all its descendants.
func branch(cards []sdd.Card, id int) []int {
	out := []int{id}
	for i := 0; i < len(out); i++ {
		out = append(out, children(cards, out[i], 0)...)
	}
	return out
}

// nest builds the children of parent in position order (cards come ordered).
func nest(cards []sdd.Card, parent int) []sdd.OutlineNode {
	var out []sdd.OutlineNode
	for _, c := range cards {
		if c.Parent == parent {
			out = append(out, sdd.OutlineNode{Card: c, Children: nest(cards, c.ID)})
		}
	}
	return out
}
