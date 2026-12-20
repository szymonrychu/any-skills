package store

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// SkillSource is where an imported skill came from; Digest is the hash of the
// imported folder, kept to tell a local edit from an untouched copy.
type SkillSource struct{ Repo, Path, Version, SHA, Digest string }

// Skill is a skill row with its category name and, when published, the facts of
// the published version. DeletedAt is zero for a live skill, PublishedVersion
// and CategoryID are zero when there is none.
type Skill struct {
	ID                    skills.SkillID
	CategoryID            int64
	Category              string
	Name                  string
	Description           string
	Trigger               string
	Header                string
	ManualOnly            bool
	Rev, DraftRev         int
	Changed               bool
	PublishedVersion      int
	CreatedBy             string
	CreatedAt             time.Time
	UpdatedAt             time.Time
	DeletedAt             time.Time
	Source                *SkillSource
	PublishedAt           time.Time
	PublishedActor        string
	PublishedActorName    string
	PublishedAgent        string
	SourceModified        bool
	PublishedArtifact     string
	PublishedArtifactPath string
}

// SkillFilter narrows ListSkills; zero means every live skill.
type SkillFilter struct {
	Category      string // by name
	PublishedOnly bool
}

const skillSelect = `SELECT s.id, COALESCE(s.category_id, 0), COALESCE(c.name, ''), s.name, s.description, s.trigger_line, s.header,
	s.manual_only, s.rev, s.draft_rev, s.changed, COALESCE(s.published_version, 0), s.created_by, s.created_at, s.updated_at, s.deleted_at,
	s.source_repo, s.source_path, s.source_version, s.source_sha, s.source_digest,
	v.created_at, COALESCE(v.actor, ''), COALESCE(v.actor_name, ''), COALESCE(v.agent, ''), COALESCE(v.source_modified, false), COALESCE(v.artifact, ''), COALESCE(v.artifact_path, '')
	FROM skills s
	LEFT JOIN categories c ON c.tenant_id = s.tenant_id AND c.id = s.category_id
	LEFT JOIN skill_versions v ON v.tenant_id = s.tenant_id AND v.skill_id = s.id AND v.version = s.published_version
	WHERE s.tenant_id = ?`

func scanSkill(r scanner) (Skill, error) {
	var s Skill
	var repo, path, ver, sha, digest sql.NullString
	var modified any
	err := r.Scan(&s.ID, &s.CategoryID, &s.Category, &s.Name, &s.Description, &s.Trigger, &s.Header,
		&s.ManualOnly, &s.Rev, &s.DraftRev, &s.Changed, &s.PublishedVersion, &s.CreatedBy, ts{&s.CreatedAt}, ts{&s.UpdatedAt}, nts{&s.DeletedAt},
		&repo, &path, &ver, &sha, &digest,
		nts{&s.PublishedAt}, &s.PublishedActor, &s.PublishedActorName, &s.PublishedAgent, &modified, &s.PublishedArtifact, &s.PublishedArtifactPath)
	if err != nil {
		return s, err
	}
	switch m := modified.(type) {
	case bool:
		s.SourceModified = m
	case int64:
		s.SourceModified = m != 0
	}
	if repo.Valid {
		s.Source = &SkillSource{repo.String, path.String, ver.String, sha.String, digest.String}
	}
	return s, nil
}

// sourceArgs are the five source columns, NULL without a source.
func sourceArgs(src *SkillSource) []any {
	if src == nil {
		return []any{nil, nil, nil, nil, nil}
	}
	return []any{src.Repo, src.Path, src.Version, src.SHA, src.Digest}
}

// InsertSkill adds a live skill (revision 1, draft changed, nothing published)
// and returns it. A taken live name or source is skills.ErrExists.
func (tx *Tx) InsertSkill(ctx context.Context, t skills.TenantID, s Skill) (Skill, error) {
	var id skills.SkillID
	args := append([]any{t, nullInt(s.CategoryID), s.Name, s.Description, s.Trigger, s.Header, tx.flag(s.ManualOnly), s.CreatedBy}, sourceArgs(s.Source)...)
	err := tx.row(ctx, `INSERT INTO skills (tenant_id, category_id, name, description, trigger_line, header, manual_only, created_by,
		source_repo, source_path, source_version, source_sha, source_digest) VALUES (`+marks(13)+`) RETURNING id`, args...).Scan(&id)
	if isUnique(err) {
		return Skill{}, skills.Exists("skill %s", s.Name)
	}
	if isForeignKey(err) {
		return Skill{}, skills.NotFound("category")
	}
	if err != nil {
		return Skill{}, err
	}
	return tx.AnySkillByID(ctx, t, id)
}

