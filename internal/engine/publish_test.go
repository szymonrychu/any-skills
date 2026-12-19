package engine_test

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

// token is secret-shaped on purpose and built so no scanner sees one in the file.
func token() string { return "ghp" + "_" + strings.Repeat("a1B2c3", 6) }

func rev(t *testing.T, e *engine.Engine, name string) int {
	t.Helper()
	return must(e.GetDraft(t.Context(), writer(), name)).DraftRev
}

func eventsOf(t *testing.T, e *engine.Engine, action string) []skills.Event {
	t.Helper()
	var out []skills.Event
	for _, h := range must(e.History(t.Context(), writer(), skills.HistoryFilter{})) {
		if h.Action == action {
			out = append(out, h)
		}
	}
	return out
}

func TestPublishIsImmutable(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		mk(t, e, "a", "git", "# A\r\n\r\nOld text.\r\n")
		putFile(t, e, w, "a", "scripts/run.sh", []byte("old\n"))
		publish(t, e, w, "a", 1)
		want := must(e.GetSkill(ctx, reader(), "a", 0))
		wantFile := must(e.GetFile(ctx, reader(), "a", "scripts/run.sh", 1))

		desc := "A new description"
		d := must(e.GetDraft(ctx, w, "a"))
		must(e.UpdateSkill(ctx, w, "a", skills.SkillPatch{Rev: d.Rev, Description: &desc}))
		putFile(t, e, w, "a", "scripts/run.sh", []byte("new\n"))
		putFile(t, e, w, "a", "extra.txt", []byte("x"))
		must(e.UpdateSkill(ctx, w, "a", skills.SkillPatch{Rev: must(e.GetDraft(ctx, w, "a")).Rev, Name: ptr("renamed")}))
		publish(t, e, w, "renamed", 2)

		got := must(e.GetSkill(ctx, reader(), "renamed", 1))
		if got.Description != "About a" || len(got.Files) != 1 || got.Name != "renamed" {
			t.Errorf("version 1 = %+v", got.SkillSummary)
		}
		if strings.Replace(want.Markdown, "name: a", "name: renamed", 1) != got.Markdown {
			t.Errorf("text of version 1 changed:\n%q\n%q", want.Markdown, got.Markdown)
		}
		f := must(e.GetFile(ctx, reader(), "renamed", "scripts/run.sh", 1))
		if string(f.Content) != "old\n" || f.SHA256 != wantFile.SHA256 {
			t.Errorf("file of version 1 = %q", f.Content)
		}
		if cur := must(e.GetSkill(ctx, reader(), "renamed", 0)); cur.Version != 2 || cur.Description != desc || len(cur.Files) != 2 {
			t.Errorf("current = %+v", cur.SkillSummary)
		}
	})
}

func ptr[T any](v T) *T { return &v }

func TestPublishedBytesAreTheCompiledDraft(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		text := "---\nname: a\ndescription: About a\nextra: [1, 2]\n---\n\n# A\r\n\r\nText.\r\n\r\n\r\n## Odd\n\nMore.\n"
		mk(t, e, "a", "git", text)
		draft := must(e.DraftFile(ctx, w, "a", "SKILL.md"))
		publish(t, e, w, "a", 1)
		got := must(e.GetFile(ctx, reader(), "a", "SKILL.md", 0))
		if string(got.Content) != string(draft.Content) || string(got.Content) != must(e.GetSkill(ctx, reader(), "a", 0)).Markdown {
			t.Errorf("draft %q, published %q", draft.Content, got.Content)
		}
	})
}

func TestPublishNeedsDescription(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	ctx, w := t.Context(), writer()
	mk(t, e, "a", "git", "")
	ok(t, e.Store().Tx(ctx, func(tx *store.Tx) error {
		s, err := tx.SkillByName(ctx, tenantA, "a")
		s.Description = ""
		if err != nil {
			return err
		}
		return tx.UpdateSkillRow(ctx, tenantA, s)
	}))
	_, err := e.Publish(ctx, w, "a", skills.PublishInput{DraftRev: rev(t, e, "a")})
	if !errors.Is(err, skills.ErrInvalid) || !strings.Contains(err.Error(), "no description") {
		t.Errorf("err = %v", err)
	}
	if got := must(e.Versions(ctx, w, "a")); len(got) != 0 {
		t.Errorf("versions = %v", got)
	}
}

