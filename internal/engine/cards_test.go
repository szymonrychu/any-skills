package engine_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/skillmd"
	"github.com/szymonrychu/any-skills/internal/skills"
)

const outlineText = "# A\n\nIntro.\n\n## One\n\nBody one.\n\n## Two\n\nBody two.\n\n### Deep\n\nBody deep.\n"

func draftOf(t *testing.T, e *engine.Engine, name string) skills.Draft {
	t.Helper()
	return must(e.GetDraft(t.Context(), writer(), name))
}

func textOf(t *testing.T, e *engine.Engine, name string) string {
	t.Helper()
	return string(must(e.DraftFile(t.Context(), writer(), name, "SKILL.md")).Content)
}

func cardTitled(t *testing.T, d skills.Draft, title string) skills.Card {
	t.Helper()
	for _, c := range d.Cards {
		if c.Title == title {
			return c
		}
	}
	t.Fatalf("no card %q in %+v", title, d.Cards)
	return skills.Card{}
}

func revs(d skills.Draft) map[string]int {
	out := map[string]int{}
	for _, c := range d.Cards {
		out[c.Title] = c.Rev
	}
	return out
}

func TestImportThenExportIsIdentical(t *testing.T) {
	defer guard(t)
	paths, err := filepath.Glob("../skillmd/testdata/roundtrip/*.md")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no fixtures: %v", err)
	}
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		ok(t, errOf(e.CreateCategory(ctx, w, "git")))
		n := 0
		for _, path := range paths {
			raw, err := os.ReadFile(path)
			ok(t, err)
			src := string(raw)
			h, err := skillmd.ReadHeader(mustParse(t, src).Header)
			if err != nil || !h.Found || !h.HasName || h.Description == "" || !skills.ValidSkillName(h.Name) {
				continue // the header cases of Task 3 that are not an importable file
			}
			name := h.Name
			if _, err := e.GetDraft(ctx, w, name); err != nil {
				must(e.CreateSkill(ctx, w, skills.SkillInput{Name: name, Description: "d", Category: "git"}))
			}
			d := draftOf(t, e, name)
			if _, err := e.ImportOutline(ctx, w, name, "SKILL.md", src, d.DraftRev); err != nil {
				t.Errorf("%s: %v", filepath.Base(path), err)
				continue
			}
			if got := textOf(t, e, name); got != src {
				t.Errorf("%s: exported %q, want %q", filepath.Base(path), got, src)
			}
			n++
		}
		if n < 5 {
			t.Fatalf("only %d fixtures were importable", n)
		}
	})
}

func errOf[T any](_ T, err error) error { return err }

func mustParse(t *testing.T, src string) skillmd.Doc {
	t.Helper()
	d, err := skillmd.Parse(src, "x")
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestImportRefusals(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		d := mk(t, e, "b", "git", outlineText)
		before := textOf(t, e, "b")
		imp := func(file, md string, rev int) error {
			_, err := e.ImportOutline(ctx, w, "b", file, md, rev)
			return err
		}
		wantText(t, imp("skill.zip", "# x\n", d.DraftRev), skills.ErrInvalid, "only markdown files (.md or .markdown) can be imported, not skill.zip")
		wantText(t, imp("SKILL.txt", "# x\n", d.DraftRev), skills.ErrInvalid, "only markdown files (.md or .markdown) can be imported, not SKILL.txt")
		for name, md := range map[string]string{
			"utf8": "# x\n\xff\n", "nul": "# x\n\x00\n", "big": strings.Repeat("a", skills.MaxMarkdown+1),
		} {
			if err := imp("SKILL.md", md, d.DraftRev); !errors.Is(err, skills.ErrInvalid) {
				t.Errorf("%s: %v", name, err)
			}
		}
		if err := imp("SKILL.md", "---\nname: [b\ndescription: x\n---\n# x\n", d.DraftRev); !errors.Is(err, skills.ErrInvalid) {
			t.Errorf("broken yaml: %v", err)
		}
		wantText(t, imp("SKILL.md", "---\nname: a\ndescription: x\n---\n# x\n", d.DraftRev), skills.ErrInvalid, `the file names the skill "a", this is "b"`)
		err := imp("SKILL.md", "# x\n", d.DraftRev+5)
		var stale *skills.StaleError
		if !errors.As(err, &stale) || stale.Text != before {
			t.Errorf("stale draft: %v", err)
		}
		if got := must(e.GetDraft(ctx, w, "b")); got.DraftRev != d.DraftRev || textOf(t, e, "b") != before {
			t.Errorf("a refused import changed the draft")
		}
		if !errors.Is(imp("SKILL.md", "# x\n", 0), skills.ErrInvalid) {
			t.Errorf("no revision")
		}
	})
}

