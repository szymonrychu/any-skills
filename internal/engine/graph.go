package engine

import (
	"context"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

// Graph implements skills.Service. Without drafts: the skills that have a
// published version and the mentions of their published versions. With drafts
// (a writer): every live skill and the mentions of the draft cards.
func (e *Engine) Graph(ctx context.Context, p skills.Principal, drafts bool) (out skills.Graph, err error) {
	role := skills.RoleRead
	if drafts {
		role = skills.RoleWrite
	}
	out = skills.Graph{Nodes: []skills.GraphNode{}, Edges: []skills.GraphEdge{}}
	err = e.read(ctx, p, role, func(tx *store.Tx) error {
		list, edges, err := tx.GraphRows(ctx, p.TenantID, drafts)
		if err != nil {
			return err
		}
		degree := map[string]int{}
		for _, ed := range edges {
			out.Edges = append(out.Edges, skills.GraphEdge{From: ed.From, To: ed.To})
			degree[ed.From]++
			if ed.To != ed.From {
				degree[ed.To]++
			}
		}
		for _, s := range list {
			desc := s.Description
			if !drafts {
				v, err := tx.GetVersion(ctx, p.TenantID, s.ID, s.PublishedVersion)
				if err != nil {
					return err
				}
				desc = v.Description
			}
			out.Nodes = append(out.Nodes, skills.GraphNode{Name: s.Name, Category: s.Category, Description: desc,
				Degree: degree[s.Name], Published: s.PublishedVersion > 0, Changed: s.Changed})
		}
		return nil
	})
	return out, err
}

// History implements skills.Service. A filter without a limit gets 100 events
// and no call returns more than 500. A reader sees the events of published
// skills and those about no skill (categories) only, and a skill that is not
// published is an unknown skill to it.
func (e *Engine) History(ctx context.Context, p skills.Principal, f skills.HistoryFilter) (out []skills.Event, err error) {
	err = e.read(ctx, p, skills.RoleRead, func(tx *store.Tx) error {
		if err := f.Validate(); err != nil {
			return err
		}
		limit := f.Limit
		if limit == 0 {
			limit = historyDefault
		}
		limit = min(limit, historyMax)
		published := !e.access(p.TenantID).Allows(p, skills.RoleWrite)
		var id skills.SkillID
		if f.Skill != "" {
			s, err := skillNamed(ctx, tx, p.TenantID, f.Skill, published)
			if err != nil {
				return err
			}
			id = s.ID
		}
		out = []skills.Event{}
		if !published {
			out, err = tx.ListEvents(ctx, p.TenantID, id, f.After, limit)
			if out == nil {
				out = []skills.Event{}
			}
			return err
		}
		visible := map[string]bool{"": true}
		list, err := tx.ListSkills(ctx, p.TenantID, store.SkillFilter{PublishedOnly: true})
		if err != nil {
			return err
		}
		for _, s := range list {
			visible[s.Name] = true
		}
		after := f.After
		for len(out) < limit {
			batch, err := tx.ListEvents(ctx, p.TenantID, id, after, historyMax)
			if err != nil {
				return err
			}
			for _, ev := range batch {
				after = ev.Seq
				if visible[ev.Skill] && len(out) < limit {
					out = append(out, ev)
				}
			}
			if len(batch) < historyMax {
				break
			}
		}
		return nil
	})
	return out, err
}
