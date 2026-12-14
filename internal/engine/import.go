package engine

import (
	"context"
	"fmt"
	"strings"
	"unicode"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

// ImportOutline builds the tree of in.CardKey from in.Markdown, or from the
// latest version of the tree's document, in one transaction. A tree that
// already has cards is skills.ErrConflict unless in.Replace.
func (e *Engine) ImportOutline(ctx context.Context, p skills.Principal, ref string, in skills.OutlineImport) (out []skills.Card, err error) {
	if err = in.Validate(); err != nil {
		return nil, err
	}
	err = e.write(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		s, err := writableSpec(ctx, tx, p.TenantID, ref)
		if err != nil {
			return err
		}
		markdown := in.Markdown
		if in.FromDocument {
			d, err := tx.LatestDoc(ctx, p.TenantID, s.ID, in.CardKey)
			if err != nil {
				return err
			}
			markdown = d.Body
		}
		root, err := parseTree(s, in.CardKey, markdown, in.Title, in.SplitLevel)
		if err != nil {
			return err
		}
		out, err = replaceTree(ctx, tx, p, s, in.CardKey, root, in.Replace)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// parseTree turns markdown into a valid card tree for key; the root title,
// when the markdown needs one, defaults to rootTitle.
func parseTree(s skills.Spec, key skills.CardKey, markdown, title string, splitLevel int) (skills.CardNode, error) {
	if strings.TrimSpace(title) == "" {
		title = rootTitle(s, key)
	}
	root, err := skills.ParseOutline(markdown, title, splitLevel)
	if err != nil {
		return root, err
	}
	return root, skills.ValidateCardTree([]skills.CardNode{root})
}

// replaceTree swaps the tree of key for root (an existing tree only with
// replace) and returns the new cards depth first.
func replaceTree(ctx context.Context, tx *store.Tx, p skills.Principal, s skills.Spec, key skills.CardKey, root skills.CardNode, replace bool) ([]skills.Card, error) {
	old, err := tx.ListCards(ctx, p.TenantID, s.ID, key)
	if err != nil {
		return nil, err
	}
	if len(old) > 0 {
		if !replace {
			return nil, fmt.Errorf("%w: the %s tree already has cards; pass replace true to swap it", skills.ErrConflict, treeName(key))
		}
		ids := make([]int, len(old))
		for i, c := range old {
			ids[i] = c.ID
		}
		if _, err := tx.DeleteCards(ctx, p.TenantID, ids); err != nil {
			return nil, err
		}
	}
	out, err := insertTree(ctx, tx, p, s, key, 0, 0, []skills.CardNode{root})
	if err != nil {
		return nil, err
	}
	return out, cardEvent(ctx, tx, p, s, "import", out[0])
}

// rootTitle names the root card of a document that has no single top
// heading: the spec title for the plan, the topic for research, else the
// kind spelled out ("impl_plan" is "Impl plan").
func rootTitle(s skills.Spec, key skills.CardKey) string {
	switch {
	case key.Kind == skills.DocPlan && s.Title != "":
		return s.Title
	case key.Topic != "":
		return key.Topic
	}
	r := []rune(strings.NewReplacer("_", " ", "-", " ").Replace(string(key.Kind)))
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}