func TestImportWithoutHeader(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		d := mk(t, e, "b", "git", "")
		got := must(e.ImportOutline(ctx, w, "b", "notes.markdown", "# Notes\n\nText.\n", d.DraftRev))
		if want := "---\nname: b\ndescription: About b\n---\n\n# Notes\n\nText.\n"; textOf(t, e, "b") != want {
			t.Errorf("text %q", textOf(t, e, "b"))
		}
		if got.DraftRev != d.DraftRev+1 || !got.Changed {
			t.Errorf("draft %+v", got.SkillSummary)
		}
		// A header with a description gives the skill that description.
		got = must(e.ImportOutline(ctx, w, "b", "SKILL.md", "---\nname: b\ndescription: Other text\n---\n# N\n", got.DraftRev))
		if got.Description != "Other text" {
			t.Errorf("description %q", got.Description)
		}
		// A description that changes raises the skill revision: a stale update is refused.
		sk := draftOf(t, e, "b")
		imp := must(e.ImportOutline(ctx, w, "b", "SKILL.md", "---\nname: b\ndescription: Third text\n---\n# N\n", sk.DraftRev))
		if imp.Rev != sk.Rev+1 {
			t.Errorf("rev %d, was %d", imp.Rev, sk.Rev)
		}
		_, err := e.UpdateSkill(ctx, w, "b", skills.SkillPatch{Rev: sk.Rev, Trigger: ptr("x")})
		wantErr(t, err, skills.ErrConflict)
		if evs := eventsOf(t, e, "outline_imported"); len(evs) == 0 || !strings.Contains(string(evs[0].Data), `"description_changed":true`) {
			t.Errorf("events %+v", evs)
		}
		// A byte order mark on a file without a header is kept.
		bomText := "\ufeff# Notes\n"
		must(e.ImportOutline(ctx, w, "b", "SKILL.md", bomText, imp.DraftRev))
		if got := textOf(t, e, "b"); !strings.HasPrefix(got, "\ufeff---\nname: b\n") || !strings.HasSuffix(got, "---\n\n# Notes\n") {
			t.Errorf("text %q", got)
		}
		// A skill without a description cannot take a file without one.
		ok(t, e.ClearDescriptionForTest(ctx, w, "b"))
		wantText(t, errOf(e.ImportOutline(ctx, w, "b", "SKILL.md", "# N\n", rev(t, e, "b"))), skills.ErrInvalid,
			"the file has no description: add a header with name and description, or give the skill a description first")
	})
}

func TestTwoSavesFromOneRevision(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		d := mk(t, e, "a", "git", outlineText)
		one := cardTitled(t, d, "One")
		must(e.UpdateCard(ctx, w, one.ID, skills.CardPatch{Rev: one.Rev, Body: ptr("First save.")}))
		_, err := e.UpdateCard(ctx, w, one.ID, skills.CardPatch{Rev: one.Rev, Body: ptr("Second save.")})
		wantText(t, err, skills.ErrConflict, fmt.Sprintf("card %d changed since revision %d (now %d), so nothing was saved. Current text:\n\n# One\n\nFirst save.", one.ID, one.Rev, one.Rev+1))
		if !strings.Contains(textOf(t, e, "a"), "First save.") || strings.Contains(textOf(t, e, "a"), "Second save.") {
			t.Errorf("text %q", textOf(t, e, "a"))
		}
		var stale *skills.StaleError
		if !errors.As(err, &stale) || stale.Title != "One" || stale.Text != "First save." {
			t.Errorf("stale %+v", stale)
		}
		for name, call := range map[string]func() error{
			"move": func() error {
				_, err := e.MoveCard(ctx, w, one.ID, skills.CardMove{Rev: one.Rev, Parent: d.Cards[0].ID})
				return err
			},
			"split":   func() error { _, err := e.SplitCard(ctx, w, one.ID, one.Rev, 2, "x"); return err },
			"join":    func() error { _, err := e.JoinCard(ctx, w, cardTitled(t, d, "Two").ID, 99); return err },
			"explode": func() error { _, err := e.ExplodeCard(ctx, w, one.ID, one.Rev); return err },
			"delete":  func() error { return e.DeleteCard(ctx, w, one.ID, one.Rev) },
		} {
			if !errors.Is(call(), skills.ErrConflict) {
				t.Errorf("%s with a stale revision", name)
			}
		}
		if got := textOf(t, e, "a"); !strings.Contains(got, "## One") {
			t.Errorf("a refused call changed the text: %q", got)
		}
	})
}

