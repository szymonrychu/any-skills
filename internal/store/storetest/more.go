package storetest

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

func fails(t *testing.T, s *store.Store, what string, want error, fn func(ctx context.Context, tx *store.Tx) error) {
	t.Helper()
	err := s.Tx(t.Context(), func(tx *store.Tx) error { return fn(t.Context(), tx) })
	if want == nil {
		if err == nil {
			t.Errorf("%s: no error", what)
		}
		return
	}
	if !isErr(err, want) {
		t.Errorf("%s: %v, want %v", what, err, want)
	}
}

// A card may not hang below a card of another skill of the tenant, and an edit
// of one skill never rewrites a card of another.
func cardsOfOtherSkillsAreRefused(t *testing.T, s *store.Store) {
	a, b := mkSkill(t, s, tenantA, "a"), mkSkill(t, s, tenantA, "b")
	ac, bc := mkCards(t, s, tenantA, a.ID), mkCards(t, s, tenantA, b.ID)
	var other store.Card
	read(t, s, func(ctx context.Context, tx *store.Tx) (err error) {
		other, err = tx.GetCard(ctx, tenantA, bc[1])
		return err
	})
	fails(t, s, "move below a card of another skill", nil, func(ctx context.Context, tx *store.Tx) error {
		c, _ := tx.GetCard(ctx, tenantA, ac[1])
		c.Parent = bc[0]
		_, err := tx.SaveCards(ctx, tenantA, a.ID, []store.CardWrite{{Card: c}}, nil, nil)
		return err
	})
	fails(t, s, "new card below a card of another skill", nil, func(ctx context.Context, tx *store.Tx) error {
		_, err := tx.SaveCards(ctx, tenantA, a.ID, nil, nil, []store.CardWrite{{Card: store.Card{Title: "x", Parent: bc[0]}}})
		return err
	})
	fails(t, s, "rewrite of a card of another skill", skills.ErrNotFound, func(ctx context.Context, tx *store.Tx) error {
		other.Title = "hijacked"
		_, err := tx.SaveCards(ctx, tenantA, a.ID, []store.CardWrite{{Card: other}}, nil, nil)
		return err
	})
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		_, err := tx.SaveCards(ctx, tenantA, a.ID, nil, []skills.CardID{bc[1]}, nil)
		return err
	})
	read(t, s, func(ctx context.Context, tx *store.Tx) error {
		c, err := tx.GetCard(ctx, tenantA, bc[1])
		if err != nil || c.Title != "Child" || c.Parent != bc[0] {
			t.Errorf("card of the other skill: %+v %v", c, err)
		}
		return nil
	})
}

// A cycle inside one skill is refused, not dropped.
func cardCycleIsRefused(t *testing.T, s *store.Store) {
	a := mkSkill(t, s, tenantA, "a")
	ids := mkCards(t, s, tenantA, a.ID) // Root, Child
	fails(t, s, "root below its own child", nil, func(ctx context.Context, tx *store.Tx) error {
		r, _ := tx.GetCard(ctx, tenantA, ids[0])
		r.Parent = ids[1]
		_, err := tx.SaveCards(ctx, tenantA, a.ID, []store.CardWrite{{Card: r}}, nil, nil)
		return err
	})
	fails(t, s, "card below itself", nil, func(ctx context.Context, tx *store.Tx) error {
		c, _ := tx.GetCard(ctx, tenantA, ids[1])
		c.Parent = c.ID
		_, err := tx.SaveCards(ctx, tenantA, a.ID, []store.CardWrite{{Card: c}}, nil, nil)
		return err
	})
	read(t, s, func(ctx context.Context, tx *store.Tx) error {
		if l, err := tx.ListCards(ctx, tenantA, a.ID); err != nil || len(l) != 2 {
			t.Errorf("tree after the refusals: %v %v", l, err)
		}
		return nil
	})
}

func deleteCategoryIsTenantScoped(t *testing.T, s *store.Store) {
	id := mkCategory(t, s, tenantA, "empty")
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		if ok, err := tx.DeleteCategory(ctx, tenantB, id, 1); ok || err != nil {
			t.Errorf("tenant b deleted a category of a: %v %v", ok, err)
		}
		if _, err := tx.CategoryByID(ctx, tenantA, id); err != nil {
			t.Errorf("category of a: %v", err)
		}
		if c, _ := tx.InsertCategory(ctx, tenantB, "empty"); c.ID == id {
			t.Error("ids collide")
		}
		if ok, err := tx.DeleteCategory(ctx, tenantA, id, 1); !ok || err != nil {
			t.Errorf("tenant a: %v %v", ok, err)
		}
		return nil
	})
}