// SkillByName returns the live skill, else skills.ErrNotFound.
func (tx *Tx) SkillByName(ctx context.Context, t skills.TenantID, name string) (Skill, error) {
	s, err := scanSkill(tx.row(ctx, skillSelect+` AND s.deleted_at IS NULL AND s.name = ?`, t, name))
	return s, notFound(err, skills.NotFound("skill %s", name))
}

// SkillByID returns the live skill, else skills.ErrNotFound.
func (tx *Tx) SkillByID(ctx context.Context, t skills.TenantID, id skills.SkillID) (Skill, error) {
	s, err := scanSkill(tx.row(ctx, skillSelect+` AND s.deleted_at IS NULL AND s.id = ?`, t, id))
	return s, notFound(err, skills.NotFound("skill"))
}

// AnySkillByID returns the skill live or deleted, else skills.ErrNotFound.
func (tx *Tx) AnySkillByID(ctx context.Context, t skills.TenantID, id skills.SkillID) (Skill, error) {
	s, err := scanSkill(tx.row(ctx, skillSelect+` AND s.id = ?`, t, id))
	return s, notFound(err, skills.NotFound("skill"))
}

// SkillBySource returns the live skill imported from repo and path, else
// skills.ErrNotFound.
func (tx *Tx) SkillBySource(ctx context.Context, t skills.TenantID, repo, path string) (Skill, error) {
	s, err := scanSkill(tx.row(ctx, skillSelect+` AND s.deleted_at IS NULL AND s.source_repo = ? AND s.source_path = ?`, t, repo, path))
	return s, notFound(err, skills.NotFound("skill from %s %s", repo, path))
}

// SkillsBySourceRepo returns the live skills imported from repo, by name.
func (tx *Tx) SkillsBySourceRepo(ctx context.Context, t skills.TenantID, repo string) ([]Skill, error) {
	return collect(ctx, tx, scanSkill, skillSelect+` AND s.deleted_at IS NULL AND s.source_repo = ? ORDER BY s.name`, t, repo)
}

// ImportedRepos returns the repositories that live skills were imported from.
func (tx *Tx) ImportedRepos(ctx context.Context, t skills.TenantID) ([]string, error) {
	return collect(ctx, tx, func(r scanner) (repo string, err error) {
		return repo, r.Scan(&repo)
	}, `SELECT DISTINCT source_repo FROM skills WHERE tenant_id = ? AND deleted_at IS NULL AND source_repo IS NOT NULL ORDER BY source_repo`, t)
}

// ListSkills returns the live skills by category, then name.
func (tx *Tx) ListSkills(ctx context.Context, t skills.TenantID, f SkillFilter) ([]Skill, error) {
	q, args := skillSelect+` AND s.deleted_at IS NULL`, []any{t}
	if f.Category != "" {
		q, args = q+` AND c.name = ?`, append(args, f.Category)
	}
	if f.PublishedOnly {
		q += ` AND s.published_version IS NOT NULL`
	}
	return collect(ctx, tx, scanSkill, q+` ORDER BY COALESCE(c.name, ''), s.name`, args...)
}

// SearchSkills returns the live skills whose name or whose published
// description, trigger line or text contains query, without regard to case.
// Drafts are never searched; publishedOnly leaves out skills with no published
// version (a reader sees only those).
func (tx *Tx) SearchSkills(ctx context.Context, t skills.TenantID, query string, limit int, publishedOnly bool) ([]Skill, error) {
	like := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.ToLower(query)) + "%"
	q := skillSelect + ` AND s.deleted_at IS NULL AND (lower(s.name) LIKE ? ESCAPE '\' OR lower(v.description) LIKE ? ESCAPE '\'
		OR lower(v.trigger_line) LIKE ? ESCAPE '\' OR lower(v.body) LIKE ? ESCAPE '\')`
	args := []any{t, like, like, like, like}
	if publishedOnly {
		q += ` AND s.published_version IS NOT NULL`
	}
	q += ` ORDER BY s.name`
	if limit > 0 {
		q, args = q+` LIMIT ?`, append(args, limit)
	}
	return collect(ctx, tx, scanSkill, q, args...)
}