func TestUnclosedFenceIsRefused(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		d := mk(t, e, "a", "git", outlineText)
		one := cardTitled(t, d, "One")
		const swallow = "this text leaves a code block or an HTML comment open, so the cards after it would disappear; close it first"
		_, err := e.UpdateCard(ctx, w, one.ID, skills.CardPatch{Rev: one.Rev, Body: ptr("Text\n\n```\ncode")})
		wantText(t, err, skills.ErrInvalid, swallow)
		_, err = e.AddCard(ctx, w, "a", skills.CardInput{Parent: one.ID, Title: "New", Body: "<!-- open"})
		wantText(t, err, skills.ErrInvalid, swallow)
		_, err = e.AddCardTree(ctx, w, "a", one.ID, []skills.CardNode{{Title: "N", Body: "ok"}, {Title: "M", Body: "```\nx"}})
		wantText(t, err, skills.ErrInvalid, swallow)
		// Split: the cut starts a line inside a block that the first part opens.
		must(e.UpdateCard(ctx, w, one.ID, skills.CardPatch{Rev: one.Rev, Body: ptr("Intro\n\n```\ncode\n```\n\nafter")}))
		one = cardTitled(t, draftOf(t, e, "a"), "One")
		before, rv := textOf(t, e, "a"), draftOf(t, e, "a").DraftRev
		_, err = e.SplitCard(ctx, w, one.ID, one.Rev, 12, "Cut") // inside the code block
		if !errors.Is(err, skills.ErrInvalid) {
			t.Errorf("split inside a block: %v", err)
		}
		if got := textOf(t, e, "a"); got != before || draftOf(t, e, "a").DraftRev != rv {
			t.Errorf("a refusal changed the draft")
		}
		// Move and join: the last card ends in an open block, which is harmless
		// there and swallows what follows anywhere else.
		d2 := mk(t, e, "c", "git", "# C\n\n## One\n\nx\n\n### Child\n\nc\n\n## Open\n\n```\nopen\n")
		open := cardTitled(t, d2, "Open")
		before = textOf(t, e, "c")
		_, err = e.MoveCard(ctx, w, open.ID, skills.CardMove{Rev: open.Rev, Parent: d2.Cards[0].ID, Position: ptr(0)})
		wantText(t, err, skills.ErrInvalid, swallow)
		_, err = e.JoinCard(ctx, w, open.ID, open.Rev)
		wantText(t, err, skills.ErrInvalid, swallow)
		if textOf(t, e, "c") != before {
			t.Errorf("a refusal changed the text")
		}
	})
}

func TestBrowserLineEndings(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		src := "# A\r\n\r\n## Crlf\r\n\r\nline one\r\nline two\r\n\r\n## Mixed\r\n\r\nfirst\nsecond\r\nthird\n\r\n"
		d := mk(t, e, "a", "git", "")
		must(e.ImportOutline(ctx, w, "a", "SKILL.md", "---\nname: a\ndescription: About a\n---\n"+src, d.DraftRev))
		before, rv := textOf(t, e, "a"), draftOf(t, e, "a")
		for _, title := range []string{"Crlf", "Mixed"} {
			c := cardTitled(t, rv, title)
			for _, body := range []string{c.Body, strings.ReplaceAll(strings.ReplaceAll(c.Body, "\r\n", "\n"), "\n", "\r\n"), strings.ReplaceAll(c.Body, "\r\n", "\n")} {
				got := must(e.UpdateCard(ctx, w, c.ID, skills.CardPatch{Rev: c.Rev, Body: &body}))
				if got.Rev != c.Rev {
					t.Errorf("%s: saving the same text with other line endings changed the revision", title)
				}
				if text := textOf(t, e, "a"); text != before {
					t.Errorf("%s: bytes changed: %q", title, text)
				}
			}
		}
		if after := draftOf(t, e, "a"); after.DraftRev != rv.DraftRev {
			t.Errorf("draft revision %d, was %d", after.DraftRev, rv.DraftRev)
		}
	})
}