func TestPublishUnchangedReturnsCurrent(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		mk(t, e, "a", "git", "# A\n\nText.\n")
		publish(t, e, w, "a", 1)
		events := len(must(e.History(ctx, w, skills.HistoryFilter{})))
		v := must(e.Publish(ctx, w, "a", skills.PublishInput{DraftRev: rev(t, e, "a"), Note: "again"}))
		if v.Version != 1 || v.Note != "" {
			t.Errorf("v = %+v", v)
		}
		if n := len(must(e.History(ctx, w, skills.HistoryFilter{}))); n != events {
			t.Errorf("events %d, were %d", n, events)
		}
		// A put that changes nothing, and an edit that was undone, are unchanged too.
		putFile(t, e, w, "a", "f.txt", []byte("x"))
		d := must(e.GetDraft(ctx, w, "a"))
		must(e.DeleteFile(ctx, w, "a", "f.txt", d.DraftRev))
		if v := must(e.Publish(ctx, w, "a", skills.PublishInput{DraftRev: rev(t, e, "a")})); v.Version != 1 {
			t.Errorf("after undo: %+v", v)
		}
		if got := must(e.GetDraft(ctx, w, "a")); got.Changed {
			t.Error("the draft still shows as changed")
		}
		if _, err := e.Publish(ctx, w, "a", skills.PublishInput{DraftRev: 1}); !errors.Is(err, skills.ErrConflict) {
			t.Errorf("stale publish: %v", err)
		}
	})
}

func TestPublishCheck(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w, adm := t.Context(), writer(), admin()
		mk(t, e, "a", "git", "# A\n\nKey "+token()+"\n")
		putFile(t, e, w, "a", "scripts/run.sh", []byte("a\nb\n"+token()+"\n"))
		putFile(t, e, w, "a", "zero.txt", []byte("zero\u200bwidth\n"))
		d := must(e.GetDraft(ctx, w, "a"))
		trig := "Use " + token()
		must(e.UpdateSkill(ctx, w, "a", skills.SkillPatch{Rev: d.Rev, Trigger: &trig}))
		desc := "About " + token()
		must(e.UpdateSkill(ctx, w, "a", skills.SkillPatch{Rev: d.Rev + 1, Description: &desc}))
		in := skills.PublishInput{DraftRev: rev(t, e, "a")}

		_, err := e.Publish(ctx, w, "a", in)
		wantText(t, err, skills.ErrInvalid, "not published: SKILL.md line 3: GitHub token; SKILL.md line 8: GitHub token; description line 1: GitHub token; trigger line 1: GitHub token; "+
			"scripts/run.sh line 3: GitHub token; zero.txt line 1: hidden character U+200B. Remove it, or ask an admin to publish it in the web UI")
		var ce *skills.CheckError
		if !errors.As(err, &ce) || len(ce.Findings) != 6 {
			t.Fatalf("typed: %#v", err)
		}
		over := in
		over.Override = true
		if _, err := e.Publish(ctx, w, "a", over); !errors.Is(err, skills.ErrForbidden) {
			t.Errorf("writer override: %v", err)
		}
		v := must(e.Publish(ctx, adm, "a", over))
		if v.Version != 1 || !v.Override {
			t.Errorf("v = %+v", v)
		}
		evs := eventsOf(t, e, "published")
		var data map[string]any
		ok(t, json.Unmarshal(evs[0].Data, &data))
		if len(evs) != 1 || data["override"] != true {
			t.Errorf("event = %+v", evs)
		}
		if got := must(e.Versions(ctx, w, "a")); !got[0].Override {
			t.Errorf("versions = %+v", got)
		}
	})
}

func TestCleanPublishRecordsNoOverride(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	ctx := t.Context()
	mk(t, e, "a", "git", "")
	v := must(e.Publish(ctx, admin(), "a", skills.PublishInput{DraftRev: rev(t, e, "a"), Override: true}))
	if v.Override {
		t.Errorf("override recorded without a finding: %+v", v)
	}
}

