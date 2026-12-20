package engine

import (
	"context"
	"slices"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

// Closure implements skills.Service. It walks the mentions of the published
// versions from the named skills, and returns every skill reached, those a
// skill mentions before it. A member without a published version refuses the
// call, all of them named at once.
func (e *Engine) Closure(ctx context.Context, p skills.Principal, names []string) (out skills.Closure, err error) {
	err = e.read(ctx, p, skills.RoleRead, func(tx *store.Tx) error {
		published := !e.access(p.TenantID).Allows(p, skills.RoleWrite)
		for _, n := range names {
			if _, err := skillNamed(ctx, tx, p.TenantID, n, published); err != nil {
				return err
			}
		}
		list, err := tx.ListSkills(ctx, p.TenantID, store.SkillFilter{})
		if err != nil {
			return err
		}
		edges, err := tx.PublishedMentionEdges(ctx, p.TenantID)
		if err != nil {
			return err
		}
		byName := map[string]store.Skill{}
		for _, s := range list {
			byName[s.Name] = s
		}
		toolsOf, err := tx.PublishedToolNames(ctx, p.TenantID)
		if err != nil {
			return err
		}
		needs := map[string][]string{}
		for _, ed := range edges {
			needs[ed.From] = append(needs[ed.From], ed.To)
		}

		requiredBy := map[string][]string{}
		seen := map[string]bool{}
		queue := slices.Clone(names)
		for _, n := range names {
			seen[n] = true
		}
		for len(queue) > 0 {
			n := queue[0]
			queue = queue[1:]
			for _, d := range needs[n] {
				if d != n && !slices.Contains(requiredBy[d], n) {
					requiredBy[d] = append(requiredBy[d], n)
				}
				if !seen[d] {
					seen[d] = true
					queue = append(queue, d)
				}
			}
		}

		var order []string
		done := map[string]bool{}
		var visit func(n string)
		visit = func(n string) {
			if done[n] {
				return
			}
			done[n] = true
			for _, d := range needs[n] {
				visit(d)
			}
			order = append(order, n)
		}
		for _, n := range names {
			visit(n)
		}

		var unpublished []string
		out = skills.Closure{Skills: make([]skills.ClosureSkill, 0, len(order))}
		for _, n := range order {
			s := byName[n]
			if s.PublishedVersion == 0 {
				unpublished = append(unpublished, n)
				continue
			}
			by := requiredBy[n]
			if by == nil {
				by = []string{}
			}
			tools := toolsOf[n]
			if tools == nil {
				tools = []string{}
			}
			out.Skills = append(out.Skills, skills.ClosureSkill{
				Name: n, Category: s.Category, Version: s.PublishedVersion,
				Artifact: s.PublishedArtifact, ArtifactPath: s.PublishedArtifactPath,
				Requested: slices.Contains(names, n), RequiredBy: by, Tools: tools,
			})
		}
		if len(unpublished) > 0 {
			return &skills.UnpublishedDependencyError{Names: unpublished}
		}
		return nil
	})
	return out, err
}