func TestUntouchedCardsKeepRevision(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		d := mk(t, e, "a", "git", outlineText)
		was := revs(d)
		one := cardTitled(t, d, "One")
		must(e.UpdateCard(ctx, w, one.ID, skills.CardPatch{Rev: one.Rev, Body: ptr("Changed.")}))
		now := revs(draftOf(t, e, "a"))
		for title, r := range now {
			if title == "One" {
				if r != was[title]+1 {
					t.Errorf("One: %d, was %d", r, was[title])
				}
			} else if r != was[title] {
				t.Errorf("%s: %d, was %d", title, r, was[title])
			}
		}
		// Moving Two (with Deep) under One first: One's place did not change,
		// Two and its branch moved, the card that was behind Two's old place is none.
		d = draftOf(t, e, "a")
		two, root := cardTitled(t, d, "Two"), cardTitled(t, d, "A")
		was = revs(d)
		must(e.MoveCard(ctx, w, two.ID, skills.CardMove{Rev: two.Rev, Parent: root.ID, Position: ptr(0)}))
		d = draftOf(t, e, "a")
		now = revs(d)
		if now["Two"] != was["Two"]+1 || now["One"] != was["One"]+1 {
			t.Errorf("Two and One changed place: %v then %v", was, now)
		}
		if now["A"] != was["A"] || now["Deep"] != was["Deep"] {
			t.Errorf("A and Deep did not change: %v then %v", was, now)
		}
		if got := textOf(t, e, "a"); !strings.Contains(got, "## Two\n\nBody two.\n\n### Deep\n\nBody deep.\n## One") {
			t.Errorf("text %q", got)
		}
	})
}

func TestCardTreeLimit(t *testing.T) {
	defer guard(t)
	tree := func(n int) []skills.CardNode {
		out := make([]skills.CardNode, 0, n)
		for i := range n {
			out = append(out, skills.CardNode{Title: fmt.Sprintf("Card %d", i), Body: "text"})
		}
		return out
	}
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		mk(t, e, "a", "git", "# A\n")
		root := draftOf(t, e, "a").Cards[0].ID
		_, err := e.AddCardTree(ctx, w, "a", root, tree(501))
		if !errors.Is(err, skills.ErrInvalid) {
			t.Errorf("501: %v", err)
		}
		if n := len(draftOf(t, e, "a").Cards); n != 1 {
			t.Errorf("a refused tree left %d cards", n)
		}
		got := must(e.AddCardTree(ctx, w, "a", root, tree(500)))
		if len(got) != 500 || len(draftOf(t, e, "a").Cards) != 501 {
			t.Errorf("500 cards: %d", len(got))
		}
		// A bad node in the middle: all or nothing.
		bad := append(tree(3), skills.CardNode{Title: "x\ny"})
		wantText(t, errOf(e.AddCardTree(ctx, w, "a", root, bad)), skills.ErrInvalid, "a card title is one line of 1 to 200 characters")
		if n := len(draftOf(t, e, "a").Cards); n != 501 {
			t.Errorf("cards %d", n)
		}
	})
}

func TestAddCardTreeNestsAndMatchesAddCard(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	ctx, w := t.Context(), writer()
	mk(t, e, "a", "git", "# A\n")
	mk(t, e, "b", "git", "# A\n")
	root := func(name string) skills.CardID { return draftOf(t, e, name).Cards[0].ID }
	got := must(e.AddCardTree(ctx, w, "a", root("a"), []skills.CardNode{{Title: "One", Body: "x", Children: []skills.CardNode{{Title: "Sub", Body: "y"}}}}))
	if len(got) != 2 || got[1].Parent != got[0].ID || got[1].Depth != 3 {
		t.Errorf("cards %+v", got)
	}
	must(e.AddCard(ctx, w, "b", skills.CardInput{Parent: root("b"), Title: "One", Body: "x"}))
	one := cardTitled(t, draftOf(t, e, "b"), "One")
	must(e.AddCard(ctx, w, "b", skills.CardInput{Parent: one.ID, Title: "Sub", Body: "y"}))
	strip := func(s string) string { return s[strings.Index(s, "# A"):] }
	if strip(textOf(t, e, "a")) != strip(textOf(t, e, "b")) {
		t.Errorf("tree %q, cards %q", textOf(t, e, "a"), textOf(t, e, "b"))
	}
	// Several top cards go in as siblings, in order.
	must(e.AddCardTree(ctx, w, "a", root("a"), []skills.CardNode{{Title: "P", Body: "p"}, {Title: "Q", Body: "q"}}))
	if got := textOf(t, e, "a"); !strings.HasSuffix(got, "## P\n\np\n\n## Q\n\nq\n") {
		t.Errorf("text %q", got)
	}
}

