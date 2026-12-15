package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// FileRef is a supporting file of a draft or of a version: its place and the
// blob it holds.
type FileRef struct {
	Path       string
	SHA256     string
	Size       int64
	Executable bool
}

// PutBlob stores the content once per tenant and returns its SHA-256 (hex) and
// size.
func (tx *Tx) PutBlob(ctx context.Context, t skills.TenantID, content []byte) (string, int64, error) {
	sum := sha256.Sum256(content)
	sha := hex.EncodeToString(sum[:])
	if content == nil {
		content = []byte{}
	}
	_, err := tx.exec(ctx, `INSERT INTO blobs (tenant_id, sha256, size, content) VALUES (?, ?, ?, ?) ON CONFLICT (tenant_id, sha256) DO NOTHING`,
		t, sha, int64(len(content)), content)
	return sha, int64(len(content)), err
}

// GetBlob returns the content, else skills.ErrNotFound.
func (tx *Tx) GetBlob(ctx context.Context, t skills.TenantID, sha string) ([]byte, error) {
	var b []byte
	err := tx.row(ctx, `SELECT content FROM blobs WHERE tenant_id = ? AND sha256 = ?`, t, sha).Scan(&b)
	return b, notFound(err, skills.NotFound("blob %s", sha))
}

// SetDraftFile puts the blob (already stored by PutBlob) at path in the draft of
// a live skill, replacing the file there.
func (tx *Tx) SetDraftFile(ctx context.Context, t skills.TenantID, skill skills.SkillID, f FileRef) error {
	n, err := tx.exec(ctx, `INSERT INTO draft_files (tenant_id, skill_id, path, sha256, executable)
		SELECT s.tenant_id, s.id, ?, ?, ? FROM skills s WHERE s.tenant_id = ? AND s.id = ? AND s.deleted_at IS NULL
		ON CONFLICT (tenant_id, skill_id, path) DO UPDATE SET sha256 = excluded.sha256, executable = excluded.executable`,
		f.Path, f.SHA256, tx.flag(f.Executable), t, skill)
	if isForeignKey(err) {
		return skills.NotFound("blob")
	}
	if err == nil && n == 0 {
		return skills.NotFound("skill")
	}
	return err
}

// DeleteDraftFile removes the file of a live skill's draft, else skills.ErrNotFound.
func (tx *Tx) DeleteDraftFile(ctx context.Context, t skills.TenantID, skill skills.SkillID, path string) error {
	n, err := tx.exec(ctx, `DELETE FROM draft_files WHERE tenant_id = ? AND skill_id = ? AND path = ?
		AND EXISTS (SELECT 1 FROM skills s WHERE s.tenant_id = draft_files.tenant_id AND s.id = draft_files.skill_id AND s.deleted_at IS NULL)`, t, skill, path)
	if err == nil && n == 0 {
		return skills.NotFound("file %s", path)
	}
	return err
}

func scanFile(r scanner) (FileRef, error) {
	var f FileRef
	return f, r.Scan(&f.Path, &f.SHA256, &f.Size, &f.Executable)
}

// ListDraftFiles returns the files of a live skill's draft by path.
func (tx *Tx) ListDraftFiles(ctx context.Context, t skills.TenantID, skill skills.SkillID) ([]FileRef, error) {
	return collect(ctx, tx, scanFile, `SELECT f.path, f.sha256, b.size, f.executable FROM draft_files f
		JOIN blobs b ON b.tenant_id = f.tenant_id AND b.sha256 = f.sha256
		JOIN skills s ON s.tenant_id = f.tenant_id AND s.id = f.skill_id AND s.deleted_at IS NULL
		WHERE f.tenant_id = ? AND f.skill_id = ? ORDER BY f.path`, t, skill)
}

// DropUnusedBlobs removes the blobs no draft file (of a live or a deleted
// skill) and no version file uses, and returns how many.
func (tx *Tx) DropUnusedBlobs(ctx context.Context, t skills.TenantID) (int64, error) {
	return tx.exec(ctx, `DELETE FROM blobs WHERE tenant_id = ?
		AND NOT EXISTS (SELECT 1 FROM draft_files f WHERE f.tenant_id = blobs.tenant_id AND f.sha256 = blobs.sha256)
		AND NOT EXISTS (SELECT 1 FROM version_files f WHERE f.tenant_id = blobs.tenant_id AND f.sha256 = blobs.sha256)`, t)
}

// LockBlob takes a share lock on the blob row (Postgres) so that no
// DropBlobIfUnused of another transaction can delete it before this transaction
// ends, and says whether the blob is there. A caller that gets false stores the
// blob again and asks again.
func (tx *Tx) LockBlob(ctx context.Context, t skills.TenantID, sha string) (bool, error) {
	q := `SELECT 1 FROM blobs WHERE tenant_id = ? AND sha256 = ?`
	if tx.pg {
		q += ` FOR SHARE`
	}
	var one int
	err := tx.row(ctx, q, t, sha).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// DropBlobIfUnused removes the blob when no draft file and no version file holds
// it. It waits for the transactions that hold or take the row first (Postgres:
// FOR UPDATE), and looks for users in a later statement, so a file another
// transaction has just stored is seen.
func (tx *Tx) DropBlobIfUnused(ctx context.Context, t skills.TenantID, sha string) error {
	if tx.pg {
		var one int
		err := tx.row(ctx, `SELECT 1 FROM blobs WHERE tenant_id = ? AND sha256 = ? FOR UPDATE`, t, sha).Scan(&one)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
	}
	_, err := tx.exec(ctx, `DELETE FROM blobs WHERE tenant_id = ? AND sha256 = ?
		AND NOT EXISTS (SELECT 1 FROM draft_files f WHERE f.tenant_id = blobs.tenant_id AND f.sha256 = blobs.sha256)
		AND NOT EXISTS (SELECT 1 FROM version_files f WHERE f.tenant_id = blobs.tenant_id AND f.sha256 = blobs.sha256)`, t, sha)
	return err
}
