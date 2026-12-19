package engine

import (
	"context"
	"time"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

// Test doors: they reach what a call cannot.

// Store is the engine's store.
func (e *Engine) Store() *store.Store { return e.st }

// Apply sets options after the engine was made, so a test can give the engine
// the fake GitHub of its own fixture.
func (e *Engine) Apply(opts ...Option) {
	for _, o := range opts {
		o(e)
	}
}

// SetBudgetForTest sets what one scan or import may take in all.
func (e *Engine) SetBudgetForTest(d time.Duration) { e.budget = d }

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

// EditImportedForTest writes markdown (editing form) into the draft of a skill,
// whatever its source, as an edit made before imported skills were read-only.
func (e *Engine) EditImportedForTest(ctx context.Context, p skills.Principal, name, markdown string) error {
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

// ClearDescriptionForTest empties the description of a skill, which no call can
// do, so that the refusal of an import without one can be tested.
func (e *Engine) ClearDescriptionForTest(ctx context.Context, p skills.Principal, name string) error {
	return e.write(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		s, err := e.lockedSkill(ctx, tx, p.TenantID, name)
		if err != nil {
			return err
		}
		s.Description = ""
		return tx.UpdateSkillRow(ctx, p.TenantID, s)
	})
}
