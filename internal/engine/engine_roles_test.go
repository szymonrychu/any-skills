package engine_test

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/szymonrychu/any-skills/internal/config"
	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/mcpserver"
	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store/storetest"
)

// TestRolesPerMethod: every method of this task with the lowest role it needs.
// One role below is refused before the input is looked at (the input here is
// invalid on purpose).
func TestRolesPerMethod(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	ctx := t.Context()
	bad := "Bad Name"
	one := skills.UndeleteInput{Name: bad}
	calls := map[string]func(p skills.Principal) error{
		"Categories": func(p skills.Principal) error { _, err := e.Categories(ctx, p); return err },
		"Skills": func(p skills.Principal) error {
			_, err := e.Skills(ctx, p, skills.SkillFilter{Category: bad})
			return err
		},
		"SearchSkills": func(p skills.Principal) error { _, err := e.SearchSkills(ctx, p, "", -1); return err },
		"Graph":        func(p skills.Principal) error { _, err := e.Graph(ctx, p, false); return err },
		"History": func(p skills.Principal) error {
			_, err := e.History(ctx, p, skills.HistoryFilter{Limit: -1})
			return err
		},
		"CreateCategory": func(p skills.Principal) error { _, err := e.CreateCategory(ctx, p, bad); return err },
		"UpdateCategory": func(p skills.Principal) error { _, err := e.UpdateCategory(ctx, p, bad, bad, 0); return err },
		"DeleteCategory": func(p skills.Principal) error { return e.DeleteCategory(ctx, p, bad, 0) },
		"CreateSkill": func(p skills.Principal) error {
			_, err := e.CreateSkill(ctx, p, skills.SkillInput{Name: bad})
			return err
		},
		"UpdateSkill": func(p skills.Principal) error { _, err := e.UpdateSkill(ctx, p, bad, skills.SkillPatch{}); return err },
		"DeleteSkill": func(p skills.Principal) error { return e.DeleteSkill(ctx, p, bad, 0) },
		"GetDraft":    func(p skills.Principal) error { _, err := e.GetDraft(ctx, p, bad); return err },
		"GraphDrafts": func(p skills.Principal) error { _, err := e.Graph(ctx, p, true); return err },
		"SkillsDrafts": func(p skills.Principal) error {
			_, err := e.Skills(ctx, p, skills.SkillFilter{Drafts: true})
			return err
		},
		"DeletedSkills": func(p skills.Principal) error { _, err := e.DeletedSkills(ctx, p); return err },
		"UndeleteSkill": func(p skills.Principal) error { _, err := e.UndeleteSkill(ctx, p, 1, one); return err },
		"GetSkill":      func(p skills.Principal) error { _, err := e.GetSkill(ctx, p, bad, -1); return err },
		"GetFile":       func(p skills.Principal) error { _, err := e.GetFile(ctx, p, bad, "x", -1); return err },
		"Versions":      func(p skills.Principal) error { _, err := e.Versions(ctx, p, bad); return err },
		"DraftFile":     func(p skills.Principal) error { _, err := e.DraftFile(ctx, p, bad, "x"); return err },
		"PutFile": func(p skills.Principal) error {
			_, err := e.PutFile(ctx, p, bad, skills.FileInput{Path: "SKILL.md"})
			return err
		},
		"DeleteFile": func(p skills.Principal) error { _, err := e.DeleteFile(ctx, p, bad, "x", 0); return err },
		"Changes":    func(p skills.Principal) error { _, err := e.Changes(ctx, p, bad); return err },
		"Publish":    func(p skills.Principal) error { _, err := e.Publish(ctx, p, bad, skills.PublishInput{}); return err },
		"Restore":    func(p skills.Principal) error { _, err := e.Restore(ctx, p, bad, 0, 0); return err },
		"PutSkill": func(p skills.Principal) error {
			_, err := e.PutSkill(ctx, p, skills.PutInput{SkillInput: skills.SkillInput{Name: bad}})
			return err
		},
		"ImportOutline": func(p skills.Principal) error { _, err := e.ImportOutline(ctx, p, bad, "x.zip", "", -1); return err },
		"AddCard": func(p skills.Principal) error {
			_, err := e.AddCard(ctx, p, bad, skills.CardInput{Parent: -1})
			return err
		},
		"AddCardTree": func(p skills.Principal) error { _, err := e.AddCardTree(ctx, p, bad, -1, nil); return err },
		"GetCard":     func(p skills.Principal) error { _, _, err := e.GetCard(ctx, p, -1); return err },
		"UpdateCard":  func(p skills.Principal) error { _, err := e.UpdateCard(ctx, p, -1, skills.CardPatch{}); return err },
		"MoveCard":    func(p skills.Principal) error { _, err := e.MoveCard(ctx, p, -1, skills.CardMove{}); return err },
		"SplitCard":   func(p skills.Principal) error { _, err := e.SplitCard(ctx, p, -1, -1, -1, ""); return err },
		"JoinCard":    func(p skills.Principal) error { _, err := e.JoinCard(ctx, p, -1, -1); return err },
		"ExplodeCard": func(p skills.Principal) error { _, err := e.ExplodeCard(ctx, p, -1, -1); return err },
		"DeleteCard":  func(p skills.Principal) error { return e.DeleteCard(ctx, p, -1, -1) },
		"RepoScan": func(p skills.Principal) error {
			_, err := e.RepoScan(ctx, p, skills.RepoScanInput{Repo: "???"})
			return err
		},
		"RepoImport": func(p skills.Principal) error {
			_, err := e.RepoImport(ctx, p, skills.RepoImportInput{Repo: "???"})
			return err
		},
	}
	lowest := map[string]skills.Role{
		"Categories": skills.RoleRead, "Skills": skills.RoleRead, "SearchSkills": skills.RoleRead, "Graph": skills.RoleRead, "History": skills.RoleRead,
		"CreateCategory": skills.RoleWrite, "UpdateCategory": skills.RoleWrite, "DeleteCategory": skills.RoleWrite, "CreateSkill": skills.RoleWrite,
		"UpdateSkill": skills.RoleWrite, "DeleteSkill": skills.RoleWrite, "GetDraft": skills.RoleWrite, "GraphDrafts": skills.RoleWrite, "SkillsDrafts": skills.RoleWrite,
		"DeletedSkills": skills.RoleAdmin, "UndeleteSkill": skills.RoleAdmin,
		"GetSkill": skills.RoleRead, "GetFile": skills.RoleRead, "Versions": skills.RoleRead,
		"DraftFile": skills.RoleWrite, "PutFile": skills.RoleWrite, "DeleteFile": skills.RoleWrite, "Changes": skills.RoleWrite,
		"Publish": skills.RoleWrite, "Restore": skills.RoleWrite, "PutSkill": skills.RoleWrite,
		"ImportOutline": skills.RoleWrite, "AddCard": skills.RoleWrite, "AddCardTree": skills.RoleWrite, "GetCard": skills.RoleWrite,
		"UpdateCard": skills.RoleWrite, "MoveCard": skills.RoleWrite, "SplitCard": skills.RoleWrite, "JoinCard": skills.RoleWrite,
		"ExplodeCard": skills.RoleWrite, "DeleteCard": skills.RoleWrite,
		"RepoScan": skills.RoleWrite, "RepoImport": skills.RoleWrite,
	}
	below := map[skills.Role]skills.Principal{skills.RoleRead: who(tenantA, "x"), skills.RoleWrite: reader(), skills.RoleAdmin: writer()}
	for name, call := range calls {
		role := lowest[name]
		err := call(below[role])
		switch {
		case role == skills.RoleWrite && name != "GetDraft" && name != "GraphDrafts" && name != "SkillsDrafts" && name != "DraftFile" && name != "Changes" && name != "GetCard":
			wantText(t, err, skills.ErrForbidden, "this login may read skills, not change them")
		case name == "DeletedSkills":
			wantText(t, err, skills.ErrForbidden, "only an admin can see deleted skills")
		case role == skills.RoleAdmin:
			wantText(t, err, skills.ErrForbidden, "only an admin can bring back a deleted skill")
		default:
			if !errors.Is(err, skills.ErrForbidden) {
				t.Errorf("%s below %s: %v", name, role, err)
			}
		}
		// The role itself passes the gate: a refusal of the input is fine, a forbidden one is not.
		if err := call(map[skills.Role]skills.Principal{skills.RoleRead: reader(), skills.RoleWrite: writer(), skills.RoleAdmin: admin()}[role]); errors.Is(err, skills.ErrForbidden) {
			t.Errorf("%s with %s: %v", name, role, err)
		}
	}
}

