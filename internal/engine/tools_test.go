package engine_test

import (
	"testing"

	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/skills"
)

func syncer() skills.Principal {
	p := who(tenantA, "r")
	p.ToolSync = true
	return p
}

func toolNamed(t *testing.T, e *engine.Engine, server, name string) skills.Tool {
	t.Helper()
	for _, tl := range must(e.ToolList(t.Context(), reader(), server)) {
		if tl.Name == name {
			return tl
		}
	}
	t.Fatalf("no tool %s/%s", server, name)
	return skills.Tool{}
}

func TestToolSyncKeepsTheIDWhenAToolIsRenamed(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx := t.Context()
		ok(t, e.ToolSync(ctx, syncer(), "any-agents", []skills.ToolIn{{Name: "session_search", Description: "Search"}}))
		first := toolNamed(t, e, "any-agents", "session_search")

		ok(t, e.ToolSync(ctx, syncer(), "any-agents", []skills.ToolIn{{Name: "session_find", Description: "Find", Formerly: []string{"session_search"}}}))
		list := must(e.ToolList(ctx, reader(), "any-agents"))
		if len(list) != 1 || list[0].ID != first.ID || list[0].Name != "session_find" || list[0].Description != "Find" || !list[0].GoneAt.IsZero() {
			t.Fatalf("list = %+v, first = %+v", list, first)
		}
	})
}

func TestToolSyncMarksMissingToolsGoneAndKeepsThem(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx := t.Context()
		ok(t, e.ToolSync(ctx, syncer(), "any-agents", []skills.ToolIn{{Name: "a"}, {Name: "b"}}))
		ok(t, e.ToolSync(ctx, syncer(), "any-agents", []skills.ToolIn{{Name: "b"}}))
		if a := toolNamed(t, e, "any-agents", "a"); a.GoneAt.IsZero() {
			t.Errorf("a is not gone: %+v", a)
		}
		if b := toolNamed(t, e, "any-agents", "b"); !b.GoneAt.IsZero() {
			t.Errorf("b is gone: %+v", b)
		}
		ok(t, e.ToolSync(ctx, syncer(), "any-agents", []skills.ToolIn{{Name: "a"}, {Name: "b"}}))
		if a := toolNamed(t, e, "any-agents", "a"); !a.GoneAt.IsZero() {
			t.Errorf("a did not come back: %+v", a)
		}
		if n := len(must(e.ToolList(ctx, reader(), "any-agents"))); n != 2 {
			t.Errorf("%d tools, want 2", n)
		}
	})
}

func TestToolRenameKeepsTheID(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx := t.Context()
		ok(t, e.ToolSync(ctx, syncer(), "gitlab", []skills.ToolIn{{Name: "get_file"}}))
		first := toolNamed(t, e, "gitlab", "get_file")
		ok(t, e.ToolRename(ctx, admin(), "gitlab", "get_file", "get_file_contents"))
		if got := toolNamed(t, e, "gitlab", "get_file_contents"); got.ID != first.ID {
			t.Errorf("id %d, want %d", got.ID, first.ID)
		}
		wantErr(t, e.ToolRename(ctx, admin(), "gitlab", "get_file", "x"), skills.ErrNotFound)
	})
}

func TestToolWritesNeedAdminOrASyncClient(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx := t.Context()
		in := []skills.ToolIn{{Name: "a"}}
		wantErr(t, e.ToolSync(ctx, writer(), "s", in), skills.ErrForbidden)
		wantErr(t, e.ToolRename(ctx, syncer(), "s", "a", "b"), skills.ErrForbidden)
		ok(t, e.ToolSync(ctx, admin(), "s", in))
	})
}
