package engine

import (
	"context"
	"strings"

	"github.com/szymonrychu/any-skills/internal/skillmd"
	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

// Test doors for what the later tasks of the plan build (publish, files): they
// write the same rows through the store so the tests of this task can have a
// published skill, a file and a source. The tasks that own those methods replace
// their use.

// Store is the engine's store.
func (e *Engine) Store() *store.Store { return e.st }

// PublishForTest stores the draft of name as the published version version.
func (e *Engine) PublishForTest(ctx context.Context, p skills.Principal, name string, version int) error {
	return e.write(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		t := p.TenantID
		s, err := e.lockedSkill(ctx, tx, t, name)
		if err != nil {
			return err
		}
		doc, _, err := e.loadDoc(ctx, tx, t, s)
		if err != nil {
			return err
		}
		text := doc.Compile()
		body := strings.TrimPrefix(text, doc.Header)
		files, err := tx.ListDraftFiles(ctx, t, s.ID)
		if err != nil {
			return err
		}
		v := store.Version{Skill: s.ID, Version: version, Name: s.Name, Category: s.Category, Description: s.Description, Trigger: s.Trigger,
			Header: s.Header, Body: body, ManualOnly: s.ManualOnly, Actor: p.Subject, ActorName: p.Name, Agent: p.Agent}
		if s.Source != nil {
			v.Source = s.Source
		}
		if err := tx.InsertVersion(ctx, t, v, files); err != nil {
			return err
		}
		refs, err := skillmd.FindRefs(body)
		if err != nil {
			return err
		}
		var ids []skills.SkillID
		for _, r := range refs {
			ids = append(ids, r.ID)
		}
		live, err := tx.LockMentionTargets(ctx, t, ids)
		if err != nil {
			return err
		}
		if err := tx.SetPublishedMentions(ctx, t, s.ID, live); err != nil {
			return err
		}
		s.PublishedVersion, s.Changed = version, false
		return tx.UpdateSkillRow(ctx, t, s)
	})
}

// PutFileForTest sets a draft file.
func (e *Engine) PutFileForTest(ctx context.Context, p skills.Principal, name, path string, content []byte) error {
	return e.write(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		s, err := e.lockedSkill(ctx, tx, p.TenantID, name)
		if err != nil {
			return err
		}
		sha, _, err := tx.PutBlob(ctx, p.TenantID, content)
		if err != nil {
			return err
		}
		return tx.SetDraftFile(ctx, p.TenantID, s.ID, store.FileRef{Path: path, SHA256: sha})
	})
}

// FillDraftForTest replaces the draft text of name with markdown, as an import
// of an outline does.
func (e *Engine) FillDraftForTest(ctx context.Context, p skills.Principal, name, markdown string) error {
	return e.write(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		s, err := e.lockedSkill(ctx, tx, p.TenantID, name)
		if err != nil {
			return err
		}
		if err := e.fillDraft(ctx, tx, p.TenantID, &s, markdown); err != nil {
			return err
		}
		s.DraftRev++
		s.Changed = true
		return tx.UpdateSkillRow(ctx, p.TenantID, s)
	})
}

// SetSourceForTest gives name an import source.
func (e *Engine) SetSourceForTest(ctx context.Context, p skills.Principal, name, repo, path string) error {
	return e.write(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		s, err := e.lockedSkill(ctx, tx, p.TenantID, name)
		if err != nil {
			return err
		}
		s.Source = &store.SkillSource{Repo: repo, Path: path, Version: "main", SHA: "0123abc", Digest: "digest-" + name}
		return tx.UpdateSkillRow(ctx, p.TenantID, s)
	})
}

// VersionEditingForTest is the body of a published version in editing form.
func (e *Engine) VersionEditingForTest(ctx context.Context, p skills.Principal, id skills.SkillID, version int) (string, error) {
	var out string
	err := e.read(ctx, p, skills.RoleRead, func(tx *store.Tx) error {
		v, err := tx.GetVersion(ctx, p.TenantID, id, version)
		if err != nil {
			return err
		}
		got, err := e.toEditing(ctx, tx, p.TenantID, v.Body)
		out = got[0]
		return err
	})
	return out, err
}

// ToStoredForTest is toStored for the caller's tenant.
func (e *Engine) ToStoredForTest(ctx context.Context, p skills.Principal, text string) (string, []skills.SkillID, error) {
	var out string
	var ids []skills.SkillID
	err := e.write(ctx, p, skills.RoleWrite, func(tx *store.Tx) (err error) {
		out, ids, err = e.toStored(ctx, tx, p.TenantID, text)
		return err
	})
	return out, ids, err
}