// TestReaderIsRefusedThroughMCP: a reader that calls an editing tool by name
// gets the text of C7 from the real engine, whatever the tools list shows.
func TestReaderIsRefusedThroughMCP(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	d := mk(t, e, "a", "git", "")
	srv := mcpserver.New(t.Context(), e, mcpserver.Fixed(reader()), nil, mcpserver.Options{})
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	ct, st := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, st, nil)
	ok(t, err)
	defer func() { _ = ss.Close() }()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, ct, nil)
	ok(t, err)
	defer func() { _ = cs.Close() }()

	for name, args := range map[string]map[string]any{
		"skill_create":    {"name": "b", "description": "d", "category": "git"},
		"skill_update":    {"name": "a", "rev": d.Rev, "description": "x"},
		"skill_delete":    {"name": "a", "rev": d.Rev},
		"category_create": {"name": "ops"},
		"category_update": {"name": "git", "rev": 1, "new_name": "vcs"},
		"category_delete": {"name": "git", "rev": 1},
		"card_add":        {"skill": "a", "title": "x"},
		"card_tree_add":   {"skill": "a", "nodes": []any{map[string]any{"title": "x"}}},
		"card_update":     {"card": 1, "rev": 1, "body": "x"},
		"card_move":       {"card": 1, "rev": 1, "parent": 1},
		"card_split":      {"card": 1, "rev": 1, "offset": 1, "title": "x"},
		"card_join":       {"card": 1, "rev": 1},
		"card_explode":    {"card": 1, "rev": 1},
		"card_delete":     {"card": 1, "rev": 1},
		"outline_import":  {"skill": "a", "file_name": "SKILL.md", "markdown": "# x", "draft_rev": 1},
	} {
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		ok(t, err)
		if !res.IsError || res.Content[0].(*mcp.TextContent).Text != "this login may read skills, not change them" {
			t.Errorf("%s: %+v", name, res)
		}
	}
	// Nothing was changed.
	if got := must(e.GetDraft(t.Context(), writer(), "a")); got.Rev != d.Rev {
		t.Errorf("a reader changed the skill: %+v", got.SkillSummary)
	}
	if got := must(e.Categories(t.Context(), writer())); len(got) != 1 || got[0].Name != "git" {
		t.Errorf("categories = %+v", got)
	}
}

