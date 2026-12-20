package store

import (
	"context"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// PublishedToolNames returns, by skill name, the tools (server/name) the
// published versions of the tenant's live skills name, gone ones included.
func (tx *Tx) PublishedToolNames(ctx context.Context, t skills.TenantID) (map[string][]string, error) {
	type use struct{ skill, tool string }
	uses, err := collect(ctx, tx, func(r scanner) (u use, err error) {
		var server, name string
		if err = r.Scan(&u.skill, &server, &name); err == nil {
			u.tool = server + "/" + name
		}
		return u, err
	}, `SELECT s.name, tl.server, tl.name FROM published_tool_refs r
		JOIN skills s ON s.tenant_id = r.tenant_id AND s.id = r.skill_id AND s.deleted_at IS NULL
		JOIN tools tl ON tl.id = r.tool_id
		WHERE r.tenant_id = ? ORDER BY tl.server, tl.name`, t)
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for _, u := range uses {
		out[u.skill] = append(out[u.skill], u.tool)
	}
	return out, nil
}

// ClearToolArtifacts forgets the exported bundle of every published version
// that names the tool, so the exporter builds it again with the tool's current
// name.
func (tx *Tx) ClearToolArtifacts(ctx context.Context, tool skills.ToolID) error {
	_, err := tx.exec(ctx, `UPDATE skill_versions SET artifact = NULL, artifact_path = NULL WHERE EXISTS (
		SELECT 1 FROM published_tool_refs r JOIN skills s ON s.tenant_id = r.tenant_id AND s.id = r.skill_id
		WHERE r.tool_id = ? AND r.tenant_id = skill_versions.tenant_id AND r.skill_id = skill_versions.skill_id
		AND s.published_version = skill_versions.version)`, tool)
	return err
}