func TestCardEventsNameTheAgent(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	ctx := t.Context()
	agent := writer()
	agent.Agent, agent.Name = "implementor", "agents"
	mk(t, e, "a", "git", outlineText)
	d := draftOf(t, e, "a")
	one, two := cardTitled(t, d, "One"), cardTitled(t, d, "Two")
	added := must(e.AddCard(ctx, agent, "a", skills.CardInput{Parent: one.ID, Title: "New", Body: "x"}))
	upd := must(e.UpdateCard(ctx, agent, one.ID, skills.CardPatch{Rev: one.Rev, Body: ptr("Longer body text.")}))
	moved := must(e.MoveCard(ctx, agent, two.ID, skills.CardMove{Rev: two.Rev, Parent: one.ID}))
	parts := must(e.SplitCard(ctx, agent, upd.ID, upd.Rev, 7, "Part"))
	joined := must(e.JoinCard(ctx, agent, parts[1].ID, parts[1].Rev))
	ok(t, e.DeleteCard(ctx, agent, added.ID, cardTitled(t, draftOf(t, e, "a"), "New").Rev))
	_ = moved
	_ = joined
	body := must(e.UpdateCard(ctx, agent, cardTitled(t, draftOf(t, e, "a"), "Two").ID, skills.CardPatch{Rev: cardTitled(t, draftOf(t, e, "a"), "Two").Rev, Body: ptr("x\n\n#### H\n\nin")}))
	must(e.ExplodeCard(ctx, agent, body.ID, body.Rev))
	for _, action := range []string{"card_added", "card_updated", "card_moved", "card_split", "card_joined", "card_deleted", "card_exploded"} {
		evs := eventsOf(t, e, action)
		if len(evs) == 0 {
			t.Errorf("no %s event", action)
			continue
		}
		if evs[0].Agent != "implementor" || evs[0].ActorName != "agents" || evs[0].Skill != "a" {
			t.Errorf("%s: %+v", action, evs[0])
		}
	}
}

func TestSplitJoinRefusals(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		d := mk(t, e, "a", "git", outlineText)
		top, one := cardTitled(t, d, "A"), cardTitled(t, d, "One")
		before := textOf(t, e, "a")
		for name, err := range map[string]error{
			"join of a first child": errOf(e.JoinCard(ctx, w, one.ID, one.Rev)),
			"join of the top card":  errOf(e.JoinCard(ctx, w, top.ID, top.Rev)),
			"split of the top card": errOf(e.SplitCard(ctx, w, top.ID, top.Rev, 3, "x")),
			"cut at the start":      errOf(e.SplitCard(ctx, w, one.ID, one.Rev, 0, "x")),
			"cut at the end":        errOf(e.SplitCard(ctx, w, one.ID, one.Rev, len("Body one."), "x")),
			"cut beyond":            errOf(e.SplitCard(ctx, w, one.ID, one.Rev, 99, "x")),
			"explode, no headings":  errOf(e.ExplodeCard(ctx, w, one.ID, one.Rev)),
			"delete the top card":   e.DeleteCard(ctx, w, top.ID, top.Rev),
			"move the top card":     errOf(e.MoveCard(ctx, w, top.ID, skills.CardMove{Rev: top.Rev, Parent: one.ID})),
			"move under itself":     errOf(e.MoveCard(ctx, w, cardTitled(t, d, "Two").ID, skills.CardMove{Rev: cardTitled(t, d, "Two").Rev, Parent: cardTitled(t, d, "Deep").ID})),
			"split, bad title":      errOf(e.SplitCard(ctx, w, one.ID, one.Rev, 4, "")),
		} {
			var r *skills.Refusal
			if !errors.As(err, &r) || !errors.Is(err, skills.ErrInvalid) || r.Text == "" || strings.HasPrefix(r.Text, "invalid input") {
				t.Errorf("%s: %#v", name, err)
			}
		}
		wantText(t, errOf(e.SplitCard(ctx, w, one.ID, one.Rev, 4, "a\nb")), skills.ErrInvalid, "a card title is one line of 1 to 200 characters")
		if textOf(t, e, "a") != before {
			t.Errorf("a refusal changed the text")
		}
	})
}

func TestCardTitleRule(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	ctx, w := t.Context(), writer()
	d := mk(t, e, "a", "git", outlineText)
	one := cardTitled(t, d, "One")
	const rule = "a card title is one line of 1 to 200 characters"
	for _, title := range []string{"", "   ", "a\nb", "a\r\nb", strings.Repeat("x", 201)} {
		wantText(t, errOf(e.AddCard(ctx, w, "a", skills.CardInput{Title: title})), skills.ErrInvalid, rule)
		wantText(t, errOf(e.UpdateCard(ctx, w, one.ID, skills.CardPatch{Rev: one.Rev, Title: ptr(title)})), skills.ErrInvalid, rule)
	}
	ok(t, errOf(e.AddCard(ctx, w, "a", skills.CardInput{Title: strings.Repeat("x", 200)})))
}

