package store

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// docTable maps a document kind to its append-only table and kind-only
// columns. Custom kinds share one table told apart by its kind column.
type docTable struct {
	name  string
	extra []string
	kind  skills.DocKind // set for custom_docs: rows filter on d.kind
}

var docTables = map[skills.DocKind]docTable{
	skills.DocPlan:     {name: "plan_docs"},
	skills.DocResearch: {name: "research_docs", extra: []string{"topic"}},
	skills.DocImplPlan: {name: "impl_plan_docs", extra: []string{"goal", "architecture", "tech_stack", "constraints", "review_focus"}},
	skills.DocRetro:    {name: "retro_docs"},
}

func tableOf(kind skills.DocKind) (docTable, error) {
	if dt, ok := docTables[kind]; ok {
		return dt, nil
	}
	if err := skills.ValidDocKind(kind); err != nil {
		return docTable{}, err
	}
	return docTable{name: "custom_docs", kind: kind}, nil
}

// extras points at the fields of d stored in the kind-only columns, in the
// order of docTable.extra; the same values serve insert arguments and scans.
func extras(d *skills.Document) []any {
	switch d.Kind {
	case skills.DocResearch:
		return []any{&d.Topic}
	case skills.DocImplPlan:
		if d.ImplPlan == nil {
			d.ImplPlan = &skills.ImplPlan{}
		}
		p := d.ImplPlan
		return []any{&p.Goal, &p.Architecture, &p.TechStack, strList{&p.Constraints}, strList{&p.ReviewFocus}}
	}
	return nil
}

// metaSelect reads DocMeta columns (then cols) of table d joined to its spec,
// with the arguments of its where clause.
func metaSelect(dt docTable, cols string, t skills.TenantID, id skills.SpecID) (string, []any) {
	q := `SELECT s.name, d.version, d.note, d.created_by, d.created_at` + cols + ` FROM ` + dt.name + ` d
		JOIN specs s ON s.tenant_id = d.tenant_id AND s.id = d.spec_id
		WHERE d.tenant_id = ? AND d.spec_id = ?`
	if dt.kind != "" {
		return q + ` AND d.kind = ?`, []any{t, id, dt.kind}
	}
	return q, []any{t, id}
}

func metaDest(m *skills.DocMeta) []any {
	return []any{&m.Spec, &m.Version, &m.Note, &m.CreatedBy, ts{&m.CreatedAt}}
}

// InsertDoc appends the next version (latest plus one) of in.Kind. A missing
// spec is skills.ErrNotFound; losing the version to a concurrent insert is
// skills.ErrConflict.
func (tx *Tx) InsertDoc(ctx context.Context, t skills.TenantID, id skills.SpecID, in skills.DocInput, by string) (skills.Document, error) {
	dt, err := tableOf(in.Kind)
	if err != nil {
		return skills.Document{}, err
	}
	d := skills.Document{DocMeta: skills.DocMeta{Kind: in.Kind, Topic: in.Topic}, ImplPlan: in.ImplPlan, Body: in.Body}
	cols := append([]string{"body", "note", "created_by"}, dt.extra...)
	args := append([]any{in.Body, in.Note, by}, extras(&d)...)
	same := ""
	if dt.kind != "" {
		cols, args = append([]string{"kind"}, cols...), append([]any{dt.kind, dt.kind}, args...)
		same = ` AND kind = ?`
	}
	marks := strings.TrimPrefix(strings.Repeat(", ?", len(cols)), ", ")
	var version int
	err = tx.row(ctx, `INSERT INTO `+dt.name+` (tenant_id, spec_id, version, `+strings.Join(cols, ", ")+`)
		SELECT s.tenant_id, s.id, (SELECT COALESCE(MAX(version), 0) + 1 FROM `+dt.name+`
			WHERE tenant_id = s.tenant_id AND spec_id = s.id`+same+`), `+marks+`
		FROM specs s WHERE s.tenant_id = ? AND s.id = ? RETURNING version`, append(args, t, id)...).Scan(&version)
	if isUnique(err) {
		return skills.Document{}, fmt.Errorf("%w: %s version taken concurrently", skills.ErrConflict, in.Kind)
	}
	if err != nil {
		return skills.Document{}, notFound(err, skills.ErrNotFound)
	}
	return tx.GetDoc(ctx, t, id, in.Kind, version)
}

