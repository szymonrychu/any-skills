package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/szymonrychu/any-skills/internal/skillmd"
	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

const adminOnlyText = "only an admin can bring back a deleted skill"

// errTaken is returned inside the transaction of UndeleteSkill when the unique
// indexes refuse the name or the source at the last moment, after the checks
// passed; the call then looks again to give the right text.
var errTaken = errors.New("name or source taken")

// requireAdmin refuses anyone below admin, and every agent login whatever its
// role, with text.
func (e *Engine) requireAdmin(p skills.Principal, text string) error {
	if p.AgentClient || !e.access(p.TenantID).Allows(p, skills.RoleAdmin) {
		return skills.Refused(skills.ErrForbidden, text)
	}
	return nil
}

// DeletedSkills implements skills.Service. Admin only.
func (e *Engine) DeletedSkills(ctx context.Context, p skills.Principal) (out []skills.DeletedSkill, err error) {
	if err := e.requireAdmin(p, "only an admin can see deleted skills"); err != nil {
		return nil, err
	}
	err = e.st.Read(ctx, func(tx *store.Tx) error {
		out, err = tx.ListDeletedSkills(ctx, p.TenantID)
		return err
	})
	if out == nil {
		out = []skills.DeletedSkill{}
	}
	return out, err
}

// UndeleteSkill implements skills.Service: it brings the deleted skill id back
// in one transaction, with the same id, its draft and its versions. The name
// (in.Name, else its own) and the source must be free among live skills. Admin
// only, and never through MCP.
func (e *Engine) UndeleteSkill(ctx context.Context, p skills.Principal, id skills.SkillID, in skills.UndeleteInput) (skills.Draft, error) {
	if err := e.requireAdmin(p, adminOnlyText); err != nil {
		return skills.Draft{}, err
	}
	var out skills.Draft
	err := e.st.Tx(ctx, func(tx *store.Tx) (err error) {
		out, err = e.undelete(ctx, tx, p, id, in)
		return err
	})
	if errors.Is(err, errTaken) {
		// Two writers raced for the name or the source: look again, now that the
		// other one has committed, to say which it is.
		err = e.st.Read(ctx, func(tx *store.Tx) error {
			s, err := tx.AnySkillByID(ctx, p.TenantID, id)
			if err != nil {
				return err
			}
			if err := takenRefusal(ctx, tx, p.TenantID, s, undeleteName(s, in)); err != nil {
				return err
			}
			return skills.Refused(skills.ErrConflict, fmt.Sprintf("%s could not be brought back just now; try again", s.Name))
		})
	}
	return out, err
}

func undeleteName(s store.Skill, in skills.UndeleteInput) string {
	if in.Name != "" {
		return in.Name
	}
	return s.Name
}

// takenRefusal is the refusal of C7 when the name, or else the source, of the
// deleted skill s is held by a live skill; nil when both are free.
func takenRefusal(ctx context.Context, tx *store.Tx, t skills.TenantID, s store.Skill, name string) error {
	if _, err := tx.SkillByName(ctx, t, name); err == nil {
		return skills.Refused(skills.ErrExists, fmt.Sprintf("%s cannot be brought back: a skill named %q exists; give another name", s.Name, name))
	} else if !errorsIsNotFound(err) {
		return err
	}
	if s.Source != nil {
		other, err := tx.SkillBySource(ctx, t, s.Source.Repo, s.Source.Path)
		if err == nil {
			return skills.Refused(skills.ErrExists, fmt.Sprintf("%s cannot be brought back: its source %s %s now belongs to the skill %s", s.Name, s.Source.Repo, s.Source.Path, other.Name))
		}
		if !errorsIsNotFound(err) {
			return err
		}
	}
	return nil
}

func (e *Engine) undelete(ctx context.Context, tx *store.Tx, p skills.Principal, id skills.SkillID, in skills.UndeleteInput) (skills.Draft, error) {
	if err := in.Validate(); err != nil {
		return skills.Draft{}, err
	}
	t := p.TenantID
	s, err := tx.AnySkillByID(ctx, t, id)
	if errorsIsNotFound(err) {
		return skills.Draft{}, skills.NotFound("deleted skill")
	}
	if err != nil {
		return skills.Draft{}, err
	}
	if s.DeletedAt.IsZero() {
		return skills.Draft{}, skills.NotFound("deleted skill")
	}
	name := undeleteName(s, in)
	if err := takenRefusal(ctx, tx, t, s, name); err != nil {
		return skills.Draft{}, err
	}

	catName := in.Category
	if catName == "" {
		list, err := tx.ListDeletedSkills(ctx, t)
		if err != nil {
			return skills.Draft{}, err
		}
		for _, d := range list {
			if d.ID == id {
				catName = d.Category
			}
		}
	}
	if !skills.ValidName(catName) {
		return skills.Draft{}, invalidf("give a category: the deleted skill has none on record")
	}
	cat, err := e.categoryFor(ctx, tx, p, catName)
	if err != nil {
		return skills.Draft{}, err
	}
	if err := tx.UndeleteSkill(ctx, t, id, name, cat.ID); err != nil {
		if errorsIsExists(err) {
			return skills.Draft{}, errTaken
		}
		return skills.Draft{}, err
	}
	s, err = tx.SkillByID(ctx, t, id)
	if err != nil {
		return skills.Draft{}, err
	}
	if h, err := skillmd.ReadHeader(s.Header); err == nil && h.HasName && h.Name != s.Name {
		s.Header = h.WithName(s.Name)
		if err := tx.UpdateSkillRow(ctx, t, s); err != nil {
			return skills.Draft{}, err
		}
	}
	if err := e.rebuildMentions(ctx, tx, t, &s); err != nil {
		return skills.Draft{}, err
	}
	if err := e.event(ctx, tx, p, &id, "skill_undeleted", map[string]any{"name": s.Name, "category": cat.Name}); err != nil {
		return skills.Draft{}, err
	}
	return e.draftOf(ctx, tx, t, id)
}

