package engine

import (
	"context"
	"fmt"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

// AddEdge links two nodes of the tenant; part_of stays within one spec, an
// archived From spec is skills.ErrConflict, a cycle is skills.ErrConflict and a duplicate skills.ErrExists (both from the store).
func (e *Engine) AddEdge(ctx context.Context, p skills.Principal, edge skills.Edge) (skills.Edge, error) {
	if err := e.allow(p, skills.RoleWrite); err != nil {
		return edge, err
	}
	if err := edge.Validate(); err != nil {
		return edge, err
	}
	return edge, e.write(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		from, err := nodeSpec(ctx, tx, p.TenantID, edge.From)
		if err != nil {
			return err
		}
		to, err := nodeSpec(ctx, tx, p.TenantID, edge.To)
		if err != nil {
			return err
		}
		if edge.Relation == skills.RelPartOf && from.ID != to.ID {
			return fmt.Errorf("%w: part_of links tasks of one spec", skills.ErrInvalid)
		}
		if err := writable(from); err != nil {
			return err
		}
		return insertEdge(ctx, tx, p, from.ID, edge)
	})
}

// RemoveEdge deletes an edge; a malformed one is skills.ErrInvalid, a missing one
// skills.ErrNotFound and one under an archived From spec skills.ErrConflict.
func (e *Engine) RemoveEdge(ctx context.Context, p skills.Principal, edge skills.Edge) error {
	if err := e.allow(p, skills.RoleWrite); err != nil {
		return err
	}
	if err := edge.Validate(); err != nil {
		return err
	}
	return e.write(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		from, err := nodeSpec(ctx, tx, p.TenantID, edge.From)
		if err != nil {
			return err
		}
		if err := writable(from); err != nil {
			return err
		}
		ok, err := tx.DeleteEdge(ctx, p.TenantID, edge)
		if err != nil {
			return err
		}
		if !ok {
			return skills.NotFound("edge %s %s %s", edge.From, edge.Relation, edge.To)
		}
		return record(ctx, tx, p, from.ID, edge.From, skills.EvEdgeRemoved, edgeDetail(edge))
	})
}

// insertEdge inserts edge and records edge_added in spec, the From node's spec.
func insertEdge(ctx context.Context, tx *store.Tx, p skills.Principal, spec skills.SpecID, edge skills.Edge) error {
	if err := tx.InsertEdge(ctx, p.TenantID, edge, p.Subject); err != nil {
		return err
	}
	return record(ctx, tx, p, spec, edge.From, skills.EvEdgeAdded, edgeDetail(edge))
}

func edgeDetail(edge skills.Edge) map[string]string {
	return map[string]string{"relation": string(edge.Relation), "to": edge.To.String()}
}

// nodeSpec returns the spec a node belongs to (a spec is its own); a missing
// node is skills.ErrNotFound.
func nodeSpec(ctx context.Context, tx *store.Tx, tenant skills.TenantID, r skills.Ref) (skills.Spec, error) {
	if r.Type == skills.NodeSpec {
		return tx.SpecByID(ctx, tenant, skills.SpecID(r.ID))
	}
	t, err := tx.GetTask(ctx, tenant, skills.TaskID(r.ID))
	if err != nil {
		return skills.Spec{}, err
	}
	return tx.SpecByName(ctx, tenant, t.Spec)
}