// TestUndeleteIsNoMCPTool: bringing a skill back has no tool, for any role.
func TestUndeleteIsNoMCPTool(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	srv := mcpserver.New(t.Context(), e, mcpserver.Fixed(admin()), nil, mcpserver.Options{})
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	ct, st := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, st, nil)
	ok(t, err)
	defer func() { _ = ss.Close() }()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, ct, nil)
	ok(t, err)
	defer func() { _ = cs.Close() }()
	list := must(cs.ListTools(ctx, nil))
	for _, tl := range list.Tools {
		if n := tl.Name; n == "skill_undelete" || n == "deleted_list" || n == "skill_restore_deleted" {
			t.Errorf("tool %s", n)
		}
	}
}

func TestAdminTenantPurge(t *testing.T) {
	defer guard(t)
	local := skills.Principal{Subject: "local", Admin: true, AllGroups: true}
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx := t.Context()
		storetest.Fill(t, e.Store(), "a")
		storetest.Fill(t, e.Store(), "b")
		dump := func(tenant string) (rows []string, perTable map[string]int64) {
			perTable = map[string]int64{}
			ok(t, e.Store().ExportBackup(ctx, func(table string, row map[string]any) error {
				if fmt.Sprint(row["tenant_id"]) == tenant {
					rows = append(rows, table+fmt.Sprint(row))
					perTable[table]++
				}
				return nil
			}))
			sort.Strings(rows)
			return rows, perTable
		}
		aBefore, _ := dump("a")
		bBefore, bCounts := dump("b")
		if len(bBefore) == 0 || len(aBefore) != len(bBefore) {
			t.Fatalf("filled %d rows for a, %d for b", len(aBefore), len(bBefore))
		}
		for _, tc := range []struct {
			p      skills.Principal
			tenant string
		}{{who(tenantA, "adm"), "b"}, {skills.Principal{Subject: "u"}, "b"}} {
			if _, err := e.AdminTenantPurge(ctx, tc.p, tc.tenant); !errors.Is(err, skills.ErrForbidden) {
				t.Errorf("a non-admin: %v", err)
			}
		}
		if _, err := e.AdminTenantPurge(ctx, local, "Bad Name"); !errors.Is(err, skills.ErrInvalid) {
			t.Errorf("bad name: %v", err)
		}
		rep := must(e.AdminTenantPurge(ctx, local, "b"))
		for table, n := range bCounts {
			if rep.Rows[table] != n {
				t.Errorf("%s: reported %d, removed %d", table, rep.Rows[table], n)
			}
		}
		aAfter, _ := dump("a")
		if fmt.Sprint(aAfter) != fmt.Sprint(aBefore) {
			t.Errorf("tenant a changed")
		}
		if left, _ := dump("b"); len(left) != 0 {
			t.Errorf("rows of b left: %v", left)
		}
	})
}

