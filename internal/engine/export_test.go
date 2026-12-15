package engine

import (
	"context"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

// Test doors for what the later tasks of the plan build (import, outline): they
// write the same rows through the store so the tests of this task can have a
// published skill, a file and a source. The tasks that own those methods replace
// their use.

// Store is the engine's store.
func (e *Engine) Store() *store.Store { return e.st }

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

// PutBlobForTest is putBlob.
func PutBlobForTest(ctx context.Context, tx *store.Tx, t skills.TenantID, content []byte) (string, error) {
	return putBlob(ctx, tx, t, content)
}

// DeleteFileAndDropForTest is DeleteFile.
func (e *Engine) DeleteFileAndDropForTest(ctx context.Context, p skills.Principal, name, path string, rev int) error {
	_, err := e.DeleteFile(ctx, p, name, path, rev)
	return err
}
