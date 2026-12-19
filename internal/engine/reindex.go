package engine

import (
	"context"
	"encoding/json"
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
	var edited []store.Skill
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
					edited = append(edited, s)
				}
			}
			return nil
		})
		if err != nil {
			return out, err
		}
	}
	for _, s := range edited {
		out.Edited = append(out.Edited, s.Name)
		var created bool
		err := e.st.Tx(ctx, func(tx *store.Tx) (err error) {
			created, err = e.keepEdited(ctx, tx, p, s.ID)
			return err
		})
		reason, shown := reasonOf(err)
		switch {
		case err == nil && created:
			out.Copies = append(out.Copies, s.Name+localSuffix)
		case err == nil:
		case shown:
			out.Problems = append(out.Problems, fmt.Sprintf("%s was not kept as %s%s: %s", s.Name, s.Name, localSuffix, reason))
		default:
			return out, err
		}
	}
	return out, nil
}

const localSuffix = "-local"

// keepEdited makes the skill NAME-local, a native skill, out of the draft and
// files of the imported skill id; when the published version of the original was
// edited too, it publishes the copy. It reports false when the copy exists from
// an earlier run.
func (e *Engine) keepEdited(ctx context.Context, tx *store.Tx, p skills.Principal, id skills.SkillID) (bool, error) {
	t := p.TenantID
	orig, err := tx.LockSkill(ctx, t, id)
	if err != nil {
		return false, err
	}
	name := orig.Name + localSuffix
	if !skills.ValidSkillName(name) {
		return false, skills.Refused(skills.ErrInvalid, name+" is not a valid skill name")
	}
	if have, err := tx.SkillByName(ctx, t, name); err == nil {
		made, err := e.isCopyOf(ctx, tx, t, have.ID, orig.Name)
		if made || err != nil {
			return false, err
		}
		return false, skills.Refused(skills.ErrExists, name+" is taken by a skill from elsewhere")
	} else if !errorsIsNotFound(err) {
		return false, err
	}
	text, err := e.draftText(ctx, tx, t, orig)
	if err != nil {
		return false, err
	}
	if text, err = renamed(text, name); err != nil {
		return false, err
	}
	s, err := tx.InsertSkill(ctx, t, store.Skill{Name: name, Description: orig.Description, Trigger: orig.Trigger, CategoryID: orig.CategoryID, CreatedBy: p.By()})
	if errorsIsExists(err) {
		return false, skills.Refused(skills.ErrExists, name+" is taken by a skill from elsewhere")
	}
	if err != nil {
		return false, err
	}
	if err := e.fillDraft(ctx, tx, t, &s, text); err != nil {
		return false, err
	}
	files, err := tx.ListDraftFiles(ctx, t, orig.ID)
	if err != nil {
		return false, err
	}
	for _, f := range files {
		if err := tx.SetDraftFile(ctx, t, s.ID, f); err != nil {
			return false, err
		}
	}
	if err := tx.UpdateSkillRow(ctx, t, s); err != nil {
		return false, err
	}
	if err := e.event(ctx, tx, p, &s.ID, "skill_created", map[string]any{"name": s.Name, "category": orig.Category, "copy_of": orig.Name}); err != nil {
		return false, err
	}
	if orig.SourceModified {
		note := "copy of " + orig.Name + " kept by admin reindex"
		if _, err := e.publishTx(ctx, tx, p, &s, skills.PublishInput{DraftRev: s.DraftRev, Note: note}, true); err != nil {
			return false, err
		}
	}
	return true, nil
}

// isCopyOf reports whether the skill id was created by keepEdited from the skill
// original.
func (e *Engine) isCopyOf(ctx context.Context, tx *store.Tx, t skills.TenantID, id skills.SkillID, original string) (bool, error) {
	events, err := tx.ListEvents(ctx, t, id, 0, 0, 0)
	if err != nil {
		return false, err
	}
	for _, ev := range events {
		var data struct {
			CopyOf string `json:"copy_of"`
		}
		if ev.Action == "skill_created" && json.Unmarshal(ev.Data, &data) == nil && data.CopyOf == original {
			return true, nil
		}
	}
	return false, nil
}
