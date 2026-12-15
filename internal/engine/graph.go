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

// History implements skills.Service. Events come newest first: After keeps
// those above a seq, Before those below one. A filter without a limit gets 100
// events and no call returns more than 500. A reader sees the events of published
// skills and those about no skill (categories) only, and a skill that is not
// published is an unknown skill to it.
func (e *Engine) History(ctx context.Context, p skills.Principal, f skills.HistoryFilter) (out []skills.Event, err error) {
	err = e.read(ctx, p, skills.RoleRead, func(tx *store.Tx) error {
		if err := f.Validate(); err != nil {
			return err
		}
		if f.After > 0 && f.Before > 0 {
			return invalidf("give after or before, not both")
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
			out, err = tx.ListEvents(ctx, p.TenantID, id, f.After, f.Before, limit)
			if out == nil {
				out = []skills.Event{}
			}
			return err
		}
		if id != 0 {
			out, err = tx.ListEvents(ctx, p.TenantID, id, f.After, f.Before, limit)
			if out == nil {
				out = []skills.Event{}
			}
			return err
		}
		// One query: the events about no skill, and those of live published
		// skills matched by id (a name can be shared with a deleted skill).
		out, err = tx.ListPublishedEvents(ctx, p.TenantID, f.After, f.Before, limit)
		if out == nil {
			out = []skills.Event{}
		}
		return err
	})
	return out, err
}
