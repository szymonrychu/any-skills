package engine

import (
	"context"
	"strconv"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

// PutDoc stores the next version of a document and rebuilds the kind's card
// tree from its body (headings up to in.SplitLevel become cards), so the
// cards and the latest version agree. The stored body is the compiled tree.
// An archived spec is skills.ErrConflict.
func (e *Engine) PutDoc(ctx context.Context, p skills.Principal, ref string, in skills.DocInput) (d skills.Document, err error) {
	if err = e.allow(p, skills.RoleWrite); err != nil {
		return d, err
	}
	if err = in.Validate(); err != nil {
		return d, err
	}
	err = e.write(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		s, err := writableSpec(ctx, tx, p.TenantID, ref)
		if err != nil {
			return err
		}
		key := skills.CardKey{Kind: in.Kind, Topic: in.Topic}
		root, err := parseTree(s, key, in.Body, "", in.SplitLevel)
		if err != nil {
			return err
		}
		if _, err := replaceTree(ctx, tx, p, s, key, root, true); err != nil {
			return err
		}
		cards, err := tx.ListCards(ctx, p.TenantID, s.ID, key)
		if err != nil {
			return err
		}
		in.Body = Compile(nest(cards, 0))
		d, err = putDoc(ctx, tx, p, s, in)
		return err
	})
	return d, err
}

// putDoc stores the next version of a validated document and records doc_put.
func putDoc(ctx context.Context, tx *store.Tx, p skills.Principal, s skills.Spec, in skills.DocInput) (skills.Document, error) {
	d, err := tx.InsertDoc(ctx, p.TenantID, s.ID, in, p.Subject)
	if err != nil {
		return d, err
	}
	return d, event(ctx, tx, p, s, skills.EvDocPut, map[string]string{"kind": string(in.Kind), "version": strconv.Itoa(d.Version)})
}

// GetDoc returns one version of a document, the latest for version 0.
func (e *Engine) GetDoc(ctx context.Context, p skills.Principal, ref string, kind skills.DocKind, version int) (d skills.Document, err error) {
	err = e.read(ctx, p, skills.RoleRead, func(tx *store.Tx) error {
		s, err := spec(ctx, tx, p.TenantID, ref)
		if err != nil {
			return err
		}
		d, err = tx.GetDoc(ctx, p.TenantID, s.ID, kind, version)
		return err
	})
	return d, err
}

// ListDocs lists every version of a document kind, newest first.
func (e *Engine) ListDocs(ctx context.Context, p skills.Principal, ref string, kind skills.DocKind) (out []skills.DocMeta, err error) {
	err = e.read(ctx, p, skills.RoleRead, func(tx *store.Tx) error {
		s, err := spec(ctx, tx, p.TenantID, ref)
		if err != nil {
			return err
		}
		out, err = tx.ListDocs(ctx, p.TenantID, s.ID, kind)
		return err
	})
	return out, err
}