// GetDoc returns one version of a document, the latest for version 0.
func (tx *Tx) GetDoc(ctx context.Context, t skills.TenantID, id skills.SpecID, kind skills.DocKind, version int) (skills.Document, error) {
	return tx.getDoc(ctx, t, id, kind, ` AND (? = 0 OR d.version = ?)`, version, version)
}

// LatestDoc returns the latest version a card tree publishes to: of k.Kind,
// and with k.Topic for research. None is skills.ErrNotFound.
func (tx *Tx) LatestDoc(ctx context.Context, t skills.TenantID, id skills.SpecID, k skills.CardKey) (skills.Document, error) {
	if k.Kind != skills.DocResearch {
		return tx.GetDoc(ctx, t, id, k.Kind, 0)
	}
	return tx.getDoc(ctx, t, id, k.Kind, ` AND d.topic = ?`, k.Topic)
}

// getDoc returns the newest version of kind matching the where clause.
func (tx *Tx) getDoc(ctx context.Context, t skills.TenantID, id skills.SpecID, kind skills.DocKind, where string, args ...any) (skills.Document, error) {
	dt, err := tableOf(kind)
	if err != nil {
		return skills.Document{}, err
	}
	d := skills.Document{DocMeta: skills.DocMeta{Kind: kind}}
	cols := ", d.body" + strings.Join(append([]string{""}, dt.extra...), ", d.")
	dest := append(append(metaDest(&d.DocMeta), &d.Body), extras(&d)...)
	q, qargs := metaSelect(dt, cols, t, id)
	err = tx.row(ctx, q+where+` ORDER BY d.version DESC LIMIT 1`, append(qargs, args...)...).Scan(dest...)
	return d, notFound(err, skills.ErrNotFound)
}

// ListDocs returns every version of a kind, newest first.
func (tx *Tx) ListDocs(ctx context.Context, t skills.TenantID, id skills.SpecID, kind skills.DocKind) ([]skills.DocMeta, error) {
	return tx.docMetas(ctx, t, id, kind, -1)
}

// LatestDocs returns the latest version of each kind present, in skills.DocKinds
// order, of research the latest version of each topic, newest first, then of
// each custom kind by name.
func (tx *Tx) LatestDocs(ctx context.Context, t skills.TenantID, id skills.SpecID) ([]skills.DocMeta, error) {
	var out []skills.DocMeta
	custom, err := collect(ctx, tx, func(r scanner) (skills.DocKind, error) {
		var k skills.DocKind
		return k, r.Scan(&k)
	}, `SELECT DISTINCT kind FROM custom_docs WHERE tenant_id = ? AND spec_id = ? ORDER BY kind`, t, id)
	if err != nil {
		return nil, err
	}
	for _, k := range append(slices.Clone(skills.DocKinds), custom...) {
		limit := 1
		if k == skills.DocResearch {
			limit = -1
		}
		ms, err := tx.docMetas(ctx, t, id, k, limit)
		if err != nil {
			return nil, err
		}
		seen := map[string]bool{}
		for _, m := range ms {
			if !seen[m.Topic] {
				seen[m.Topic] = true
				out = append(out, m)
			}
		}
	}
	return out, nil
}

// docMetas lists versions newest first, at most limit (-1 for all).
func (tx *Tx) docMetas(ctx context.Context, t skills.TenantID, id skills.SpecID, kind skills.DocKind, limit int) ([]skills.DocMeta, error) {
	dt, err := tableOf(kind)
	if err != nil {
		return nil, err
	}
	research := kind == skills.DocResearch
	cols := ""
	if research {
		cols = ", d.topic"
	}
	q, args := metaSelect(dt, cols, t, id)
	q += ` ORDER BY d.version DESC`
	if limit > 0 {
		q, args = q+` LIMIT ?`, append(args, limit)
	}
	return collect(ctx, tx, func(r scanner) (skills.DocMeta, error) {
		m := skills.DocMeta{Kind: kind}
		dest := metaDest(&m)
		if research {
			dest = append(dest, &m.Topic)
		}
		err := r.Scan(dest...)
		return m, err
	}, q, args...)
}