func TestCardsNestAtMostSixLevels(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	ctx, w := t.Context(), writer()
	mk(t, e, "a", "git", "# A\n")
	parent := draftOf(t, e, "a").Cards[0].ID
	for i := 2; i <= 6; i++ {
		parent = must(e.AddCard(ctx, w, "a", skills.CardInput{Parent: parent, Title: fmt.Sprintf("L%d", i)})).ID
	}
	before := textOf(t, e, "a")
	wantText(t, errOf(e.AddCard(ctx, w, "a", skills.CardInput{Parent: parent, Title: "L7"})), skills.ErrInvalid, "cards nest at most six heading levels deep")
	wantText(t, errOf(e.AddCardTree(ctx, w, "a", parent, []skills.CardNode{{Title: "L7"}})), skills.ErrInvalid, "cards nest at most six heading levels deep")
	if textOf(t, e, "a") != before {
		t.Errorf("text changed")
	}
	// Two cards at level 6 go in under a level 5 card: the batch check sees
	// them one level too deep, the answer is still the exact one.
	two := must(e.AddCardTree(ctx, w, "a", cardTitled(t, draftOf(t, e, "a"), "L5").ID, []skills.CardNode{{Title: "P"}, {Title: "Q"}}))
	if len(two) != 2 || two[0].Depth != 6 {
		t.Errorf("cards %+v", two)
	}
	wantText(t, errOf(e.AddCardTree(ctx, w, "a", parent, []skills.CardNode{{Title: "R"}, {Title: "S"}})), skills.ErrInvalid, "cards nest at most six heading levels deep")
}

func TestCardOperationsOnDeletedSkill(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		d := mk(t, e, "a", "git", outlineText)
		one := cardTitled(t, d, "One")
		ok(t, e.DeleteSkill(ctx, w, "a", d.Rev))
		_, _, err := e.GetCard(ctx, w, one.ID)
		if !errors.Is(err, skills.ErrNotFound) {
			t.Errorf("GetCard: %v", err)
		}
		if _, err := e.UpdateCard(ctx, w, one.ID, skills.CardPatch{Rev: one.Rev, Body: ptr("x")}); !errors.Is(err, skills.ErrNotFound) {
			t.Errorf("UpdateCard: %v", err)
		}
		for name, err := range map[string]error{
			"MoveCard":    errOf(e.MoveCard(ctx, w, one.ID, skills.CardMove{Rev: one.Rev, Parent: d.Cards[0].ID})),
			"SplitCard":   errOf(e.SplitCard(ctx, w, one.ID, one.Rev, 2, "x")),
			"JoinCard":    errOf(e.JoinCard(ctx, w, one.ID, one.Rev)),
			"ExplodeCard": errOf(e.ExplodeCard(ctx, w, one.ID, one.Rev)),
			"DeleteCard":  e.DeleteCard(ctx, w, one.ID, one.Rev),
			"AddCard":     errOf(e.AddCard(ctx, w, "a", skills.CardInput{Title: "x"})),
			"AddCardTree": errOf(e.AddCardTree(ctx, w, "a", 0, []skills.CardNode{{Title: "x"}})),
			"Import":      errOf(e.ImportOutline(ctx, w, "a", "SKILL.md", "# x\n", d.DraftRev)),
		} {
			if !errors.Is(err, skills.ErrNotFound) {
				t.Errorf("%s: %v", name, err)
			}
		}
	})
}

func TestCardsOfAnotherTenantAreNotFound(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	ctx := t.Context()
	d := mk(t, e, "a", "git", outlineText)
	one := cardTitled(t, d, "One")
	other := who(tenantB, "w")
	_, _, err := e.GetCard(ctx, other, one.ID)
	wantErr(t, err, skills.ErrNotFound)
	wantErr(t, errOf(e.UpdateCard(ctx, other, one.ID, skills.CardPatch{Rev: one.Rev, Body: ptr("x")})), skills.ErrNotFound)
	wantErr(t, errOf(e.AddCard(ctx, other, "a", skills.CardInput{Title: "x"})), skills.ErrNotFound)
}