// rebuildMentions makes the mention rows of the skill brought back match its
// text: the draft ones from its cards, where a mention of a skill that was
// deleted meanwhile becomes that skill's last name in backticks (the cards keep
// their ids and get a new revision), and the published ones from its published
// version, which is left as it is.
func (e *Engine) rebuildMentions(ctx context.Context, tx *store.Tx, t skills.TenantID, s *store.Skill) error {
	cards, err := tx.ListCards(ctx, t, s.ID)
	if err != nil {
		return err
	}
	texts := make([]string, 0, 3*len(cards))
	for _, c := range cards {
		heading := ""
		if c.Heading != nil {
			heading = *c.Heading
		}
		texts = append(texts, c.Title, c.Body, heading)
	}
	found, err := skillsOf(ctx, tx, t, texts)
	if err != nil {
		return err
	}
	var targets []skills.SkillID
	for id := range found {
		targets = append(targets, id)
	}
	live, err := tx.LockMentionTargets(ctx, t, targets)
	if err != nil {
		return err
	}
	gone := func(r skillmd.Ref) bool { return !slices.Contains(live, r.ID) }
	fix := func(text string) (string, error) {
		return skillmd.ReplaceRefs(text, func(r skillmd.Ref) string {
			if r.ID == 0 || !gone(r) {
				return text[r.Start:r.Stop]
			}
			return plainName(found[r.ID])
		})
	}
	var changed []store.CardWrite
	for i, c := range cards {
		title, err := fix(c.Title)
		if err != nil {
			return public(err)
		}
		body, err := fix(c.Body)
		if err != nil {
			return public(err)
		}
		var heading *string
		if c.Heading != nil {
			h, err := fix(*c.Heading)
			if err != nil {
				return public(err)
			}
			heading = &h
		}
		if title != c.Title || body != c.Body || (heading != nil && *heading != *c.Heading) {
			c.Title, c.Body, c.Heading, c.Rev = title, body, heading, c.Rev+1
			cards[i] = c
			changed = append(changed, store.CardWrite{Card: c})
		}
	}
	if len(changed) > 0 {
		if _, err := tx.SaveCards(ctx, t, s.ID, changed, nil, nil); err != nil {
			return err
		}
		s.DraftRev++
		s.Changed = true
		if err := tx.UpdateSkillRow(ctx, t, *s); err != nil {
			return err
		}
	}
	return e.relinkSkill(ctx, tx, t, *s)
}

// relinkSkill makes the mention rows of s match its text: the draft ones from
// its cards and the published ones from its published version, with the skills
// that upstream text of an imported skill mentions. No text and no revision
// changes.
func (e *Engine) relinkSkill(ctx context.Context, tx *store.Tx, t skills.TenantID, s store.Skill) error {
	links, err := e.importLinks(ctx, tx, t, s)
	if err != nil {
		return err
	}
	return e.relink(ctx, tx, t, s, links)
}

func (e *Engine) relink(ctx context.Context, tx *store.Tx, t skills.TenantID, s store.Skill, links importLinks) error {
	cards, err := tx.ListCards(ctx, t, s.ID)
	if err != nil {
		return err
	}
	for _, c := range cards {
		heading := ""
		if c.Heading != nil {
			heading = *c.Heading
		}
		ids, err := liveRefs(ctx, tx, t, c.Title, c.Body, heading)
		if err != nil {
			return err
		}
		ids = union(ids, links.in(c.Title+"\n"+c.Body+"\n"+heading)...)
		if err := tx.SetDraftMentions(ctx, t, c.ID, ids); err != nil {
			return err
		}
	}
	if s.PublishedVersion == 0 {
		return nil
	}
	v, err := tx.GetVersion(ctx, t, s.ID, s.PublishedVersion)
	if err != nil {
		return err
	}
	ids, err := liveRefs(ctx, tx, t, v.Body)
	if err != nil {
		return err
	}
	return tx.SetPublishedMentions(ctx, t, s.ID, union(ids, links.in(v.Body)...))
}

// liveRefs returns the live skills that texts in stored form mention, locked
// against deletion.
func liveRefs(ctx context.Context, tx *store.Tx, t skills.TenantID, texts ...string) ([]skills.SkillID, error) {
	var ids []skills.SkillID
	for _, text := range texts {
		refs, err := skillmd.FindRefs(text)
		if err != nil {
			return nil, public(err)
		}
		for _, r := range refs {
			if r.ID != 0 {
				ids = union(ids, r.ID)
			}
		}
	}
	return tx.LockMentionTargets(ctx, t, ids)
}
