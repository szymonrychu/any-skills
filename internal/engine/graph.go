package engine

import (
	"context"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

// blockers returns the edges touching refs and, per node, its unsatisfied
// depends_on targets.
func blockers(ctx context.Context, tx *store.Tx, tenant skills.TenantID, refs []skills.Ref) ([]skills.Edge, map[skills.Ref][]skills.Ref, error) {
	edges, err := tx.EdgesTouching(ctx, tenant, refs)
	if err != nil {
		return nil, nil, err
	}
	var targets []skills.Ref
	for _, e := range edges {
		if e.Relation == skills.RelDependsOn {
			targets = append(targets, e.To)
		}
	}
	status, err := tx.Statuses(ctx, tenant, targets)
	if err != nil {
		return nil, nil, err
	}
	return edges, skills.BlockedBy(edges, status), nil
}

// withBlocked sets Blocked, BlockedBy, PartOf and DependsOn on each task.
func withBlocked(ctx context.Context, tx *store.Tx, tenant skills.TenantID, ts []skills.Task) ([]skills.Task, error) {
	refs := make([]skills.Ref, len(ts))
	for i, t := range ts {
		refs[i] = t.Ref()
	}
	edges, blocked, err := blockers(ctx, tx, tenant, refs)
	for i := range ts {
		r := ts[i].Ref()
		ts[i].Blocked = len(blocked[r]) > 0
		ts[i].BlockedBy = blocked[r]
		ts[i].PartOf, ts[i].DependsOn = nil, nil
		for _, e := range edges {
			switch {
			case e.From != r:
			case e.Relation == skills.RelPartOf:
				ts[i].PartOf = &e.To
			case e.Relation == skills.RelDependsOn:
				ts[i].DependsOn = append(ts[i].DependsOn, e.To)
			}
		}
	}
	return ts, err
}

// tree is a spec with its tasks, the edges touching them and what blocks each.
type tree struct {
	spec    skills.Spec
	tasks   []skills.Task
	edges   []skills.Edge
	blocked map[skills.Ref][]skills.Ref
}

func loadTree(ctx context.Context, tx *store.Tx, tenant skills.TenantID, s skills.Spec) (tr tree, err error) {
	tr.spec = s
	if tr.tasks, err = tx.ListTasks(ctx, tenant, store.TaskQuery{SpecID: s.ID}); err != nil {
		return tr, err
	}
	refs := []skills.Ref{s.Ref()}
	for _, t := range tr.tasks {
		refs = append(refs, t.Ref())
	}
	tr.edges, tr.blocked, err = blockers(ctx, tx, tenant, refs)
	return tr, err
}

// Graph returns the spec, its tasks and the external nodes they depend on,
// with the edges touching the spec's nodes and leaf progress per node.
func (e *Engine) Graph(ctx context.Context, p skills.Principal, ref string) (g skills.Graph, err error) {
	err = e.read(ctx, p, skills.RoleRead, func(tx *store.Tx) error {
		s, err := spec(ctx, tx, p.TenantID, ref)
		if err != nil {
			return err
		}
		tr, err := loadTree(ctx, tx, p.TenantID, s)
		if err != nil {
			return err
		}
		total, per := skills.Rollup(tr.tasks, tr.edges, tr.blocked)
		g = skills.Graph{Spec: s.Name, Edges: tr.edges, Nodes: []skills.Node{{
			Ref: s.Ref(), Title: s.Title, Status: string(s.Status),
			Blocked: len(tr.blocked[s.Ref()]) > 0, Done: total.Done, Total: total.Total,
		}}}
		own := map[skills.Ref]bool{s.Ref(): true}
		for _, t := range tr.tasks {
			own[t.Ref()] = true
			g.Nodes = append(g.Nodes, skills.Node{
				Ref: t.Ref(), Title: t.Title, Status: string(t.Status), Kind: t.Kind,
				Blocked: len(tr.blocked[t.Ref()]) > 0, Done: per[t.ID].Done, Total: per[t.ID].Total,
			})
		}
		var ext []skills.Ref
		for _, e := range tr.edges {
			for _, r := range []skills.Ref{e.From, e.To} {
				if !own[r] {
					own[r] = true
					ext = append(ext, r)
				}
			}
		}
		titles, err := tx.Titles(ctx, p.TenantID, ext)
		if err != nil {
			return err
		}
		status, err := tx.Statuses(ctx, p.TenantID, ext)
		if err != nil {
			return err
		}
		for _, r := range ext {
			g.Nodes = append(g.Nodes, skills.Node{Ref: r, Title: titles[r], Status: status[r], Blocked: len(tr.blocked[r]) > 0, External: true})
		}
		g.Mermaid = skills.Mermaid(g)
		return nil
	})
	return g, err
}
