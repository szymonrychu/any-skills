package engine

import (
	"context"
	"fmt"
	"path"
	"strings"

	"github.com/szymonrychu/any-skills/internal/skillmd"
	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

// importName is a file name as it is shown in a refusal: cut to 64 characters.
func importName(name string) string {
	r := []rune(name)
	if len(r) > 64 {
		return string(r[:64]) + "..."
	}
	return name
}

// ImportOutline implements skills.Service: it replaces the draft text of the
// skill with a SKILL.md read from markdown, as cards, keeping every byte. A
// description in the header becomes the skill's description; a file without a
// header gets one, with the description the skill has. Every card gets a new id
// and revision, so card ids and revisions read before an import are not found
// or stale afterwards. A description in the header that differs from the
// skill's raises the skill's revision, as UpdateSkill does.
func (e *Engine) ImportOutline(ctx context.Context, p skills.Principal, name, fileName, markdown string, draftRev int) (out skills.Draft, err error) {
	err = e.write(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		if ext := strings.ToLower(path.Ext(fileName)); ext != ".md" && ext != ".markdown" {
			return skills.Refused(skills.ErrInvalid, fmt.Sprintf("only markdown files (.md or .markdown) can be imported, not %s", importName(fileName)))
		}
		if err := skills.CheckMarkdown(markdown); err != nil {
			return public(err)
		}
		if err := checkRevision(draftRev); err != nil {
			return err
		}
		t := p.TenantID
		s, err := e.editableSkill(ctx, tx, t, name)
		if err != nil {
			return err
		}
		if s.DraftRev != draftRev {
			return e.draftStale(ctx, tx, t, s, draftRev)
		}
		doc, err := skillmd.Parse(markdown, s.Name)
		if err != nil {
			return public(err)
		}
		h, err := skillmd.ReadHeader(doc.Header)
		if err != nil {
			return public(err)
		}
		descChanged := false
		switch {
		case h.Found && h.Description != "":
			d := h.Description
			if err := (skills.SkillPatch{Rev: 1, Description: &d}).Validate(); err != nil {
				return public(err)
			}
			if d != s.Description {
				s.Description, descChanged = d, true
			}
		case s.Description == "":
			return skills.Refused(skills.ErrInvalid, "the file has no description: add a header with name and description, or give the skill a description first")
		}
		if err := e.fillDraft(ctx, tx, t, &s, markdown); err != nil {
			return err
		}
		s.DraftRev++
		s.Changed = true
		if descChanged {
			s.Rev++
		}
		if err := tx.UpdateSkillRow(ctx, t, s); err != nil {
			return err
		}
		if err := e.event(ctx, tx, p, &s.ID, "outline_imported", map[string]any{"skill": s.Name, "draft_rev": s.DraftRev, "file": importName(fileName), "description_changed": descChanged}); err != nil {
			return err
		}
		out, err = e.draftOf(ctx, tx, t, s.ID)
		return err
	})
	return out, err
}