func TestRestoreMakesADraft(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		mk(t, e, "a", "git", "# A\n\nFirst.\n")
		putFile(t, e, w, "a", "f.txt", []byte("one"))
		ok(t, e.Store().Tx(ctx, func(tx *store.Tx) error {
			s, err := tx.SkillByName(ctx, tenantA, "a")
			if err != nil {
				return err
			}
			s.Source = &store.SkillSource{Repo: "owner/repo", Path: "skills/a", Version: "main", SHA: "abc", Digest: "d1"}
			return tx.UpdateSkillRow(ctx, tenantA, s)
		}))
		publish(t, e, w, "a", 1)

		d := must(e.GetDraft(ctx, w, "a"))
		putFile(t, e, w, "a", "f.txt", []byte("two"))
		putFile(t, e, w, "a", "g.txt", []byte("g"))
		ok(t, e.Store().Tx(ctx, func(tx *store.Tx) error {
			s, err := tx.SkillByName(ctx, tenantA, "a")
			if err != nil {
				return err
			}
			s.Source = nil
			return tx.UpdateSkillRow(ctx, tenantA, s)
		}))
		_ = d
		ok(t, fill(e, w, "a", "# A\n\nSecond.\n"))
		publish(t, e, w, "a", 2)

		cur := rev(t, e, "a")
		if _, err := e.Restore(ctx, w, "a", 1, cur-1); !errors.Is(err, skills.ErrConflict) {
			t.Errorf("stale restore: %v", err)
		}
		if _, err := e.Restore(ctx, w, "a", 9, cur); !errors.Is(err, skills.ErrNotFound) {
			t.Errorf("unknown version: %v", err)
		}
		got := must(e.Restore(ctx, w, "a", 1, cur))
		if got.Version != 2 || !got.Changed || got.DraftRev != cur+1 || got.Source == nil || got.Source.Repo != "owner/repo" {
			t.Errorf("draft = %+v", got.SkillSummary)
		}
		if len(got.Files) != 1 || got.Files[0].Path != "f.txt" || string(must(e.DraftFile(ctx, w, "a", "f.txt")).Content) != "one" {
			t.Errorf("files = %+v", got.Files)
		}
		if txt := must(e.DraftFile(ctx, w, "a", "SKILL.md")); !strings.Contains(string(txt.Content), "First.") {
			t.Errorf("text = %q", txt.Content)
		}
		if cur := must(e.GetSkill(ctx, reader(), "a", 0)); cur.Version != 2 || !strings.Contains(cur.Markdown, "Second.") {
			t.Errorf("live = %+v", cur.SkillSummary)
		}
		ch := must(e.Changes(ctx, w, "a"))
		if ch.Version != 2 || !strings.Contains(ch.Diff, "-Second.") || !strings.Contains(ch.Diff, "+First.") ||
			!slices.Equal(ch.Removed, []string{"g.txt"}) || !slices.Equal(ch.Edited, []string{"f.txt"}) {
			t.Errorf("changes = %+v", ch)
		}
		if n := len(eventsOf(t, e, "restored")); n != 1 {
			t.Errorf("restored events: %d", n)
		}
	})
}

func TestRestoreWithDeletedMention(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		gone := mk(t, e, "gone", "git", "")
		mk(t, e, "keep", "git", "")
		mk(t, e, "b", "git", "# Steps\n\nUse [[skill:gone]] and [[skill:keep]].\n")
		publish(t, e, w, "b", 1)
		ok(t, fill(e, w, "b", "# Steps\n\nNothing.\n"))
		publish(t, e, w, "b", 2)
		// Version 1 of b still mentions gone, so gone cannot be deleted while it is live.
		// Drop the published mention first by making version 2 current: it is.
		ok(t, e.DeleteSkill(ctx, w, "gone", gone.Rev))
		got := must(e.Restore(ctx, w, "b", 1, rev(t, e, "b")))
		var body string
		for _, c := range got.Cards {
			body += c.Body
		}
		if !strings.Contains(body, "Use `gone` and [[skill:keep]].") {
			t.Errorf("body = %q", body)
		}
		if !slices.Equal(got.Mentions, []string{"keep"}) {
			t.Errorf("mentions = %v", got.Mentions)
		}
	})
}