func TestCardMentions(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		mk(t, e, "git-workflow", "git", "# G\n")
		mk(t, e, "release", "git", "# R\n")
		d := mk(t, e, "a", "git", outlineText)
		one := cardTitled(t, d, "One")
		// Stored as a reference: the other skill is mentioned, and cannot go.
		c := must(e.UpdateCard(ctx, w, one.ID, skills.CardPatch{Rev: one.Rev, Body: ptr("See [[skill:git-workflow]] and `[[skill:release]]` here.")}))
		if c.Body != "See [[skill:git-workflow]] and `[[skill:release]]` here." || len(c.Mentions) != 1 || c.Mentions[0] != "git-workflow" {
			t.Errorf("card %+v", c)
		}
		gw := must(e.GetDraft(ctx, w, "git-workflow"))
		if len(gw.MentionedBy) != 1 || gw.MentionedBy[0].Skill != "a" || gw.MentionedBy[0].CardTitle != "One" {
			t.Errorf("mentioned by %+v", gw.MentionedBy)
		}
		var m *skills.MentionedError
		if err := e.DeleteSkill(ctx, w, "git-workflow", gw.Rev); !errors.As(err, &m) {
			t.Errorf("delete: %v", err)
		}
		// Unknown skills are refused with the valid names, by every method.
		const unknown = `no skill is named "git-workflw"; valid names: a, git-workflow, release`
		bad := "[[skill:git-workflw]]"
		rv := draftOf(t, e, "a").DraftRev
		for name, err := range map[string]error{
			"UpdateCard body":  errOf(e.UpdateCard(ctx, w, c.ID, skills.CardPatch{Rev: c.Rev, Body: &bad})),
			"UpdateCard title": errOf(e.UpdateCard(ctx, w, c.ID, skills.CardPatch{Rev: c.Rev, Title: &bad})),
			"AddCard":          errOf(e.AddCard(ctx, w, "a", skills.CardInput{Title: "x", Body: bad})),
			"AddCardTree":      errOf(e.AddCardTree(ctx, w, "a", 0, []skills.CardNode{{Title: "x", Children: []skills.CardNode{{Title: "y", Body: bad}}}})),
		} {
			wantText(t, err, skills.ErrNotFound, unknown)
			var u *skills.UnknownSkillError
			if !errors.As(err, &u) || u.Name != "git-workflw" {
				t.Errorf("%s: %#v", name, err)
			}
		}
		wantErr(t, errOf(e.UpdateCard(ctx, w, c.ID, skills.CardPatch{Rev: c.Rev, Body: ptr("[[skill:@12]]")})), skills.ErrInvalid)
		if draftOf(t, e, "a").DraftRev != rv {
			t.Errorf("a refused call changed the draft")
		}
		// Taking the mention out frees the skill; a mention in a new card and in a
		// title is found too.
		c = must(e.UpdateCard(ctx, w, c.ID, skills.CardPatch{Rev: c.Rev, Body: ptr("No mention.")}))
		if got := must(e.GetDraft(ctx, w, "git-workflow")); len(got.MentionedBy) != 0 {
			t.Errorf("mentioned by %+v", got.MentionedBy)
		}
		must(e.AddCard(ctx, w, "a", skills.CardInput{Title: "Use [[skill:release]]", Body: "x"}))
		if got := must(e.GetDraft(ctx, w, "release")); len(got.MentionedBy) != 1 {
			t.Errorf("mentioned by %+v", got.MentionedBy)
		}
		// A split keeps the mention of the part that holds it; a join gives the
		// text with the mention to the card before.
		c = must(e.UpdateCard(ctx, w, c.ID, skills.CardPatch{Rev: c.Rev, Body: ptr("Before [[skill:git-workflow]] after, and more text.")}))
		parts := must(e.SplitCard(ctx, w, c.ID, c.Rev, 36, "Rest")) // after the mention
		if len(parts[0].Mentions) != 1 || len(parts[1].Mentions) != 0 || parts[0].Body != "Before [[skill:git-workflow]] after," {
			t.Errorf("parts %+v", parts)
		}
		if _, err := e.SplitCard(ctx, w, parts[0].ID, parts[0].Rev, 10, "In"); !errors.Is(err, skills.ErrInvalid) { // inside the reference
			t.Errorf("a cut inside a reference: %v", err)
		}
		j := must(e.JoinCard(ctx, w, parts[1].ID, parts[1].Rev))
		if len(j.Mentions) != 1 {
			t.Errorf("joined %+v", j)
		}
		if got := must(e.GetDraft(ctx, w, "git-workflow")); len(got.MentionedBy) != 1 {
			t.Errorf("mentioned by %+v", got.MentionedBy)
		}
	})
}

