package store

import (
	"context"
	"time"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// Tool is a row of tools; GoneAt is zero for a live tool.
type Tool struct {
	ID          skills.ToolID
	Server      string
	Name        string
	Description string
	GoneAt      time.Time
	UsedBy      []string
}

// ListTools returns the tools of server ("" for every server), live and gone,
// by server and name, each with the names of the skills of tenant whose
// draft or published version names it. Gone tools come after the live one of their name.
func (tx *Tx) ListTools(ctx context.Context, t skills.TenantID, server string) ([]Tool, error) {
	q := `SELECT id, server, name, description, gone_at FROM tools`
	var args []any
	if server != "" {
		q += ` WHERE server = ?`
		args = append(args, server)
	}
	list, err := collect(ctx, tx, func(r scanner) (v Tool, err error) {
		return v, r.Scan(&v.ID, &v.Server, &v.Name, &v.Description, nts{&v.GoneAt})
	}, q+` ORDER BY server, name, id`, args...)
	if err != nil {
		return nil, err
	}
	type use struct {
		tool skills.ToolID
		name string
	}
	uses, err := collect(ctx, tx, func(r scanner) (u use, err error) { return u, r.Scan(&u.tool, &u.name) },
		`SELECT r.tool_id, s.name FROM (
			SELECT tenant_id, skill_id, tool_id FROM published_tool_refs
			UNION SELECT tenant_id, skill_id, tool_id FROM draft_tool_refs) r
		JOIN skills s ON s.tenant_id = r.tenant_id AND s.id = r.skill_id AND s.deleted_at IS NULL
		WHERE r.tenant_id = ? ORDER BY s.name`, t)
	if err != nil {
		return nil, err
	}
	by := map[skills.ToolID][]string{}
	for _, u := range uses {
		by[u.tool] = append(by[u.tool], u.name)
	}
	for i := range list {
		list[i].UsedBy = by[list[i].ID]
	}
	return list, nil
}

// InsertTool adds a live tool; a live tool of that name on the server is
// skills.ErrConflict.
func (tx *Tx) InsertTool(ctx context.Context, server, name, description string) (id skills.ToolID, err error) {
	err = tx.row(ctx, `INSERT INTO tools (server, name, description) VALUES (?, ?, ?) RETURNING id`, server, name, description).Scan(&id)
	return id, conflict(err, "tool "+server+"/"+name)
}

// SetToolRefs makes ids the tools the draft of skill names, or with published
// the tools its published version names. A tool that does not exist is
// skills.ErrNotFound and nothing changes.
func (tx *Tx) SetToolRefs(ctx context.Context, t skills.TenantID, skill skills.SkillID, published bool, ids []skills.ToolID) error {
	table := "draft_tool_refs"
	if published {
		table = "published_tool_refs"
	}
	if _, err := tx.SkillByID(ctx, t, skill); err != nil {
		return err
	}
	// The name is one of two constants, never input.
	if _, err := tx.exec(ctx, `DELETE FROM `+table+` WHERE tenant_id = ? AND skill_id = ?`, t, skill); err != nil {
		return err
	}
	for _, chunk := range chunksSorted(ids) {
		args := []any{t, skill}
		for _, id := range chunk {
			args = append(args, id)
		}
		n, err := tx.exec(ctx, `INSERT INTO `+table+` (tenant_id, skill_id, tool_id)
			SELECT ?, ?, id FROM tools WHERE id IN (`+marks(len(chunk))+`)`, args...)
		if err != nil {
			return err
		}
		if n != int64(len(chunk)) {
			return skills.NotFound("tool")
		}
	}
	return nil
}

// UpdateTool sets the name and description of a tool and brings it back when it
// was gone; a live tool of that name on the server is skills.ErrConflict.
func (tx *Tx) UpdateTool(ctx context.Context, id skills.ToolID, name, description string) error {
	n, err := tx.exec(ctx, `UPDATE tools SET name = ?, description = ?, gone_at = NULL WHERE id = ?`, name, description, id)
	if err != nil {
		return conflict(err, "tool "+name)
	}
	if n == 0 {
		return skills.NotFound("tool")
	}
	return nil
}

// MarkToolGone marks a live tool gone; it stays with its references.
func (tx *Tx) MarkToolGone(ctx context.Context, id skills.ToolID) error {
	_, err := tx.exec(ctx, `UPDATE tools SET gone_at = {now} WHERE id = ? AND gone_at IS NULL`, id)
	return err
}