// UpdateSkillRow stores every mutable column of the live skill s (matched by
// ID). The caller holds LockSkill and has checked the revisions.
func (tx *Tx) UpdateSkillRow(ctx context.Context, t skills.TenantID, s Skill) error {
	args := []any{nullInt(s.CategoryID), s.Name, s.Description, s.Trigger, s.Header, tx.flag(s.ManualOnly), s.Rev, s.DraftRev, tx.flag(s.Changed), nullInt(int64(s.PublishedVersion))}
	args = append(append(args, sourceArgs(s.Source)...), t, s.ID)
	n, err := tx.exec(ctx, `UPDATE skills SET category_id = ?, name = ?, description = ?, trigger_line = ?, header = ?, manual_only = ?,
		rev = ?, draft_rev = ?, changed = ?, published_version = ?, source_repo = ?, source_path = ?, source_version = ?, source_sha = ?, source_digest = ?,
		updated_at = {now} WHERE tenant_id = ? AND id = ? AND deleted_at IS NULL`, args...)
	if isUnique(err) {
		return skills.Exists("skill %s", s.Name)
	}
	if isForeignKey(err) {
		return skills.NotFound("category")
	}
	if err == nil && n == 0 {
		return skills.NotFound("skill")
	}
	return err
}

// LockSkill locks the live skill against other writers of it (FOR NO KEY
// UPDATE; mention checks of other skills still pass) and returns it as it is
// now. SQLite has one writer.
func (tx *Tx) LockSkill(ctx context.Context, t skills.TenantID, id skills.SkillID) (Skill, error) {
	return tx.lock(ctx, t, id, "FOR NO KEY UPDATE")
}

// LockForDelete locks the live skill so that no mention of it can be written
// until this transaction ends (FOR UPDATE) and returns it as it is now.
func (tx *Tx) LockForDelete(ctx context.Context, t skills.TenantID, id skills.SkillID) (Skill, error) {
	return tx.lock(ctx, t, id, "FOR UPDATE")
}

func (tx *Tx) lock(ctx context.Context, t skills.TenantID, id skills.SkillID, mode string) (Skill, error) {
	if tx.pg {
		// Lock the row alone: FOR UPDATE cannot name the outer-joined tables.
		var got skills.SkillID
		err := tx.row(ctx, `SELECT id FROM skills WHERE tenant_id = ? AND id = ? AND deleted_at IS NULL `+mode, t, id).Scan(&got)
		if err != nil {
			return Skill{}, notFound(err, skills.NotFound("skill"))
		}
	}
	return tx.SkillByID(ctx, t, id)
}

// LockMentionTargets locks the live skills among ids against deletion (FOR KEY
// SHARE, in id order) and returns their ids; the caller treats the others as
// unknown skills. A deleted skill is not live, so a delete that committed first
// is seen here.
func (tx *Tx) LockMentionTargets(ctx context.Context, t skills.TenantID, ids []skills.SkillID) ([]skills.SkillID, error) {
	var out []skills.SkillID
	for _, chunk := range chunksSorted(ids) {
		args := []any{t}
		for _, id := range chunk {
			args = append(args, id)
		}
		q := `SELECT id FROM skills WHERE tenant_id = ? AND deleted_at IS NULL AND id IN (` + marks(len(chunk)) + `) ORDER BY id`
		if tx.pg {
			q += ` FOR KEY SHARE`
		}
		got, err := collect(ctx, tx, func(r scanner) (skills.SkillID, error) {
			var id skills.SkillID
			return id, r.Scan(&id)
		}, q, args...)
		if err != nil {
			return nil, err
		}
		out = append(out, got...)
	}
	return out, nil
}