func TestAdminTenantPurgeRefusesAConfiguredTenant(t *testing.T) {
	defer guard(t)
	e := newEngine(t, func(c *config.Config) {
		c.Tenancy.Tenants = []config.TenantConfig{{Name: "live-test", Groups: []string{"g"}}}
	})
	_, err := e.AdminTenantPurge(t.Context(), skills.Principal{Subject: "local", Admin: true}, "live-test")
	wantText(t, err, skills.ErrConflict, "tenant live-test is still configured: remove it from the config first")
}

// TestDeleteAndMentionSerialize: a delete of a and a new skill that mentions it,
// at the same time, 50 times: exactly one wins, with the right error.
func TestDeleteAndMentionSerialize(t *testing.T) {
	defer guard(t)
	e := newPostgresEngine(t)
	ctx, w := t.Context(), writer()
	deleteWon, mentionWon := 0, 0
	for i := range 50 {
		a, b := fmt.Sprintf("a-%d", i), fmt.Sprintf("b-%d", i)
		d := mk(t, e, a, "git", "")
		start := make(chan struct{})
		var wg sync.WaitGroup
		var delErr, createErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			delErr = e.DeleteSkill(ctx, w, a, d.Rev)
		}()
		go func() {
			defer wg.Done()
			<-start
			time.Sleep(time.Duration(i%5) * 300 * time.Microsecond) // the two meet at different moments
			_, createErr = e.CreateSkill(ctx, w, skills.SkillInput{Name: b, Description: "d", Category: "git", Markdown: uses("Steps", a)})
		}()
		close(start)
		wg.Wait()
		var mentioned *skills.MentionedError
		var unknown *skills.UnknownSkillError
		switch {
		case delErr == nil && createErr != nil:
			deleteWon++
			if !errors.As(createErr, &unknown) || unknown.Name != a {
				t.Fatalf("round %d: the delete won but the create failed with %v", i, createErr)
			}
		case delErr != nil && createErr == nil:
			mentionWon++
			if !errors.As(delErr, &mentioned) || mentioned.Skill != a {
				t.Fatalf("round %d: the mention won but the delete failed with %v", i, delErr)
			}
		default:
			t.Fatalf("round %d: delete %v, create %v", i, delErr, createErr)
		}
	}
	t.Logf("delete won %d, mention won %d", deleteWon, mentionWon)
}
