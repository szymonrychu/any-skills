package store

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/szymonrychu/any-skills/internal/skills"
)

const edgeSelect = `SELECT from_type, from_id, relation, to_type, to_id FROM edges WHERE tenant_id = ?`

const edgeOrder = ` ORDER BY from_type, from_id, relation, to_type, to_id`

func scanEdge(r scanner) (skills.Edge, error) {
	var e skills.Edge
	err := r.Scan(&e.From.Type, &e.From.ID, &e.Relation, &e.To.Type, &e.To.ID)
	return e, err
}

// InsertEdge adds e. An edge closing a cycle among the tenant's edges of its
// relation is skills.ErrConflict; a duplicate is skills.ErrExists and leaves tx usable. Endpoints are the
// engine's to check. On Postgres, inserts of one tenant and relation take a
// transaction advisory lock first, so two concurrent inserts cannot each miss
// the other's half of a cycle under READ COMMITTED; SQLite has one writer.
func (tx *Tx) InsertEdge(ctx context.Context, t skills.TenantID, e skills.Edge, by string) error {
	if tx.pg {
		if _, err := tx.exec(ctx, `SELECT pg_advisory_xact_lock(hashtext(?), hashtext(?))`, t, e.Relation); err != nil {
			return err
		}
	}
	edges, err := tx.EdgesOf(ctx, t, e.Relation)
	if err != nil {
		return err
	}
	if skills.HasCycle(edges, e) {
		return fmt.Errorf("%w: %s %s %s closes a cycle", skills.ErrConflict, e.From, e.Relation, e.To)
	}
	// ON CONFLICT DO NOTHING keeps a Postgres transaction usable after a
	// duplicate, so a caller ignoring ErrExists can go on in the same tx.
	n, err := tx.exec(ctx, `INSERT INTO edges (tenant_id, from_type, from_id, relation, to_type, to_id, created_by)
		VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`, t, e.From.Type, e.From.ID, e.Relation, e.To.Type, e.To.ID, by)
	if err != nil {
		return err
	}
	if n == 0 {
		return skills.ErrExists
	}
	return nil
}

// DeleteEdge removes e; false when it does not exist.
func (tx *Tx) DeleteEdge(ctx context.Context, t skills.TenantID, e skills.Edge) (bool, error) {
	n, err := tx.exec(ctx, `DELETE FROM edges WHERE tenant_id = ? AND from_type = ? AND from_id = ?
		AND relation = ? AND to_type = ? AND to_id = ?`, t, e.From.Type, e.From.ID, e.Relation, e.To.Type, e.To.ID)
	return n == 1, err
}

// refsPerQuery bounds the refs bound in one statement (two parameters each in
// EdgesTouching), far below SQLite's 32766 and Postgres' 65535 parameters.
const refsPerQuery = 1000

// EdgesTouching returns the edges whose from or to is one of refs, each once,
// in edge order. Refs are queried in chunks of refsPerQuery.
func (tx *Tx) EdgesTouching(ctx context.Context, t skills.TenantID, refs []skills.Ref) ([]skills.Edge, error) {
	var out []skills.Edge
	seen := map[skills.Edge]bool{}
	for chunk := range slices.Chunk(refs, refsPerQuery) {
		from, fromArgs := refsIn("from", chunk)
		to, toArgs := refsIn("to", chunk)
		args := append(append([]any{t}, fromArgs...), toArgs...)
		edges, err := collect(ctx, tx, scanEdge, edgeSelect+` AND (`+from+` OR `+to+`)`+edgeOrder, args...)
		if err != nil {
			return nil, err
		}
		for _, e := range edges {
			if !seen[e] {
				seen[e] = true
				out = append(out, e)
			}
		}
	}
	slices.SortFunc(out, compareEdges)
	return out, nil
}

// compareEdges orders edges like edgeOrder.
func compareEdges(a, b skills.Edge) int {
	return cmp.Or(cmp.Compare(a.From.Type, b.From.Type), cmp.Compare(a.From.ID, b.From.ID),
		cmp.Compare(a.Relation, b.Relation), cmp.Compare(a.To.Type, b.To.Type), cmp.Compare(a.To.ID, b.To.ID))
}

// EdgesOf returns every edge of rel in the tenant.
func (tx *Tx) EdgesOf(ctx context.Context, t skills.TenantID, rel skills.Relation) ([]skills.Edge, error) {
	return collect(ctx, tx, scanEdge, edgeSelect+` AND relation = ?`+edgeOrder, t, rel)
}

// Statuses returns the status of each ref in the tenant; missing refs are absent.
func (tx *Tx) Statuses(ctx context.Context, t skills.TenantID, refs []skills.Ref) (map[skills.Ref]string, error) {
	return tx.nodeColumn(ctx, t, refs, "status")
}

// Titles returns the title of each ref in the tenant; missing refs are absent.
func (tx *Tx) Titles(ctx context.Context, t skills.TenantID, refs []skills.Ref) (map[skills.Ref]string, error) {
	return tx.nodeColumn(ctx, t, refs, "title")
}

var nodeTables = map[skills.NodeType]string{skills.NodeSpec: "specs", skills.NodeTask: "tasks"}

func (tx *Tx) nodeColumn(ctx context.Context, t skills.TenantID, refs []skills.Ref, col string) (map[skills.Ref]string, error) {
	out := map[skills.Ref]string{}
	type kv struct {
		id int64
		v  string
	}
	scan := func(r scanner) (kv, error) {
		var x kv
		err := r.Scan(&x.id, &x.v)
		return x, err
	}
	for typ, all := range idsByType(refs) {
		for ids := range slices.Chunk(all, refsPerQuery) {
			rows, err := collect(ctx, tx, scan, `SELECT id, `+col+` FROM `+nodeTables[typ]+` WHERE tenant_id = ? AND id IN (`+marks(len(ids))+`)`,
				append([]any{t}, ids...)...)
			if err != nil {
				return nil, err
			}
			for _, x := range rows {
				out[skills.Ref{Type: typ, ID: x.id}] = x.v
			}
		}
	}
	return out, nil
}

// idsByType groups the ids of refs by node type.
func idsByType(refs []skills.Ref) map[skills.NodeType][]any {
	out := map[skills.NodeType][]any{}
	for _, r := range refs {
		out[r.Type] = append(out[r.Type], r.ID)
	}
	return out
}

// refsIn is the condition "the <end>_type/<end>_id pair is one of refs" and its arguments.
func refsIn(end string, refs []skills.Ref) (string, []any) {
	var conds []string
	var args []any
	for typ, ids := range idsByType(refs) {
		conds = append(conds, `(`+end+`_type = ? AND `+end+`_id IN (`+marks(len(ids))+`))`)
		args = append(append(args, typ), ids...)
	}
	return `(` + strings.Join(conds, ` OR `) + `)`, args
}

func marks(n int) string { return strings.TrimSuffix(strings.Repeat("?, ", n), ", ") }
