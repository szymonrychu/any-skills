package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// Version is a published version row; Body is the compiled text after the
// header in stored form. Source is nil for a skill that was not imported.
type Version struct {
	Skill          skills.SkillID
	Version        int
	Name           string
	Category       string
	Description    string
	Trigger        string
	Header         string
	Body           string
	ManualOnly     bool
	Note           string
	Override       bool
	Source         *SkillSource
	SourceModified bool
	Artifact       string // reference of the exported image, empty until exported
	Actor          string
	ActorName      string
	Agent          string
	At             time.Time
}

const versionSelect = `SELECT v.skill_id, v.version, v.name, v.category, v.description, v.trigger_line, v.header, v.body, v.manual_only, v.note, v.override,
	v.source_repo, v.source_path, v.source_version, v.source_sha, v.source_digest, v.source_modified, COALESCE(v.artifact, ''), v.actor, v.actor_name, v.agent, v.created_at
	FROM skill_versions v JOIN skills s ON s.tenant_id = v.tenant_id AND s.id = v.skill_id AND s.deleted_at IS NULL WHERE v.tenant_id = ?`

func scanVersion(r scanner) (Version, error) {
	var v Version
	var repo, path, ver, sha, digest sql.NullString
	err := r.Scan(&v.Skill, &v.Version, &v.Name, &v.Category, &v.Description, &v.Trigger, &v.Header, &v.Body, &v.ManualOnly, &v.Note, &v.Override,
		&repo, &path, &ver, &sha, &digest, &v.SourceModified, &v.Artifact, &v.Actor, &v.ActorName, &v.Agent, ts{&v.At})
	if repo.Valid {
		v.Source = &SkillSource{repo.String, path.String, ver.String, sha.String, digest.String}
	}
	return v, err
}

// InsertVersion stores a version of a live skill with its files (already in
// blobs). A version number that exists, which is what a second writer of the
// same number runs into, is skills.ErrConflict.
func (tx *Tx) InsertVersion(ctx context.Context, t skills.TenantID, v Version, files []FileRef) error {
	args := append([]any{v.Skill, v.Version, v.Name, v.Category, v.Description, v.Trigger, v.Header, v.Body, tx.flag(v.ManualOnly), v.Note, tx.flag(v.Override)},
		sourceArgs(v.Source)...)
	args = append(args, tx.flag(v.SourceModified), v.Actor, v.ActorName, v.Agent, t, v.Skill)
	n, err := tx.exec(ctx, `INSERT INTO skill_versions (tenant_id, skill_id, version, name, category, description, trigger_line, header, body, manual_only, note, override,
		source_repo, source_path, source_version, source_sha, source_digest, source_modified, actor, actor_name, agent)
		SELECT s.tenant_id, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ? FROM skills s WHERE s.tenant_id = ? AND s.id = ? AND s.deleted_at IS NULL`, args...)
	if err != nil {
		return conflict(err, "version "+itoa(v.Version)+" exists")
	}
	if n == 0 {
		return skills.NotFound("skill")
	}
	for _, f := range files {
		if _, err := tx.exec(ctx, `INSERT INTO version_files (tenant_id, skill_id, version, path, sha256, executable) VALUES (?, ?, ?, ?, ?, ?)`,
			t, v.Skill, v.Version, f.Path, f.SHA256, tx.flag(f.Executable)); err != nil {
			if isForeignKey(err) {
				return skills.NotFound("blob")
			}
			return conflict(err, "file "+f.Path+" twice")
		}
	}
	return nil
}

// GetVersion returns the version of a live skill, else skills.ErrNotFound.
func (tx *Tx) GetVersion(ctx context.Context, t skills.TenantID, skill skills.SkillID, version int) (Version, error) {
	v, err := scanVersion(tx.row(ctx, versionSelect+` AND v.skill_id = ? AND v.version = ?`, t, skill, version))
	return v, notFound(err, skills.NotFound("version %d", version))
}

// ListVersions returns the versions of a live skill, newest first.
func (tx *Tx) ListVersions(ctx context.Context, t skills.TenantID, skill skills.SkillID) ([]Version, error) {
	return collect(ctx, tx, scanVersion, versionSelect+` AND v.skill_id = ? ORDER BY v.version DESC`, t, skill)
}

// VersionFiles returns the files of a version by path.
func (tx *Tx) VersionFiles(ctx context.Context, t skills.TenantID, skill skills.SkillID, version int) ([]FileRef, error) {
	return collect(ctx, tx, scanFile, `SELECT f.path, f.sha256, b.size, f.executable FROM version_files f
		JOIN blobs b ON b.tenant_id = f.tenant_id AND b.sha256 = f.sha256
		JOIN skills s ON s.tenant_id = f.tenant_id AND s.id = f.skill_id AND s.deleted_at IS NULL
		WHERE f.tenant_id = ? AND f.skill_id = ? AND f.version = ? ORDER BY f.path`, t, skill, version)
}

// VersionRef names a published version across tenants.
type VersionRef struct {
	Tenant   skills.TenantID
	Skill    string
	Version  int
	Category string // the skill's current category
}

// UnexportedVersions returns the current published version of every live skill
// of every tenant that has no artifact yet.
func (tx *Tx) UnexportedVersions(ctx context.Context) ([]VersionRef, error) {
	return collect(ctx, tx, func(r scanner) (v VersionRef, err error) {
		return v, r.Scan(&v.Tenant, &v.Skill, &v.Version, &v.Category)
	}, `SELECT s.tenant_id, s.name, v.version, COALESCE(c.name, '') FROM skills s
		JOIN skill_versions v ON v.tenant_id = s.tenant_id AND v.skill_id = s.id AND v.version = s.published_version
		LEFT JOIN categories c ON c.tenant_id = s.tenant_id AND c.id = s.category_id
		WHERE s.deleted_at IS NULL AND v.artifact IS NULL ORDER BY s.tenant_id, s.name`)
}

// ClearCategoryArtifacts clears the artifact of the current version of every
// live skill in category and of the skill skill, so the exporter bundles both
// categories again. Call it after a skill leaves category.
func (tx *Tx) ClearCategoryArtifacts(ctx context.Context, t skills.TenantID, category int64, skill skills.SkillID) error {
	_, err := tx.exec(ctx, `UPDATE skill_versions SET artifact = NULL WHERE tenant_id = ? AND artifact IS NOT NULL AND EXISTS (
		SELECT 1 FROM skills s WHERE s.tenant_id = skill_versions.tenant_id AND s.id = skill_versions.skill_id
		AND s.published_version = skill_versions.version AND s.deleted_at IS NULL AND (s.category_id = ? OR s.id = ?))`, t, category, skill)
	return err
}

// SetArtifact records the exported image of a version of a live skill, else skills.ErrNotFound.
func (tx *Tx) SetArtifact(ctx context.Context, t skills.TenantID, skill skills.SkillID, version int, ref string) error {
	n, err := tx.exec(ctx, `UPDATE skill_versions SET artifact = ? WHERE tenant_id = ? AND skill_id = ? AND version = ?`, ref, t, skill, version)
	if err == nil && n == 0 {
		return skills.NotFound("version %d", version)
	}
	return err
}
