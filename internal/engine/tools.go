package engine

import (
	"context"
	"slices"
	"strings"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

// ToolSync implements skills.Service. A tool is matched by name among the live
// tools, then by a former name among them, then by name among the gone ones (it
// comes back); the live tools nothing matched are marked gone.
func (e *Engine) ToolSync(ctx context.Context, p skills.Principal, server string, tools []skills.ToolIn) error {
	if !p.ToolSync {
		if err := e.allow(p, skills.RoleAdmin); err != nil {
			return err
		}
	}
	return e.st.Tx(ctx, func(tx *store.Tx) error {
		if server == "" {
			return invalidf("server is required")
		}
		seen := map[string]bool{}
		for _, in := range tools {
			if in.Name == "" {
				return invalidf("tool name is required")
			}
			if seen[in.Name] {
				return invalidf("tool %s is listed twice", in.Name)
			}
			seen[in.Name] = true
		}
		have, err := tx.ListTools(ctx, p.TenantID, server)
		if err != nil {
			return err
		}
		claimed := map[skills.ToolID]bool{}
		find := func(gone bool, names ...string) (store.Tool, bool) {
			for _, n := range names {
				for _, t := range have {
					if t.Name == n && t.GoneAt.IsZero() != gone && !claimed[t.ID] {
						return t, true
					}
				}
			}
			return store.Tool{}, false
		}
		var adds []skills.ToolIn
		var updates []store.Tool
		var shown []skills.ToolID
		for _, in := range tools {
			t, found := find(false, in.Name)
			if !found {
				t, found = find(false, in.Formerly...)
			}
			if !found {
				t, found = find(true, in.Name)
			}
			if !found {
				adds = append(adds, in)
				continue
			}
			claimed[t.ID] = true
			if t.Name != in.Name || !t.GoneAt.IsZero() {
				shown = append(shown, t.ID)
			}
			t.Name, t.Description = in.Name, in.Description
			updates = append(updates, t)
		}
		for _, t := range have {
			if t.GoneAt.IsZero() && !claimed[t.ID] {
				if err := tx.MarkToolGone(ctx, t.ID); err != nil {
					return err
				}
				shown = append(shown, t.ID)
			}
		}
		for _, t := range updates {
			if err := tx.UpdateTool(ctx, t.ID, t.Name, t.Description); err != nil {
				return err
			}
		}
		for _, id := range shown {
			if err := tx.ClearToolArtifacts(ctx, id); err != nil {
				return err
			}
		}
		for _, in := range adds {
			if _, err := tx.InsertTool(ctx, server, in.Name, in.Description); err != nil {
				return err
			}
		}
		return nil
	})
}

// ToolRename implements skills.Service.
func (e *Engine) ToolRename(ctx context.Context, p skills.Principal, server, from, to string) error {
	return e.write(ctx, p, skills.RoleAdmin, func(tx *store.Tx) error {
		if to == "" {
			return invalidf("the new tool name is required")
		}
		list, err := tx.ListTools(ctx, p.TenantID, server)
		if err != nil {
			return err
		}
		for _, t := range list {
			if t.Name == from && t.GoneAt.IsZero() {
				if err := tx.UpdateTool(ctx, t.ID, to, t.Description); err != nil {
					return err
				}
				return tx.ClearToolArtifacts(ctx, t.ID)
			}
		}
		return skills.NotFound("tool %s/%s", server, from)
	})
}

// ToolList implements skills.Service.
func (e *Engine) ToolList(ctx context.Context, p skills.Principal, server string) (out []skills.Tool, err error) {
	err = e.read(ctx, p, skills.RoleRead, func(tx *store.Tx) error {
		list, err := tx.ListTools(ctx, p.TenantID, server)
		if err != nil {
			return err
		}
		out = make([]skills.Tool, len(list))
		for i, t := range list {
			used := t.UsedBy
			if used == nil {
				used = []string{}
			}
			out[i] = skills.Tool{ID: t.ID, Server: t.Server, Name: t.Name, Description: t.Description, GoneAt: t.GoneAt, UsedBy: used}
		}
		return nil
	})
	return out, err
}

// refuseGoneTools refuses publishing a body in stored form that names a tool
// that is gone, naming every one.
func refuseGoneTools(ctx context.Context, tx *store.Tx, body string) error {
	ids, err := toolIDsOf(body)
	if err != nil || len(ids) == 0 {
		return err
	}
	list, err := tx.ListTools(ctx, "", "")
	if err != nil {
		return err
	}
	var gone []string
	for _, tl := range list {
		if !tl.GoneAt.IsZero() && slices.Contains(ids, tl.ID) {
			gone = append(gone, tl.Server+"/"+tl.Name)
		}
	}
	if len(gone) > 0 {
		return invalidf("not published: it names tools that are gone: %s. Remove them or use the tool's new name", strings.Join(gone, ", "))
	}
	return nil
}