// SoftDeleteSkill hides the live skill: deleted_at is set, category_id cleared
// and every mention row of the skill, from it and to it, removed. Cards, draft
// files, blobs and versions stay. A missing skill is skills.ErrNotFound.
func (tx *Tx) SoftDeleteSkill(ctx context.Context, t skills.TenantID, id skills.SkillID) error {
	n, err := tx.exec(ctx, `UPDATE skills SET deleted_at = {now}, updated_at = {now}, category_id = NULL
		WHERE tenant_id = ? AND id = ? AND deleted_at IS NULL`, t, id)
	if err != nil {
		return err
	}
	if n == 0 {
		return skills.NotFound("skill")
	}
	for _, q := range []string{
		`DELETE FROM draft_mentions WHERE tenant_id = ? AND (skill_id = ? OR target_id = ?)`,
		`DELETE FROM published_mentions WHERE tenant_id = ? AND (skill_id = ? OR target_id = ?)`,
	} {
		if _, err := tx.exec(ctx, q, t, id, id); err != nil {
			return err
		}
	}
	return nil
}

// UndeleteSkill makes the deleted skill live again under name and category
// (which must exist), revision plus one. A taken live name or source is
// skills.ErrExists; a live or missing skill is skills.ErrNotFound.
func (tx *Tx) UndeleteSkill(ctx context.Context, t skills.TenantID, id skills.SkillID, name string, categoryID int64) error {
	n, err := tx.exec(ctx, `UPDATE skills SET deleted_at = NULL, name = ?, category_id = ?, rev = rev + 1, updated_at = {now}
		WHERE tenant_id = ? AND id = ? AND deleted_at IS NOT NULL`, name, categoryID, t, id)
	if isUnique(err) {
		return skills.Exists("skill %s", name)
	}
	if isForeignKey(err) {
		return skills.NotFound("category")
	}
	if err == nil && n == 0 {
		return skills.NotFound("deleted skill")
	}
	return err
}

// ListDeletedSkills returns the deleted skills, newest first. Name and Category
// are those of the latest skill_deleted event (the row's own name without one),
// By and Agent its actor.
func (tx *Tx) ListDeletedSkills(ctx context.Context, t skills.TenantID) ([]skills.DeletedSkill, error) {
	return collect(ctx, tx, func(r scanner) (skills.DeletedSkill, error) {
		var d skills.DeletedSkill
		var actor, actorName, agent, data sql.NullString
		err := r.Scan(&d.ID, &d.Name, &d.Version, ts{&d.DeletedAt}, &actor, &actorName, &agent, &data)
		if err != nil {
			return d, err
		}
		d.By, d.Agent = actorName.String, agent.String
		if d.By == "" {
			d.By = actor.String
		}
		if data.Valid {
			var ev struct{ Name, Category string }
			if jsonUnmarshal(data.String, &ev) == nil {
				if ev.Name != "" {
					d.Name = ev.Name
				}
				d.Category = ev.Category
			}
		}
		return d, nil
	}, `SELECT s.id, s.name, COALESCE(s.published_version, 0), s.deleted_at, e.actor, e.actor_name, e.agent, e.data
		FROM skills s LEFT JOIN events e ON e.tenant_id = s.tenant_id AND e.skill_id = s.id AND e.action = 'skill_deleted'
			AND e.seq = (SELECT max(x.seq) FROM events x WHERE x.tenant_id = s.tenant_id AND x.skill_id = s.id AND x.action = 'skill_deleted')
		WHERE s.tenant_id = ? AND s.deleted_at IS NOT NULL ORDER BY s.deleted_at DESC, s.id DESC`, t)
}

// NamesOf returns the current name of every skill in ids, deleted ones too (a
// deleted skill keeps its last name); unknown ids are left out.
func (tx *Tx) NamesOf(ctx context.Context, t skills.TenantID, ids []skills.SkillID) (map[skills.SkillID]string, error) {
	out := map[skills.SkillID]string{}
	for _, chunk := range chunksSorted(ids) {
		args := []any{t}
		for _, id := range chunk {
			args = append(args, id)
		}
		type pair struct {
			id   skills.SkillID
			name string
		}
		got, err := collect(ctx, tx, func(r scanner) (p pair, err error) { return p, r.Scan(&p.id, &p.name) },
			`SELECT id, name FROM skills WHERE tenant_id = ? AND id IN (`+marks(len(chunk))+`)`, args...)
		if err != nil {
			return nil, err
		}
		for _, p := range got {
			out[p.id] = p.name
		}
	}
	return out, nil
}