// Two tenants holding the same bytes hold two blobs: lists show one file each,
// and a drop in one tenant never touches the other's blob.
func sameContentInTwoTenants(t *testing.T, s *store.Store) {
	a, b := mkSkill(t, s, tenantA, "x"), mkSkill(t, s, tenantB, "x")
	var sha string
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		for _, c := range []struct {
			tenant skills.TenantID
			sk     store.Skill
		}{{tenantA, a}, {tenantB, b}} {
			var err error
			if sha, _, err = tx.PutBlob(ctx, c.tenant, []byte("same bytes")); err != nil {
				return err
			}
			if err := tx.SetDraftFile(ctx, c.tenant, c.sk.ID, store.FileRef{Path: "f", SHA256: sha}); err != nil {
				return err
			}
			if err := tx.InsertVersion(ctx, c.tenant, store.Version{Skill: c.sk.ID, Version: 1, Name: "x", Actor: "u"}, []store.FileRef{{Path: "f", SHA256: sha}}); err != nil {
				return err
			}
		}
		return nil
	})
	read(t, s, func(ctx context.Context, tx *store.Tx) error {
		for _, c := range []struct {
			tenant skills.TenantID
			sk     store.Skill
		}{{tenantA, a}, {tenantB, b}} {
			if l, err := tx.ListDraftFiles(ctx, c.tenant, c.sk.ID); err != nil || len(l) != 1 || l[0].Size != 10 {
				t.Errorf("draft files of %s: %+v %v", c.tenant, l, err)
			}
			if l, err := tx.VersionFiles(ctx, c.tenant, c.sk.ID, 1); err != nil || len(l) != 1 || l[0].Size != 10 {
				t.Errorf("version files of %s: %+v %v", c.tenant, l, err)
			}
		}
		return nil
	})
	// Blobs unused in one tenant but used in the other are dropped in the first only.
	var o1, o2 string
	write(t, s, func(ctx context.Context, tx *store.Tx) (err error) {
		for _, tn := range []skills.TenantID{tenantA, tenantB} {
			if o1, _, err = tx.PutBlob(ctx, tn, []byte("only a draft")); err != nil {
				return err
			}
			if o2, _, err = tx.PutBlob(ctx, tn, []byte("only b version")); err != nil {
				return err
			}
		}
		if err := tx.SetDraftFile(ctx, tenantA, a.ID, store.FileRef{Path: "g", SHA256: o1}); err != nil {
			return err
		}
		return tx.InsertVersion(ctx, tenantB, store.Version{Skill: b.ID, Version: 2, Name: "x", Actor: "u"}, []store.FileRef{{Path: "g", SHA256: o2}})
	})
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		if n, err := tx.DropUnusedBlobs(ctx, tenantB); n != 1 || err != nil {
			t.Errorf("b dropped %d (%v), want 1: the draft file of a does not use the blob of b", n, err)
		}
		if n, err := tx.DropUnusedBlobs(ctx, tenantA); n != 1 || err != nil {
			t.Errorf("a dropped %d (%v), want 1: the version of b does not use the blob of a", n, err)
		}
		if _, err := tx.GetBlob(ctx, tenantA, o1); err != nil {
			t.Errorf("blob of a used by its draft file: %v", err)
		}
		if _, err := tx.GetBlob(ctx, tenantB, o2); err != nil {
			t.Errorf("blob of b used by its version: %v", err)
		}
		if _, err := tx.GetBlob(ctx, tenantB, o1); !isErr(err, skills.ErrNotFound) {
			t.Errorf("unused blob of b: %v", err)
		}
		return nil
	})
}

func graphRowsFilters(t *testing.T, s *store.Store) {
	a, b, c := mkSkill(t, s, tenantA, "a"), mkSkill(t, s, tenantA, "b"), mkSkill(t, s, tenantA, "c")
	ob, oa := mkSkill(t, s, tenantB, "b"), mkSkill(t, s, tenantB, "a")
	var cardsA []skills.CardID
	write(t, s, func(ctx context.Context, tx *store.Tx) (err error) {
		for _, sk := range []store.Skill{a, b} {
			sk.PublishedVersion = 1
			if err := tx.InsertVersion(ctx, tenantA, store.Version{Skill: sk.ID, Version: 1, Name: sk.Name, Actor: "u"}, nil); err != nil {
				return err
			}
			if err := tx.UpdateSkillRow(ctx, tenantA, sk); err != nil {
				return err
			}
		}
		// Two cards of a mention b (distinct edge once), one mentions c; a mentions c and b when published.
		if cardsA, err = tx.ReplaceCards(ctx, tenantA, a.ID, []store.CardWrite{{Card: store.Card{Title: "1"}}, {Card: store.Card{Title: "2", Position: 1}}}); err != nil {
			return err
		}
		if err := tx.SetDraftMentions(ctx, tenantA, cardsA[0], []skills.SkillID{b.ID, c.ID}); err != nil {
			return err
		}
		if err := tx.SetDraftMentions(ctx, tenantA, cardsA[1], []skills.SkillID{b.ID}); err != nil {
			return err
		}
		if err := tx.SetPublishedMentions(ctx, tenantA, a.ID, []skills.SkillID{b.ID, c.ID}); err != nil {
			return err
		}
		// Tenant b has the same names, published, with its own mention.
		for _, sk := range []store.Skill{ob, oa} {
			sk.PublishedVersion = 1
			if err := tx.InsertVersion(ctx, tenantB, store.Version{Skill: sk.ID, Version: 1, Name: sk.Name, Actor: "u"}, nil); err != nil {
				return err
			}
			if err := tx.UpdateSkillRow(ctx, tenantB, sk); err != nil {
				return err
			}
		}
		// c has no published version but a stale published mention row: not an edge.
		if err := tx.SetPublishedMentions(ctx, tenantA, c.ID, []skills.SkillID{a.ID}); err != nil {
			return err
		}
		return tx.SetPublishedMentions(ctx, tenantB, ob.ID, []skills.SkillID{oa.ID, ob.ID})
	})
	names := func(l []store.Skill) (o []string) {
		for _, s := range l {
			o = append(o, s.Name)
		}
		return o
	}
	read(t, s, func(ctx context.Context, tx *store.Tx) error {
		nodes, edges, err := tx.GraphRows(ctx, tenantA, false)
		if err != nil || strings.Join(names(nodes), ",") != "a,b" || len(edges) != 1 || edges[0] != (store.GraphEdge{From: "a", To: "b"}) {
			t.Errorf("published graph: %v %v %v", names(nodes), edges, err)
		}
		nodes, edges, err = tx.GraphRows(ctx, tenantA, true)
		if err != nil || strings.Join(names(nodes), ",") != "a,b,c" || len(edges) != 2 ||
			edges[0] != (store.GraphEdge{From: "a", To: "b"}) || edges[1] != (store.GraphEdge{From: "a", To: "c"}) {
			t.Errorf("draft graph: %v %v %v", names(nodes), edges, err)
		}
		_, edges, err = tx.GraphRows(ctx, tenantB, false)
		if err != nil || len(edges) != 2 || edges[0] != (store.GraphEdge{From: "b", To: "a"}) || edges[1] != (store.GraphEdge{From: "b", To: "b"}) {
			t.Errorf("graph of b: %v %v", edges, err)
		}
		if _, edges, _ := tx.GraphRows(ctx, tenantB, true); len(edges) != 0 {
			t.Errorf("draft graph of b: %v", edges)
		}
		return nil
	})
}

