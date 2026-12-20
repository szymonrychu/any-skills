package engine

import (
	"context"
	"slices"
	"strings"

	"github.com/szymonrychu/any-skills/internal/skillmd"
	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

// versionOfSkill returns the published version asked for: 0 is the current one.
// A skill without a published version is an unknown skill to the caller.
func versionOfSkill(ctx context.Context, tx *store.Tx, t skills.TenantID, name string, version int) (store.Skill, store.Version, error) {
	if version < 0 {
		return store.Skill{}, store.Version{}, invalidf("the version cannot be negative")
	}
	s, err := skillNamed(ctx, tx, t, name, true)
	if err != nil {
		return s, store.Version{}, err
	}
	if version == 0 {
		version = s.PublishedVersion
	}
	v, err := tx.GetVersion(ctx, t, s.ID, version)
	return s, v, err
}

// readText is SKILL.md of version v as a reader gets it: the header under the
// skill's current name and the text with every mention as a name in backticks.
func (e *Engine) readText(ctx context.Context, tx *store.Tx, t skills.TenantID, s store.Skill, v store.Version) (string, error) {
	h, err := skillmd.ReadHeader(v.Header)
	if err != nil {
		return "", public(err)
	}
	body, err := e.toPlain(ctx, tx, t, v.Body)
	if err != nil {
		return "", err
	}
	return h.WithName(s.Name) + body[0], nil
}

// GetSkill implements skills.Service. Version 0 is the published one.
func (e *Engine) GetSkill(ctx context.Context, p skills.Principal, name string, version int) (out skills.SkillDoc, err error) {
	err = e.read(ctx, p, skills.RoleRead, func(tx *store.Tx) error {
		t := p.TenantID
		s, v, err := versionOfSkill(ctx, tx, t, name, version)
		if err != nil {
			return err
		}
		text, err := e.readText(ctx, tx, t, s, v)
		if err != nil {
			return err
		}
		files, err := tx.VersionFiles(ctx, t, s.ID, v.Version)
		if err != nil {
			return err
		}
		found, err := skillsOf(ctx, tx, t, []string{v.Body})
		if err != nil {
			return err
		}
		refs, err := skillmd.FindRefs(v.Body)
		if err != nil {
			return public(err)
		}
		mentions := []string{}
		for _, r := range refs {
			if m, ok := found[r.ID]; ok && m.Name != "" && m.DeletedAt.IsZero() && !slices.Contains(mentions, m.Name) {
				mentions = append(mentions, m.Name)
			}
		}
		sum := skills.SkillSummary{Name: s.Name, Description: v.Description, Trigger: v.Trigger, Category: s.Category, Version: v.Version,
			Changed: s.Changed && v.Version == s.PublishedVersion, ManualOnly: v.ManualOnly, PublishedAt: v.At, PublishedBy: byOf(v.Actor, v.ActorName, v.Agent), Artifact: v.Artifact}
		if v.Artifact != "" {
			sum.ArtifactPath = s.Name
		}
		if vs := versionOf(s.Name, v); vs.Source != nil {
			sum.Source = vs.Source
		}
		out = skills.SkillDoc{SkillSummary: sum, Markdown: text, Files: fileInfos(files), Mentions: mentions, Note: v.Note}
		return nil
	})
	return out, err
}

// GetFile implements skills.Service: a file of a published version; SKILL.md is
// the same text GetSkill gives. Mentions inside files stay as written.
func (e *Engine) GetFile(ctx context.Context, p skills.Principal, name, path string, version int) (out skills.File, err error) {
	err = e.read(ctx, p, skills.RoleRead, func(tx *store.Tx) error {
		t := p.TenantID
		s, v, err := versionOfSkill(ctx, tx, t, name, version)
		if err != nil {
			return err
		}
		if strings.EqualFold(path, skillFile) {
			text, err := e.readText(ctx, tx, t, s, v)
			out = textFile(text)
			return err
		}
		files, err := tx.VersionFiles(ctx, t, s.ID, v.Version)
		if err != nil {
			return err
		}
		for _, f := range files {
			if f.Path == path {
				content, err := tx.GetBlob(ctx, t, f.SHA256)
				if err != nil {
					return err
				}
				out = skills.File{FileInfo: fileInfos([]store.FileRef{f})[0], Content: content}
				return nil
			}
		}
		return skills.NotFound("file %s", path)
	})
	return out, err
}

// Versions implements skills.Service, newest first.
func (e *Engine) Versions(ctx context.Context, p skills.Principal, name string) (out []skills.Version, err error) {
	err = e.read(ctx, p, skills.RoleRead, func(tx *store.Tx) error {
		t := p.TenantID
		writer := e.access(t).Allows(p, skills.RoleWrite)
		s, err := skillNamed(ctx, tx, t, name, !writer)
		if err != nil {
			return err
		}
		list, err := tx.ListVersions(ctx, t, s.ID)
		if err != nil {
			return err
		}
		out = make([]skills.Version, len(list))
		for i, v := range list {
			out[i] = versionOf(s.Name, v)
		}
		return nil
	})
	return out, err
}

// Restore implements skills.Service: the text, files and source of a version come
// back as the draft. The published version stays. A mention of a skill deleted
// since becomes its plain last name.
func (e *Engine) Restore(ctx context.Context, p skills.Principal, name string, version, draftRev int) (out skills.Draft, err error) {
	err = e.write(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		if err := checkRevision(draftRev); err != nil {
			return err
		}
		if version < 1 {
			return invalidf("give the version to restore (versions start at 1)")
		}
		t := p.TenantID
		s, err := e.editableSkill(ctx, tx, t, name)
		if err != nil {
			return err
		}
		if s.DraftRev != draftRev {
			return e.draftStale(ctx, tx, t, s, draftRev)
		}
		v, err := tx.GetVersion(ctx, t, s.ID, version)
		if err != nil {
			return err
		}
		vfiles, err := tx.VersionFiles(ctx, t, s.ID, version)
		if err != nil {
			return err
		}
		h, err := skillmd.ReadHeader(v.Header)
		if err != nil {
			return public(err)
		}
		body, err := e.toEditing(ctx, tx, t, v.Body)
		if err != nil {
			return err
		}
		fields := s.Description != v.Description || s.Trigger != v.Trigger
		s.Description, s.Trigger = v.Description, v.Trigger
		note := map[string]any{"name": s.Name, "version": version}
		if v.Category != s.Category {
			switch cat, err := tx.CategoryByName(ctx, t, v.Category); {
			case err == nil:
				s.CategoryID, s.Category, fields = cat.ID, cat.Name, true
				note["category"] = cat.Name
			case errorsIsNotFound(err):
				note["category_left"] = s.Category // the category of the version is gone
			default:
				return err
			}
		}
		if err := e.fillDraft(ctx, tx, t, &s, h.WithName(s.Name)+body[0]); err != nil {
			return err
		}
		have, err := tx.ListDraftFiles(ctx, t, s.ID)
		if err != nil {
			return err
		}
		var old []string
		for _, f := range have {
			if err := tx.DeleteDraftFile(ctx, t, s.ID, f.Path); err != nil {
				return err
			}
			old = append(old, f.SHA256)
		}
		for _, f := range vfiles {
			if err := tx.SetDraftFile(ctx, t, s.ID, f); err != nil {
				return err
			}
		}
		s.Source = nil
		if v.Source != nil {
			src := *v.Source
			other, err := tx.SkillBySource(ctx, t, src.Repo, src.Path)
			if err != nil && !errorsIsNotFound(err) {
				return err
			}
			if errorsIsNotFound(err) || other.ID == s.ID {
				s.Source = &src
			} else {
				note["source_dropped"] = src.Repo + " " + src.Path // another skill holds it now
			}
		}
		if fields {
			s.Rev++
		}
		s.DraftRev++
		s.Changed = true
		if err := tx.UpdateSkillRow(ctx, t, s); err != nil {
			return err
		}
		if err := dropBlobs(ctx, tx, t, old...); err != nil {
			return err
		}
		note["rev"], note["draft_rev"] = s.Rev, s.DraftRev
		if err := e.event(ctx, tx, p, &s.ID, "restored", note); err != nil {
			return err
		}
		out, err = e.draftOf(ctx, tx, t, s.ID)
		return err
	})
	return out, err
}

// VersionRef names a published version of a tenant's skill.
type VersionRef = store.VersionRef

// UnexportedVersions lists the current published version of every live skill of
// every tenant that has no artifact yet. It is for the exporter, not a caller.
func (e *Engine) UnexportedVersions(ctx context.Context) (out []VersionRef, err error) {
	err = e.st.Read(ctx, func(tx *store.Tx) (err error) {
		out, err = tx.UnexportedVersions(ctx)
		return err
	})
	return out, err
}

// SetArtifact records the reference of the exported image of a version. It is
// for the exporter, not a caller.
func (e *Engine) SetArtifact(ctx context.Context, t skills.TenantID, skill string, version int, ref string) error {
	return e.st.Tx(ctx, func(tx *store.Tx) error {
		s, err := skillNamed(ctx, tx, t, skill, true)
		if err != nil {
			return err
		}
		return tx.SetArtifact(ctx, t, s.ID, version, ref)
	})
}