func TestChanges(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		mk(t, e, "other", "git", "")
		mk(t, e, "a", "git", "# A\n\nText.\n")
		putFile(t, e, w, "a", "keep.txt", []byte("k"))
		putFile(t, e, w, "a", "edit.txt", []byte("e1"))
		putFile(t, e, w, "a", "drop.txt", []byte("d"))
		ch := must(e.Changes(ctx, w, "a"))
		if ch.Version != 0 || !slices.Equal(ch.Added, []string{"drop.txt", "edit.txt", "keep.txt"}) || !strings.Contains(ch.Diff, "+Text.") {
			t.Errorf("before the first publish: %+v", ch)
		}
		publish(t, e, w, "a", 1)
		if ch := must(e.Changes(ctx, w, "a")); ch.Diff != "" || len(ch.Added)+len(ch.Removed)+len(ch.Edited)+len(ch.Fields) != 0 || ch.Findings == nil {
			t.Errorf("nothing changed: %+v", ch)
		}
		putFile(t, e, w, "a", "edit.txt", []byte("e2"))
		putFile(t, e, w, "a", "new.txt", []byte("n"))
		putFile(t, e, w, "a", "bad.txt", []byte(token()))
		d := must(e.GetDraft(ctx, w, "a"))
		must(e.DeleteFile(ctx, w, "a", "drop.txt", d.DraftRev))
		desc, trig := "New description", "When needed"
		must(e.UpdateSkill(ctx, w, "a", skills.SkillPatch{Rev: d.Rev, Description: &desc, Trigger: &trig}))
		ok(t, fill(e, w, "a", "# A\n\nText.\n\nSee [[skill:other]].\n"))

		ch = must(e.Changes(ctx, w, "a"))
		if !slices.Equal(ch.Added, []string{"bad.txt", "new.txt"}) || !slices.Equal(ch.Removed, []string{"drop.txt"}) || !slices.Equal(ch.Edited, []string{"edit.txt"}) {
			t.Errorf("files: %+v", ch)
		}
		if len(ch.Fields) != 2 || ch.Fields[0] != (skills.FieldChange{Field: "description", From: "About a", To: desc}) ||
			ch.Fields[1] != (skills.FieldChange{Field: "trigger", From: "", To: trig}) {
			t.Errorf("fields: %+v", ch.Fields)
		}
		if !strings.Contains(ch.Diff, "+See [[skill:other]].") || !strings.HasPrefix(ch.Diff, "--- published") {
			t.Errorf("diff: %q", ch.Diff)
		}
		if !slices.Equal(ch.Findings, []skills.Finding{{File: "bad.txt", Line: 1, Kind: "GitHub token"}}) {
			t.Errorf("findings: %+v", ch.Findings)
		}
		if !slices.Equal(ch.Unpublished, []string{"other"}) {
			t.Errorf("unpublished: %v", ch.Unpublished)
		}
	})
}

func TestGetSkillAndFileGiveTheSameText(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		mk(t, e, "b", "git", "")
		mk(t, e, "a", "git", "# A\n\nUse [[skill:b]].\n\n```\n[[skill:b]]\n```\n")
		putFile(t, e, w, "a", "notes.md", []byte("Keep [[skill:b]] as written.\n"))
		publish(t, e, w, "a", 1)
		doc := must(e.GetSkill(ctx, reader(), "a", 0))
		f := must(e.GetFile(ctx, reader(), "a", "SKILL.md", 0))
		if doc.Markdown != string(f.Content) || f.Size != int64(len(doc.Markdown)) {
			t.Errorf("%q vs %q", doc.Markdown, f.Content)
		}
		if !strings.Contains(doc.Markdown, "Use `b`.") || !strings.Contains(doc.Markdown, "```\n[[skill:b]]\n```") {
			t.Errorf("markdown = %q", doc.Markdown)
		}
		if !slices.Equal(doc.Mentions, []string{"b"}) {
			t.Errorf("mentions = %v", doc.Mentions)
		}
		if n := must(e.GetFile(ctx, reader(), "a", "notes.md", 0)); string(n.Content) != "Keep [[skill:b]] as written.\n" {
			t.Errorf("file = %q", n.Content)
		}
		if _, err := e.GetFile(ctx, reader(), "a", "nope.md", 0); !errors.Is(err, skills.ErrNotFound) {
			t.Errorf("missing file: %v", err)
		}
	})
}