// Search is case blind on the stored text and takes % _ and a backslash
// literally.
func searchCaseAndEscapes(t *testing.T, s *store.Store) {
	cat := mkCategory(t, s, tenantA, "c")
	texts := map[string][3]string{ // name -> description, trigger, body
		"Mixed-Name": {"", "", ""},
		"desc":       {"Mixed DESCRIPTION", "", ""},
		"trig":       {"", "When WRITING", ""},
		"body":       {"", "", "Red GREEN"},
		"percent":    {"", "", "ten 100% sure"},
		"under":      {"", "", "snake_case"},
		"slash":      {"", "", `back\slash`},
		"plain":      {"", "", "nothing special"},
	}
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		for name, x := range texts {
			sk, err := tx.InsertSkill(ctx, tenantA, store.Skill{Name: name, CategoryID: cat, CreatedBy: "u", Description: "draft only"})
			if err != nil {
				return err
			}
			if err := tx.InsertVersion(ctx, tenantA, store.Version{Skill: sk.ID, Version: 1, Name: name, Description: x[0], Trigger: x[1], Body: x[2], Actor: "u"}, nil); err != nil {
				return err
			}
			sk.PublishedVersion = 1
			if err := tx.UpdateSkillRow(ctx, tenantA, sk); err != nil {
				return err
			}
		}
		return nil
	})
	read(t, s, func(ctx context.Context, tx *store.Tx) error {
		for _, c := range []struct{ q, want string }{
			{"mixed-name", "Mixed-Name"}, {"MIXED-NAME", "Mixed-Name"}, {"mixed description", "desc"}, {"MIXED description", "desc"},
			{"when writing", "trig"}, {"WHEN writing", "trig"}, {"red green", "body"}, {"RED green", "body"},
			{"%", "percent"}, {"100%", "percent"}, {"_", "under"}, {"e_c", "under"}, {`\`, "slash"}, {`k\s`, "slash"},
			{"zzz", ""},
		} {
			l, err := tx.SearchSkills(ctx, tenantA, c.q, 0, true)
			var got []string
			for _, sk := range l {
				got = append(got, sk.Name)
			}
			if err != nil || strings.Join(got, ",") != c.want {
				t.Errorf("search %q: %v (%v), want %q", c.q, got, err, c.want)
			}
		}
		return nil
	})
}

// publishedOnly leaves out skills without a published version, in lists and in
// search.
func publishedOnlyFilters(t *testing.T, s *store.Store) {
	f := Fill(t, s, tenantA)
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		_, err := tx.InsertSkill(ctx, tenantA, store.Skill{Name: "drafty", CategoryID: f.Git, CreatedBy: "u"})
		return err
	})
	read(t, s, func(ctx context.Context, tx *store.Tx) error {
		if l, _ := tx.ListSkills(ctx, tenantA, store.SkillFilter{}); len(l) != 3 {
			t.Errorf("all: %d", len(l))
		}
		if l, _ := tx.ListSkills(ctx, tenantA, store.SkillFilter{PublishedOnly: true}); len(l) != 2 {
			t.Errorf("published: %d", len(l))
		}
		if l, _ := tx.ListSkills(ctx, tenantA, store.SkillFilter{PublishedOnly: true, Category: "git"}); len(l) != 1 || l[0].Name != "release" {
			t.Errorf("published in git: %+v", l)
		}
		if l, _ := tx.SearchSkills(ctx, tenantA, "draft", 0, false); len(l) != 1 || l[0].Name != "drafty" {
			t.Errorf("search all: %+v", l)
		}
		if l, _ := tx.SearchSkills(ctx, tenantA, "draft", 0, true); len(l) != 0 {
			t.Errorf("search published: %+v", l)
		}
		return nil
	})
}

// A deleted skill is not found by source, not updated, not a mention target.
func deletedSkillsAreInert(t *testing.T, s *store.Store) {
	f := Fill(t, s, tenantA)
	write(t, s, func(ctx context.Context, tx *store.Tx) error { return tx.SoftDeleteSkill(ctx, tenantA, f.Release.ID) })
	read(t, s, func(ctx context.Context, tx *store.Tx) error {
		if _, err := tx.SkillBySource(ctx, tenantA, "owner/repo", "skills/release"); !isErr(err, skills.ErrNotFound) {
			t.Errorf("SkillBySource of a deleted skill: %v", err)
		}
		return nil
	})
	fails(t, s, "update of a deleted skill", skills.ErrNotFound, func(ctx context.Context, tx *store.Tx) error {
		u := f.Release
		u.Description = "revived?"
		return tx.UpdateSkillRow(ctx, tenantA, u)
	})
	fails(t, s, "lock of a deleted skill", skills.ErrNotFound, func(ctx context.Context, tx *store.Tx) error {
		_, err := tx.LockSkill(ctx, tenantA, f.Release.ID)
		return err
	})
	fails(t, s, "published mention of a deleted skill", skills.ErrNotFound, func(ctx context.Context, tx *store.Tx) error {
		return tx.SetPublishedMentions(ctx, tenantA, f.Tdd.ID, []skills.SkillID{f.Release.ID})
	})
	fails(t, s, "published mention by a deleted skill", skills.ErrNotFound, func(ctx context.Context, tx *store.Tx) error {
		return tx.SetPublishedMentions(ctx, tenantA, f.Release.ID, nil)
	})
	fails(t, s, "draft file of a deleted skill", skills.ErrNotFound, func(ctx context.Context, tx *store.Tx) error {
		return tx.SetDraftFile(ctx, tenantA, f.Release.ID, store.FileRef{Path: "z", SHA256: f.Sha})
	})
	fails(t, s, "version of a deleted skill", skills.ErrNotFound, func(ctx context.Context, tx *store.Tx) error {
		return tx.InsertVersion(ctx, tenantA, store.Version{Skill: f.Release.ID, Version: 9, Name: "x", Actor: "u"}, nil)
	})
	fails(t, s, "cards of a deleted skill", skills.ErrNotFound, func(ctx context.Context, tx *store.Tx) error {
		_, err := tx.ReplaceCards(ctx, tenantA, f.Release.ID, nil)
		return err
	})
}

func publishedMentionsReplace(t *testing.T, s *store.Store) {
	a, b, c := mkSkill(t, s, tenantA, "a"), mkSkill(t, s, tenantA, "b"), mkSkill(t, s, tenantA, "c")
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		if err := tx.InsertVersion(ctx, tenantA, store.Version{Skill: a.ID, Version: 1, Name: "a", Actor: "u"}, nil); err != nil {
			return err
		}
		a.PublishedVersion = 1
		if err := tx.UpdateSkillRow(ctx, tenantA, a); err != nil {
			return err
		}
		if err := tx.SetPublishedMentions(ctx, tenantA, a.ID, []skills.SkillID{b.ID, c.ID}); err != nil {
			return err
		}
		if err := tx.SetPublishedMentions(ctx, tenantA, a.ID, []skills.SkillID{c.ID, c.ID}); err != nil {
			return err
		}
		if m, _ := tx.MentionsOf(ctx, tenantA, b.ID); len(m) != 0 {
			t.Errorf("stale mention of b: %+v", m)
		}
		if m, _ := tx.MentionsOf(ctx, tenantA, c.ID); len(m) != 1 {
			t.Errorf("mention of c: %+v", m)
		}
		return tx.SetPublishedMentions(ctx, tenantA, a.ID, nil)
	})
	read(t, s, func(ctx context.Context, tx *store.Tx) error {
		if m, _ := tx.MentionsOf(ctx, tenantA, c.ID); len(m) != 0 {
			t.Errorf("mention of c after clearing: %+v", m)
		}
		return nil
	})
	fails(t, s, "mention of an unknown skill", skills.ErrNotFound, func(ctx context.Context, tx *store.Tx) error {
		return tx.SetPublishedMentions(ctx, tenantA, a.ID, []skills.SkillID{b.ID, 99999})
	})
}

func draftFileReplaces(t *testing.T, s *store.Store) {
	a := mkSkill(t, s, tenantA, "a")
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		one, _, _ := tx.PutBlob(ctx, tenantA, []byte("one"))
		two, _, _ := tx.PutBlob(ctx, tenantA, []byte("second"))
		if err := tx.SetDraftFile(ctx, tenantA, a.ID, store.FileRef{Path: "f", SHA256: one}); err != nil {
			return err
		}
		if err := tx.SetDraftFile(ctx, tenantA, a.ID, store.FileRef{Path: "f", SHA256: two, Executable: true}); err != nil {
			return err
		}
		l, err := tx.ListDraftFiles(ctx, tenantA, a.ID)
		if err != nil || len(l) != 1 || l[0].SHA256 != two || !l[0].Executable || l[0].Size != 6 {
			t.Errorf("after replace: %+v %v", l, err)
		}
		if err := tx.SetDraftFile(ctx, tenantA, a.ID, store.FileRef{Path: "f", SHA256: two}); err != nil {
			return err
		}
		if l, _ := tx.ListDraftFiles(ctx, tenantA, a.ID); len(l) != 1 || l[0].Executable {
			t.Errorf("executable flag not replaced: %+v", l)
		}
		return nil
	})
}

func versionFilesByVersion(t *testing.T, s *store.Store) {
	a := mkSkill(t, s, tenantA, "a")
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		x, _, _ := tx.PutBlob(ctx, tenantA, []byte("x"))
		y, _, _ := tx.PutBlob(ctx, tenantA, []byte("yy"))
		for v, files := range [][]store.FileRef{{{Path: "one", SHA256: x}}, {{Path: "two", SHA256: y}, {Path: "three", SHA256: x, Executable: true}}} {
			if err := tx.InsertVersion(ctx, tenantA, store.Version{Skill: a.ID, Version: v + 1, Name: "a", Actor: "u"}, files); err != nil {
				return err
			}
		}
		l1, _ := tx.VersionFiles(ctx, tenantA, a.ID, 1)
		l2, _ := tx.VersionFiles(ctx, tenantA, a.ID, 2)
		if len(l1) != 1 || l1[0].Path != "one" || len(l2) != 2 || l2[0].Path != "three" || !l2[0].Executable || l2[1].Path != "two" {
			t.Errorf("version files %+v / %+v", l1, l2)
		}
		if l, _ := tx.VersionFiles(ctx, tenantA, a.ID, 3); len(l) != 0 {
			t.Errorf("version 3: %+v", l)
		}
		return nil
	})
}

func emptyEventDataIsAnObject(t *testing.T, s *store.Store) {
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		_, err := tx.InsertEvent(ctx, tenantA, store.NewEvent{Action: "category_created", Actor: "u"})
		return err
	})
	read(t, s, func(ctx context.Context, tx *store.Tx) error {
		l, err := tx.ListEvents(ctx, tenantA, 0, 0, 0, 0)
		if err != nil || len(l) != 1 || string(l[0].Data) != "{}" {
			t.Errorf("events: %+v %v", l, err)
		}
		return nil
	})
}

// More than one chunk of mentions (500 ids per statement).
func mentionsInChunks(t *testing.T, s *store.Store) {
	const n = 1203
	cat := mkCategory(t, s, tenantA, "c")
	var ids []skills.SkillID
	var card skills.CardID
	var host store.Skill
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		var err error
		if host, err = tx.InsertSkill(ctx, tenantA, store.Skill{Name: "host", CategoryID: cat, CreatedBy: "u"}); err != nil {
			return err
		}
		for i := range n {
			sk, err := tx.InsertSkill(ctx, tenantA, store.Skill{Name: fmt.Sprintf("s%d", i), CategoryID: cat, CreatedBy: "u"})
			if err != nil {
				return err
			}
			ids = append(ids, sk.ID)
		}
		cs, err := tx.ReplaceCards(ctx, tenantA, host.ID, []store.CardWrite{{Card: store.Card{Title: "c"}}})
		card = cs[0]
		return err
	})
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		if err := tx.SetDraftMentions(ctx, tenantA, card, append(ids, ids[0], ids[7])); err != nil {
			return err
		}
		return tx.SetPublishedMentions(ctx, tenantA, host.ID, ids)
	})
	d := dump(t, s)
	if len(d["draft_mentions"]) != n || len(d["published_mentions"]) != n {
		t.Fatalf("rows %d draft and %d published, want %d", len(d["draft_mentions"]), len(d["published_mentions"]), n)
	}
	// A bad id in the last chunk refuses the whole call and leaves the rows.
	fails(t, s, "bad id in the last chunk", skills.ErrNotFound, func(ctx context.Context, tx *store.Tx) error {
		return tx.SetDraftMentions(ctx, tenantA, card, append(ids[:1100:1100], 888888))
	})
	fails(t, s, "bad published id in the last chunk", skills.ErrNotFound, func(ctx context.Context, tx *store.Tx) error {
		return tx.SetPublishedMentions(ctx, tenantA, host.ID, append(ids[:1100:1100], 888888))
	})
	if d := dump(t, s); len(d["draft_mentions"]) != n || len(d["published_mentions"]) != n {
		t.Errorf("a refused call changed the rows")
	}
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		// Deleting a mentioned skill removes its rows; chunked clearing works too.
		if err := tx.SoftDeleteSkill(ctx, tenantA, ids[5]); err != nil {
			return err
		}
		return tx.SetDraftMentions(ctx, tenantA, card, nil)
	})
	if d := dump(t, s); len(d["draft_mentions"]) != 0 || len(d["published_mentions"]) != n-1 {
		t.Errorf("after clearing: %d and %d", len(d["draft_mentions"]), len(d["published_mentions"]))
	}
}

// Deleted, brought back, deleted again: the list shows the latest delete.
func deletedAndBackAgain(t *testing.T, s *store.Store) {
	f := Fill(t, s, tenantA)
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		return tx.UndeleteSkill(ctx, tenantA, f.Gone.ID, "gone-again", f.Git)
	})
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		if _, err := tx.InsertEvent(ctx, tenantA, store.NewEvent{Skill: f.Gone.ID, Action: "skill_deleted", Actor: "b", ActorName: "Bob", Data: []byte(`{"name":"gone-again","category":"git"}`)}); err != nil {
			return err
		}
		return tx.SoftDeleteSkill(ctx, tenantA, f.Gone.ID)
	})
	read(t, s, func(ctx context.Context, tx *store.Tx) error {
		dl, err := tx.ListDeletedSkills(ctx, tenantA)
		if err != nil || len(dl) != 1 {
			t.Fatalf("deleted: %+v %v", dl, err)
		}
		if d := dl[0]; d.ID != f.Gone.ID || d.Name != "gone-again" || d.By != "Bob" || d.Agent != "" || d.Category != "git" {
			t.Errorf("the list shows an older delete: %+v", d)
		}
		return nil
	})
}

// Ordering contracts and counts.
func ordersAndCounts(t *testing.T, s *store.Store) {
	f := Fill(t, s, tenantA)
	// Versions newest first.
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		for _, v := range []int{3, 2, 4} {
			if err := tx.InsertVersion(ctx, tenantA, store.Version{Skill: f.Tdd.ID, Version: v, Name: "tdd", Actor: "u"}, nil); err != nil {
				return err
			}
		}
		return nil
	})
	read(t, s, func(ctx context.Context, tx *store.Tx) error {
		l, _ := tx.ListVersions(ctx, tenantA, f.Tdd.ID)
		var got []int
		for _, v := range l {
			got = append(got, v.Version)
		}
		if fmt.Sprint(got) != "[4 3 2 1]" {
			t.Errorf("versions %v", got)
		}
		return nil
	})
	// Mentions: by skill name, draft cards (by id) before published.
	x := mkSkill(t, s, tenantA, "x")
	var xc []skills.CardID
	write(t, s, func(ctx context.Context, tx *store.Tx) (err error) {
		if xc, err = tx.ReplaceCards(ctx, tenantA, x.ID, []store.CardWrite{{Card: store.Card{Title: "x1"}}, {Card: store.Card{Title: "x2", Position: 1}}}); err != nil {
			return err
		}
		for _, c := range xc {
			if err := tx.SetDraftMentions(ctx, tenantA, c, []skills.SkillID{f.Tdd.ID}); err != nil {
				return err
			}
		}
		if err := tx.InsertVersion(ctx, tenantA, store.Version{Skill: x.ID, Version: 1, Name: "x", Actor: "u"}, nil); err != nil {
			return err
		}
		x.PublishedVersion = 1
		if err := tx.UpdateSkillRow(ctx, tenantA, x); err != nil {
			return err
		}
		return tx.SetPublishedMentions(ctx, tenantA, x.ID, []skills.SkillID{f.Tdd.ID})
	})
	read(t, s, func(ctx context.Context, tx *store.Tx) error {
		m, err := tx.MentionsOf(ctx, tenantA, f.Tdd.ID)
		var got []string
		for _, e := range m {
			got = append(got, fmt.Sprintf("%s/%d/%d", e.Skill, e.Card, e.Version))
		}
		want := fmt.Sprintf("[release/%d/0 release/0/1 x/%d/0 x/%d/0 x/0/1]", f.ReleaseCards[1], xc[0], xc[1])
		if err != nil || fmt.Sprint(got) != want {
			t.Errorf("mentions %v (%v), want %s", got, err, want)
		}
		return nil
	})
	// Equal positions are ordered by id; the category count leaves out deleted skills.
	tie := mkSkill(t, s, tenantA, "tie")
	var tids []skills.CardID
	write(t, s, func(ctx context.Context, tx *store.Tx) (err error) {
		var tree []store.CardWrite
		for i := range 40 {
			tree = append(tree, store.CardWrite{Card: store.Card{Title: fmt.Sprintf("t%d", i)}})
		}
		tids, err = tx.ReplaceCards(ctx, tenantA, tie.ID, tree)
		return err
	})
	// Rewriting the first card moves its row on Postgres: the order stays by id.
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		var changed []store.CardWrite
		for i := 0; i < len(tids); i += 2 {
			c, _ := tx.GetCard(ctx, tenantA, tids[i])
			c.Rev++
			changed = append(changed, store.CardWrite{Card: c})
		}
		_, err := tx.SaveCards(ctx, tenantA, tie.ID, changed, nil, nil)
		return err
	})
	read(t, s, func(ctx context.Context, tx *store.Tx) error {
		l, _ := tx.ListCards(ctx, tenantA, tie.ID)
		for i := range l {
			if len(l) != len(tids) || l[i].ID != tids[i] {
				t.Errorf("tie order broken at %d", i)
				break
			}
		}
		return nil
	})
	write(t, s, func(ctx context.Context, tx *store.Tx) error { return tx.SoftDeleteSkill(ctx, tenantA, tie.ID) })
	read(t, s, func(ctx context.Context, tx *store.Tx) error {
		c, err := tx.CategoryByID(ctx, tenantA, tie.CategoryID)
		if err != nil || c.Skills != 0 {
			t.Errorf("category count with a deleted skill: %+v %v", c, err)
		}
		l, _ := tx.ListCategories(ctx, tenantA)
		for _, c := range l {
			if c.Name == "cat-tie" && c.Skills != 0 {
				t.Errorf("ListCategories count: %+v", c)
			}
		}
		return nil
	})
}

func saveCardsUnderPastTheEnd(t *testing.T, s *store.Store) {
	a := mkSkill(t, s, tenantA, "a")
	ids := mkCards(t, s, tenantA, a.ID)
	fails(t, s, "changed card below a card that is not added", skills.ErrInvalid, func(ctx context.Context, tx *store.Tx) error {
		c, _ := tx.GetCard(ctx, tenantA, ids[1])
		_, err := tx.SaveCards(ctx, tenantA, a.ID, []store.CardWrite{{Card: c, Under: 1}}, nil, nil)
		return err
	})
	fails(t, s, "added card below a later card", skills.ErrInvalid, func(ctx context.Context, tx *store.Tx) error {
		_, err := tx.SaveCards(ctx, tenantA, a.ID, nil, nil, []store.CardWrite{{Card: store.Card{Title: "x"}, Under: 1}})
		return err
	})
	fails(t, s, "added card below itself", skills.ErrInvalid, func(ctx context.Context, tx *store.Tx) error {
		_, err := tx.SaveCards(ctx, tenantA, a.ID, nil, nil, []store.CardWrite{{Card: store.Card{Title: "y"}}, {Card: store.Card{Title: "x"}, Under: 3}})
		return err
	})
}

// A refused call leaves the old rows even when the caller goes on in the same
// transaction.
func refusedMentionCallChangesNothing(t *testing.T, s *store.Store) {
	a, b := mkSkill(t, s, tenantA, "a"), mkSkill(t, s, tenantA, "b")
	ids := mkCards(t, s, tenantA, a.ID)
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		if err := tx.SetDraftMentions(ctx, tenantA, ids[0], []skills.SkillID{b.ID}); err != nil {
			return err
		}
		if err := tx.SetDraftMentions(ctx, tenantA, ids[0], []skills.SkillID{b.ID, 777777}); !isErr(err, skills.ErrNotFound) {
			t.Errorf("draft: %v", err)
		}
		if m, _ := tx.MentionsOf(ctx, tenantA, b.ID); len(m) != 1 {
			t.Errorf("draft rows after a refused call: %+v", m)
		}
		if err := tx.InsertVersion(ctx, tenantA, store.Version{Skill: a.ID, Version: 1, Name: "a", Actor: "u"}, nil); err != nil {
			return err
		}
		a.PublishedVersion = 1
		if err := tx.UpdateSkillRow(ctx, tenantA, a); err != nil {
			return err
		}
		if err := tx.SetPublishedMentions(ctx, tenantA, a.ID, []skills.SkillID{b.ID}); err != nil {
			return err
		}
		if err := tx.SetPublishedMentions(ctx, tenantA, a.ID, []skills.SkillID{777777}); !isErr(err, skills.ErrNotFound) {
			t.Errorf("published: %v", err)
		}
		ms, _ := tx.MentionsOf(ctx, tenantA, b.ID)
		if len(ms) != 2 {
			t.Errorf("rows after refused calls: %+v", ms)
		}
		return nil
	})
}

// A refused set leaves the stored mentions as they were, even when the caller
// goes on in the same transaction: nothing is deleted before the ids are known
// to be good, and no good id of a refused list is written.
func refusedSetKeepsOldMentions(t *testing.T, s *store.Store) {
	a, b, c := mkSkill(t, s, tenantA, "a"), mkSkill(t, s, tenantA, "b"), mkSkill(t, s, tenantA, "c")
	gone, other := mkSkill(t, s, tenantA, "gone"), mkSkill(t, s, tenantB, "other")
	cards := mkCards(t, s, tenantA, a.ID)
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		if err := tx.InsertVersion(ctx, tenantA, store.Version{Skill: a.ID, Version: 1, Name: "a", Actor: "u"}, nil); err != nil {
			return err
		}
		a.PublishedVersion = 1
		if err := tx.UpdateSkillRow(ctx, tenantA, a); err != nil {
			return err
		}
		return tx.SoftDeleteSkill(ctx, tenantA, gone.ID)
	})
	bad := map[string][]skills.SkillID{
		"live and unknown":    {c.ID, 777777},
		"deleted":             {gone.ID},
		"live and deleted":    {c.ID, gone.ID},
		"of another tenant":   {other.ID},
		"live and foreign":    {c.ID, other.ID},
		"unknown, live first": {b.ID, c.ID, 777777},
	}
	for name, ids := range bad {
		write(t, s, func(ctx context.Context, tx *store.Tx) error {
			if err := tx.SetDraftMentions(ctx, tenantA, cards[0], []skills.SkillID{b.ID}); err != nil {
				return err
			}
			if err := tx.SetPublishedMentions(ctx, tenantA, a.ID, []skills.SkillID{b.ID}); err != nil {
				return err
			}
			if err := tx.SetDraftMentions(ctx, tenantA, cards[0], ids); !isErr(err, skills.ErrNotFound) {
				t.Errorf("%s: draft: %v", name, err)
			}
			if err := tx.SetPublishedMentions(ctx, tenantA, a.ID, ids); !isErr(err, skills.ErrNotFound) {
				t.Errorf("%s: published: %v", name, err)
			}
			mb, _ := tx.MentionsOf(ctx, tenantA, b.ID)
			mc, _ := tx.MentionsOf(ctx, tenantA, c.ID)
			if len(mb) != 2 || len(mc) != 0 {
				t.Errorf("%s: after the refused calls b is mentioned %d times (want 2: draft and published) and c %d (want 0)", name, len(mb), len(mc))
			}
			return nil
		})
	}
}

// Many siblings at one position keep id order; rewriting every other card moves
// its row on Postgres, so only an explicit tie-break keeps the order.
func manyTiedCardsKeepIDOrder(t *testing.T, s *store.Store) {
	sk := mkSkill(t, s, tenantA, "many")
	const n = 3000
	var ids []skills.CardID
	write(t, s, func(ctx context.Context, tx *store.Tx) (err error) {
		tree := make([]store.CardWrite, n)
		for i := range tree {
			tree[i] = store.CardWrite{Card: store.Card{Title: fmt.Sprintf("t%d", i)}}
		}
		ids, err = tx.ReplaceCards(ctx, tenantA, sk.ID, tree)
		return err
	})
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		var changed []store.CardWrite
		for i := 0; i < n; i += 2 {
			c, _ := tx.GetCard(ctx, tenantA, ids[i])
			c.Rev++
			changed = append(changed, store.CardWrite{Card: c})
		}
		_, err := tx.SaveCards(ctx, tenantA, sk.ID, changed, nil, nil)
		return err
	})
	read(t, s, func(ctx context.Context, tx *store.Tx) error {
		l, err := tx.ListCards(ctx, tenantA, sk.ID)
		if err != nil || len(l) != n {
			t.Fatalf("%d cards (%v)", len(l), err)
		}
		for i := range l {
			if l[i].ID != ids[i] {
				t.Fatalf("order broken at %d", i)
			}
		}
		return nil
	})
}

func replaceCardsForeignParent(t *testing.T, s *store.Store) {
	a, b := mkSkill(t, s, tenantA, "a"), mkSkill(t, s, tenantA, "b")
	bc := mkCards(t, s, tenantA, b.ID)
	fails(t, s, "replace with a parent of another skill", nil, func(ctx context.Context, tx *store.Tx) error {
		_, err := tx.ReplaceCards(ctx, tenantA, a.ID, []store.CardWrite{{Card: store.Card{Title: "x", Parent: bc[0]}}})
		return err
	})
	fails(t, s, "replace with a parent that does not exist", nil, func(ctx context.Context, tx *store.Tx) error {
		_, err := tx.ReplaceCards(ctx, tenantA, a.ID, []store.CardWrite{{Card: store.Card{Title: "x", Parent: 424242}}})
		return err
	})
}

// Mentions of a skill by others go with it when the store is asked to delete it.
func softDeleteClearsTargetSide(t *testing.T, s *store.Store) {
	a, b := mkSkill(t, s, tenantA, "a"), mkSkill(t, s, tenantA, "b")
	cards := mkCards(t, s, tenantA, a.ID)
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		if err := tx.InsertVersion(ctx, tenantA, store.Version{Skill: a.ID, Version: 1, Name: "a", Actor: "u"}, nil); err != nil {
			return err
		}
		a.PublishedVersion = 1
		if err := tx.UpdateSkillRow(ctx, tenantA, a); err != nil {
			return err
		}
		if err := tx.SetDraftMentions(ctx, tenantA, cards[0], []skills.SkillID{b.ID}); err != nil {
			return err
		}
		return tx.SetPublishedMentions(ctx, tenantA, a.ID, []skills.SkillID{b.ID})
	})
	write(t, s, func(ctx context.Context, tx *store.Tx) error { return tx.SoftDeleteSkill(ctx, tenantA, b.ID) })
	d := dump(t, s)
	if len(d["draft_mentions"]) != 0 || len(d["published_mentions"]) != 0 {
		t.Errorf("mention rows to the deleted skill remain: %d draft, %d published", len(d["draft_mentions"]), len(d["published_mentions"]))
	}
}

func mentionsOfFiltersAndOrder(t *testing.T, s *store.Store) {
	// Inserted in the order zz, mm, aa: the list is by name, not by id.
	cat := mkCategory(t, s, tenantA, "c")
	target := mkSkill(t, s, tenantA, "target")
	draft := map[string]skills.CardID{}
	var unpub store.Skill
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		for _, name := range []string{"zz", "mm", "aa"} {
			sk, err := tx.InsertSkill(ctx, tenantA, store.Skill{Name: name, CategoryID: cat, CreatedBy: "u"})
			if err != nil {
				return err
			}
			cs, err := tx.ReplaceCards(ctx, tenantA, sk.ID, []store.CardWrite{{Card: store.Card{Title: name}}})
			if err != nil {
				return err
			}
			draft[name] = cs[0]
			if err := tx.SetDraftMentions(ctx, tenantA, cs[0], []skills.SkillID{target.ID}); err != nil {
				return err
			}
			if name == "mm" {
				// mm is also published and mentions the target there.
				if err := tx.InsertVersion(ctx, tenantA, store.Version{Skill: sk.ID, Version: 1, Name: name, Actor: "u"}, nil); err != nil {
					return err
				}
				sk.PublishedVersion = 1
				if err := tx.UpdateSkillRow(ctx, tenantA, sk); err != nil {
					return err
				}
				if err := tx.SetPublishedMentions(ctx, tenantA, sk.ID, []skills.SkillID{target.ID}); err != nil {
					return err
				}
			}
		}
		// A skill with no published version whose stored published row must not count.
		var err error
		if unpub, err = tx.InsertSkill(ctx, tenantA, store.Skill{Name: "bb", CategoryID: cat, CreatedBy: "u"}); err != nil {
			return err
		}
		return tx.SetPublishedMentions(ctx, tenantA, unpub.ID, []skills.SkillID{target.ID})
	})
	read(t, s, func(ctx context.Context, tx *store.Tx) error {
		m, err := tx.MentionsOf(ctx, tenantA, target.ID)
		var got []string
		for _, e := range m {
			got = append(got, fmt.Sprintf("%s/%d", e.Skill, e.Version))
		}
		if want := "[aa/0 mm/0 mm/1 zz/0]"; err != nil || fmt.Sprint(got) != want {
			t.Errorf("mentions %v (%v), want %s", got, err, want)
		}
		for _, e := range m {
			if e.Version == 0 && (e.Card != draft[e.Skill] || e.CardTitle != e.Skill) {
				t.Errorf("draft mention %+v", e)
			}
		}
		return nil
	})
}

// The delete event is the latest skill_deleted one, whatever happened after it.
func listDeletedUsesDeleteEvent(t *testing.T, s *store.Store) {
	f := Fill(t, s, tenantA)
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		for _, e := range []store.NewEvent{
			{Skill: f.Gone.ID, Action: "skill_updated", Actor: "eve", ActorName: "Eve", Data: []byte(`{"name":"renamed","category":"nope"}`)},
			{Skill: f.Gone.ID, Action: "published", Actor: "eve", ActorName: "Eve"},
		} {
			if _, err := tx.InsertEvent(ctx, tenantA, e); err != nil {
				return err
			}
		}
		return nil
	})
	read(t, s, func(ctx context.Context, tx *store.Tx) error {
		dl, err := tx.ListDeletedSkills(ctx, tenantA)
		if err != nil || len(dl) != 1 || dl[0].By != "agents" || dl[0].Name != "gone" || dl[0].Category != "git" || dl[0].Agent != "implementor" {
			t.Errorf("deleted: %+v %v", dl, err)
		}
		return nil
	})
}

func deletedSkillFilesAreInert(t *testing.T, s *store.Store) {
	f := Fill(t, s, tenantA)
	write(t, s, func(ctx context.Context, tx *store.Tx) error { return tx.SoftDeleteSkill(ctx, tenantA, f.Release.ID) })
	fails(t, s, "delete of a file of a deleted skill", skills.ErrNotFound, func(ctx context.Context, tx *store.Tx) error {
		return tx.DeleteDraftFile(ctx, tenantA, f.Release.ID, "scripts/run.sh")
	})
	read(t, s, func(ctx context.Context, tx *store.Tx) error {
		if l, err := tx.VersionFiles(ctx, tenantA, f.Release.ID, 1); err != nil || len(l) != 0 {
			t.Errorf("version files of a deleted skill: %+v %v", l, err)
		}
		return nil
	})
	if d := dump(t, s); len(rowsOf(d, "draft_files", "a")) != 1 || len(rowsOf(d, "version_files", "a")) != 1 {
		t.Errorf("the files of the deleted skill changed")
	}
}

// A category whose only skills are deleted can go.
func categoryOfDeletedSkill(t *testing.T, s *store.Store) {
	a := mkSkill(t, s, tenantA, "a")
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		if ok, err := tx.DeleteCategory(ctx, tenantA, a.CategoryID, 1); ok || err != nil {
			t.Errorf("category in use: %v %v", ok, err)
		}
		if err := tx.SoftDeleteSkill(ctx, tenantA, a.ID); err != nil {
			return err
		}
		c, _ := tx.CategoryByID(ctx, tenantA, a.CategoryID)
		if c.Skills != 0 {
			t.Errorf("count with a deleted skill: %d", c.Skills)
		}
		if ok, err := tx.DeleteCategory(ctx, tenantA, a.CategoryID, 1); !ok || err != nil {
			t.Errorf("category of a deleted skill: %v %v", ok, err)
		}
		return nil
	})
}

func searchOrder(t *testing.T, s *store.Store) {
	cat := mkCategory(t, s, tenantA, "c")
	write(t, s, func(ctx context.Context, tx *store.Tx) error {
		for _, name := range []string{"skill-c", "skill-a", "skill-d", "skill-b"} {
			if _, err := tx.InsertSkill(ctx, tenantA, store.Skill{Name: name, CategoryID: cat, CreatedBy: "u"}); err != nil {
				return err
			}
		}
		return nil
	})
	read(t, s, func(ctx context.Context, tx *store.Tx) error {
		l, err := tx.SearchSkills(ctx, tenantA, "skill", 0, false)
		var got []string
		for _, sk := range l {
			got = append(got, sk.Name)
		}
		if err != nil || strings.Join(got, ",") != "skill-a,skill-b,skill-c,skill-d" {
			t.Errorf("order %v (%v)", got, err)
		}
		if l, _ := tx.SearchSkills(ctx, tenantA, "skill", 2, false); len(l) != 2 || l[0].Name != "skill-a" || l[1].Name != "skill-b" {
			t.Errorf("limited: %+v", l)
		}
		return nil
	})
}