func TestExplodeKeepsTextAndMakesCards(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	ctx, w := t.Context(), writer()
	d := mk(t, e, "a", "git", "# A\n\n## Big\n\nIntro.\n\n### Part 1\n\none\n\n### Part 2\n\ntwo\n")
	// The text under Big is parsed already; put headings into a body instead.
	big := cardTitled(t, d, "Big")
	body := must(e.UpdateCard(ctx, w, cardTitled(t, d, "Part 2").ID, skills.CardPatch{Rev: cardTitled(t, d, "Part 2").Rev, Body: ptr("two\n\n#### Inner\n\nin")}))
	before := textOf(t, e, "a")
	made := must(e.ExplodeCard(ctx, w, body.ID, body.Rev))
	if len(made) != 1 || made[0].Title != "Inner" || made[0].Depth != 4 || made[0].Parent != body.ID {
		t.Errorf("made %+v", made)
	}
	if textOf(t, e, "a") != before {
		t.Errorf("explode changed the text")
	}
	_ = big
	if got := must(e.GetDraft(ctx, w, "a")); len(got.Cards) != 5 {
		t.Errorf("cards %d", len(got.Cards))
	}
	gc, name := must2(e.GetCard(ctx, w, made[0].ID))
	if name != "a" || gc.Title != "Inner" || gc.Body != "in" || gc.Depth != 4 {
		t.Errorf("GetCard %+v %s", gc, name)
	}
}

func must2(c skills.Card, name string, err error) (skills.Card, string) {
	if err != nil {
		panic(failure{err})
	}
	return c, name
}

// TestOperationsStayLinear: a draft of about 1 MiB with thousands of cards takes
// one change in well under the time a quadratic walk would need.
func TestOperationsStayLinear(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	ctx, w := t.Context(), writer()
	var b strings.Builder
	b.WriteString("# A\n\n")
	const cards = 4000
	for i := range cards {
		fmt.Fprintf(&b, "## Card %d\n\n%s\n\n", i, strings.Repeat("x", 200))
	}
	md := b.String()
	if len(md) < 800<<10 {
		t.Fatalf("only %d bytes", len(md))
	}
	d := mk(t, e, "a", "git", md)
	if len(d.Cards) != cards+1 {
		t.Fatalf("%d cards", len(d.Cards))
	}
	mid := d.Cards[cards/2]
	run := func(name string, f func() error) {
		start := time.Now()
		defer func() { t.Logf("%s %v", name, time.Since(start)) }()
		ok(t, f())
		if took := time.Since(start); took > 5*time.Second {
			t.Errorf("%s took %v", name, took)
		}
	}
	run("update", func() error {
		_, err := e.UpdateCard(ctx, w, mid.ID, skills.CardPatch{Rev: mid.Rev, Body: ptr("changed")})
		return err
	})
	run("move", func() error {
		_, err := e.MoveCard(ctx, w, mid.ID, skills.CardMove{Rev: mid.Rev + 1, Parent: d.Cards[0].ID, Position: ptr(0)})
		return err
	})
	run("add", func() error {
		_, err := e.AddCard(ctx, w, "a", skills.CardInput{Parent: d.Cards[0].ID, Title: "New", Body: "x"})
		return err
	})
	run("tree add", func() error {
		nodes := make([]skills.CardNode, 500)
		for i := range nodes {
			nodes[i] = skills.CardNode{Title: fmt.Sprintf("T%d", i), Body: "text"}
		}
		_, err := e.AddCardTree(ctx, w, "a", d.Cards[0].ID, nodes)
		return err
	})
	run("tree add refused", func() error {
		nodes := make([]skills.CardNode, 500)
		for i := range nodes {
			nodes[i] = skills.CardNode{Title: fmt.Sprintf("U%d", i), Body: "text"}
		}
		nodes[499].Body = "```\nopen"
		one := draftOf(t, e, "a").Cards[1]
		_, err := e.AddCardTree(ctx, w, "a", one.ID, nodes)
		if !errors.Is(err, skills.ErrInvalid) {
			return fmt.Errorf("want a refusal, got %v", err)
		}
		return nil
	})
	run("split join explode", func() error {
		c := draftOf(t, e, "a").Cards[20]
		parts, err := e.SplitCard(ctx, w, c.ID, c.Rev, 100, "Part")
		if err != nil {
			return err
		}
		j, err := e.JoinCard(ctx, w, parts[1].ID, parts[1].Rev)
		if err != nil {
			return err
		}
		u, err := e.UpdateCard(ctx, w, j.ID, skills.CardPatch{Rev: j.Rev, Body: ptr("x\n\n#### In\n\ny")})
		if err != nil {
			return err
		}
		_, err = e.ExplodeCard(ctx, w, u.ID, u.Rev)
		return err
	})
	run("delete", func() error {
		c := draftOf(t, e, "a").Cards[10]
		return e.DeleteCard(ctx, w, c.ID, c.Rev)
	})
}