func TestReaderSeesNoDraft(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx := t.Context()
		mk(t, e, "a", "git", "")
		putFile(t, e, writer(), "a", "f.txt", []byte("x"))
		for name, err := range map[string]error{
			"GetSkill": func() error { _, err := e.GetSkill(ctx, reader(), "a", 0); return err }(),
			"GetFile":  func() error { _, err := e.GetFile(ctx, reader(), "a", "f.txt", 0); return err }(),
			"Versions": func() error { _, err := e.Versions(ctx, reader(), "a"); return err }(),
			"Version1": func() error { _, err := e.GetSkill(ctx, reader(), "a", 1); return err }(),
		} {
			var u *skills.UnknownSkillError
			if !errors.As(err, &u) || len(u.Valid) != 0 {
				t.Errorf("%s: %#v", name, err)
			}
		}
		if got := must(e.Versions(ctx, writer(), "a")); len(got) != 0 {
			t.Errorf("writer versions = %v", got)
		}
		if _, err := e.DraftFile(ctx, reader(), "a", "f.txt"); !errors.Is(err, skills.ErrForbidden) {
			t.Errorf("reader draft file: %v", err)
		}
	})
}

func TestDeletedSkillGivesNotFound(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		a := mk(t, e, "a", "git", "")
		putFile(t, e, w, "a", "f.txt", []byte("x"))
		publish(t, e, w, "a", 1)
		ok(t, e.DeleteSkill(ctx, w, "a", a.Rev))
		calls := map[string]error{
			"DraftFile":  func() error { _, err := e.DraftFile(ctx, w, "a", "f.txt"); return err }(),
			"DraftText":  func() error { _, err := e.DraftFile(ctx, w, "a", "SKILL.md"); return err }(),
			"GetSkill":   func() error { _, err := e.GetSkill(ctx, reader(), "a", 1); return err }(),
			"GetFile":    func() error { _, err := e.GetFile(ctx, reader(), "a", "f.txt", 1); return err }(),
			"Versions":   func() error { _, err := e.Versions(ctx, w, "a"); return err }(),
			"PutFile":    func() error { _, err := e.PutFile(ctx, w, "a", skills.FileInput{Path: "g", DraftRev: 1}); return err }(),
			"DeleteFile": func() error { _, err := e.DeleteFile(ctx, w, "a", "f.txt", 1); return err }(),
			"Changes":    func() error { _, err := e.Changes(ctx, w, "a"); return err }(),
			"Publish":    func() error { _, err := e.Publish(ctx, w, "a", skills.PublishInput{DraftRev: 1}); return err }(),
			"Restore":    func() error { _, err := e.Restore(ctx, w, "a", 1, 1); return err }(),
		}
		for name, err := range calls {
			if !errors.Is(err, skills.ErrNotFound) {
				t.Errorf("%s: %v", name, err)
			}
		}
	})
}

