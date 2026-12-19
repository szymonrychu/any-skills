package engine

import (
	"context"
	"fmt"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

// Reindex is what AdminReindex did: the imported skills it re-linked, the names
// of those edited before imported skills became read-only, the copies it made
// of them and what it could not do.
type Reindex struct {
	Relinked int      `json:"relinked"`
	Edited   []string `json:"edited"`
	Copies   []string `json:"copies"`
	Problems []string `json:"problems"`
}

// AdminReindex makes the mention rows of every imported skill of the tenant of
// p match its repository, and lists the imports whose draft or published
// version differs from what was imported. Admin only.
func (e *Engine) AdminReindex(ctx context.Context, p skills.Principal) (Reindex, error) {
	out := Reindex{Edited: []string{}, Copies: []string{}, Problems: []string{}}
	if !p.Admin {
		return out, fmt.Errorf("%w: a reindex needs an admin principal", skills.ErrForbidden)
	}
	t := p.TenantID
	var repos []string
	if err := e.st.Read(ctx, func(tx *store.Tx) (err error) {
		repos, err = tx.ImportedRepos(ctx, t)
		return err
	}); err != nil {
		return out, err
	}
	for _, repo := range repos {
		err := e.st.Tx(ctx, func(tx *store.Tx) error {
			list, err := e.relinkRepo(ctx, tx, t, repo)
			if err != nil {
				return err
			}
			out.Relinked += len(list)
			for _, s := range list {
				cur, err := e.draftDigest(ctx, tx, t, s)
				if err != nil {
					return err
				}
				if cur != s.Source.Digest || s.SourceModified {
					out.Edited = append(out.Edited, s.Name)
				}
			}
			return nil
		})
		if err != nil {
			return out, err
		}
	}
	return out, nil
}