func TestPutSkill(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		if _, err := e.PutSkill(ctx, w, skills.PutInput{SkillInput: skills.SkillInput{Name: "a", Description: "d", Markdown: "# A\n"}}); !errors.Is(err, skills.ErrInvalid) {
			t.Errorf("no category: %v", err)
		}
		if _, err := e.PutSkill(ctx, w, skills.PutInput{SkillInput: skills.SkillInput{Name: "a", Category: "git", Markdown: "# A\n"}}); !errors.Is(err, skills.ErrInvalid) {
			t.Errorf("no description: %v", err)
		}
		if got := must(e.Skills(ctx, w, skills.SkillFilter{Drafts: true})); len(got) != 0 {
			t.Fatalf("a refused put left %v", names(got))
		}
		v := must(e.PutSkill(ctx, w, skills.PutInput{SkillInput: skills.SkillInput{Name: "a", Description: "d1", Category: "git", Markdown: "# A\n\nOne.\n"}, Note: "first"}))
		if v.Version != 1 || v.Note != "first" || v.Skill != "a" {
			t.Errorf("v = %+v", v)
		}
		putFile(t, e, w, "a", "f.txt", []byte("keep me"))
		publish(t, e, w, "a", 2)

		_, err := e.PutSkill(ctx, w, skills.PutInput{SkillInput: skills.SkillInput{Name: "a", Markdown: "# A\n\nTwo.\n"}})
		wantText(t, err, skills.ErrConflict, "a exists: pass draft_rev (now "+itoa(rev(t, e, "a"))+") to replace its draft")
		if _, err := e.PutSkill(ctx, w, skills.PutInput{SkillInput: skills.SkillInput{Name: "a", Markdown: "# A\n"}, DraftRev: 1}); !errors.Is(err, skills.ErrConflict) {
			t.Errorf("stale: %v", err)
		}
		v = must(e.PutSkill(ctx, w, skills.PutInput{SkillInput: skills.SkillInput{Name: "a", Description: "d2", Markdown: "# A\n\nTwo.\n"}, DraftRev: rev(t, e, "a")}))
		if v.Version != 3 {
			t.Errorf("v = %+v", v)
		}
		doc := must(e.GetSkill(ctx, reader(), "a", 0))
		if len(doc.Files) != 1 || !strings.Contains(doc.Markdown, "Two.") || !strings.Contains(doc.Markdown, "description: d2") || doc.Description != "d2" {
			t.Errorf("doc = %+v\n%s", doc.SkillSummary, doc.Markdown)
		}
		// The same text again publishes nothing.
		v = must(e.PutSkill(ctx, w, skills.PutInput{SkillInput: skills.SkillInput{Name: "a", Markdown: "# A\n\nTwo.\n"}, DraftRev: rev(t, e, "a")}))
		if v.Version != 3 {
			t.Errorf("unchanged put: %+v", v)
		}
		// An unknown mention changes nothing.
		before := rev(t, e, "a")
		if _, err := e.PutSkill(ctx, w, skills.PutInput{SkillInput: skills.SkillInput{Name: "a", Markdown: "[[skill:zzz]]"}, DraftRev: before}); !errors.Is(err, skills.ErrNotFound) {
			t.Errorf("unknown mention: %v", err)
		}
		if rev(t, e, "a") != before {
			t.Error("a refused put changed the draft")
		}
	})
}

func TestSourceModifiedOnPublish(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	ctx, w := t.Context(), writer()
	importAs(t, e, "a", "git", "owner/repo", "skills/a", "# A\n")
	ok(t, e.EditImportedForTest(ctx, w, "a", string(must(e.DraftFile(ctx, w, "a", "SKILL.md")).Content)+"\nChanged here.\n"))
	publish(t, e, w, "a", 1)
	v := must(e.Versions(ctx, w, "a"))[0]
	if v.Source == nil || v.Source.Repo != "owner/repo" || !v.Source.Modified {
		t.Errorf("source = %+v (digest differs from the stored one)", v.Source)
	}
	if doc := must(e.GetSkill(ctx, reader(), "a", 0)); doc.Source == nil || !doc.Source.Modified {
		t.Errorf("doc source = %+v", doc.Source)
	}
}

func TestVersionNumbersNeverRepeat(t *testing.T) {
	defer guard(t)
	e := newPostgresEngine(t)
	ctx, w := t.Context(), writer()
	mk(t, e, "a", "git", "")
	const workers, rounds = 6, 8
	var wg sync.WaitGroup
	errs := make(chan error, workers*rounds*4)
	for i := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for r := range rounds {
				for {
					d, err := e.GetDraft(ctx, w, "a")
					if err != nil {
						errs <- err
						return
					}
					path := "f" + itoa(i) + "-" + itoa(r)
					if _, err = e.PutFile(ctx, w, "a", skills.FileInput{Path: path, Content: []byte(path), DraftRev: d.DraftRev}); err != nil {
						if errors.Is(err, skills.ErrConflict) {
							continue
						}
						errs <- err
						return
					}
					d, err = e.GetDraft(ctx, w, "a")
					if err == nil {
						_, err = e.Publish(ctx, w, "a", skills.PublishInput{DraftRev: d.DraftRev})
					}
					if err != nil && !errors.Is(err, skills.ErrConflict) {
						errs <- err
						return
					}
					break
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	got := must(e.Versions(ctx, w, "a"))
	for i, v := range got {
		if v.Version != len(got)-i {
			t.Fatalf("versions out of order or repeated: %v at %d", v.Version, i)
		}
	}
	if len(got) < 2 {
		t.Errorf("only %d versions", len(got))
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }
