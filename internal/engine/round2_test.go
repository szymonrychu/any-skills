package engine_test

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

// restoreTime is how long Restore takes on a skill of n cards.
func restoreTime(t *testing.T, n int) time.Duration {
	t.Helper()
	e := newEngine(t)
	ctx, w := t.Context(), writer()
	must(e.CreateCategory(ctx, w, "git"))
	var b strings.Builder
	b.WriteString("# Root\n\n")
	for i := range n {
		fmt.Fprintf(&b, "## c%d\n\nx\n\n", i)
	}
	must(e.CreateSkill(ctx, w, skills.SkillInput{Name: "big", Description: "d", Category: "git", Markdown: b.String()}))
	publish(t, e, w, "big", 1)
	r := rev(t, e, "big")
	start := time.Now()
	must(e.Restore(ctx, w, "big", 1, r))
	return time.Since(start)
}

// TestRestoreIsLinear checks the shape, not a wall clock: ten times the cards
// must not take much more than ten times as long (quadratic would be about 100).
func TestRestoreIsLinear(t *testing.T) {
	defer guard(t)
	small, large := restoreTime(t, 3000), restoreTime(t, 30000)
	if large > 60*time.Second {
		t.Errorf("restore of 30000 cards took %v", large)
	}
	if ratio := float64(large) / float64(max(small, time.Millisecond)); ratio > 30 {
		t.Errorf("30000 cards took %v, 3000 took %v: ratio %.0f", large, small, ratio)
	}
}

func TestRestoreFieldsRevAndCategory(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		mk(t, e, "a", "git", "# A\n\nOne.\n")
		trig := "When one"
		d := must(e.GetDraft(ctx, w, "a"))
		must(e.UpdateSkill(ctx, w, "a", skills.SkillPatch{Rev: d.Rev, Trigger: &trig}))
		publish(t, e, w, "a", 1)
		d = must(e.GetDraft(ctx, w, "a"))
		desc, trig2, ops := "Other description", "When two", "ops"
		must(e.CreateCategory(ctx, w, ops))
		must(e.UpdateSkill(ctx, w, "a", skills.SkillPatch{Rev: d.Rev, Description: &desc, Trigger: &trig2, Category: &ops}))
		publish(t, e, w, "a", 2)

		before := must(e.GetDraft(ctx, w, "a"))
		got := must(e.Restore(ctx, w, "a", 1, before.DraftRev))
		if got.Description != "About a" || got.Trigger != trig || got.Category != "git" || got.Rev != before.Rev+1 {
			t.Errorf("restored = %+v rev %d (was %d)", got.SkillSummary, got.Rev, before.Rev)
		}
		if _, err := e.UpdateSkill(ctx, w, "a", skills.SkillPatch{Rev: before.Rev, Description: &desc}); !errors.Is(err, skills.ErrConflict) {
			t.Errorf("stale update after restore: %v", err)
		}

		// A category that is gone stays as it is and the event says so.
		must(e.UpdateSkill(ctx, w, "a", skills.SkillPatch{Rev: got.Rev, Category: &ops}))
		for _, c := range must(e.Categories(ctx, w)) {
			if c.Name == "git" {
				ok(t, e.DeleteCategory(ctx, w, "git", c.Rev))
			}
		}
		got = must(e.Restore(ctx, w, "a", 1, rev(t, e, "a")))
		if got.Category != "ops" {
			t.Errorf("category = %q", got.Category)
		}
		left := false
		for _, ev := range eventsOf(t, e, "restored") {
			left = left || strings.Contains(string(ev.Data), `"category_left":"ops"`)
		}
		if !left {
			t.Errorf("events = %+v", eventsOf(t, e, "restored"))
		}
	})
}

func TestRestoreSaysWhenTheSourceIsGone(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	ctx, w := t.Context(), writer()
	mk(t, e, "a", "git", "")
	mk(t, e, "b", "git", "")
	ok(t, e.SetSourceForTest(ctx, w, "a", "owner/repo", "skills/a"))
	publish(t, e, w, "a", 1)
	ok(t, e.Store().Tx(ctx, func(tx *store.Tx) error {
		s, err := tx.SkillByName(ctx, tenantA, "a")
		if err != nil {
			return err
		}
		s.Source = nil
		return tx.UpdateSkillRow(ctx, tenantA, s)
	}))
	ok(t, e.SetSourceForTest(ctx, w, "b", "owner/repo", "skills/a"))
	got := must(e.Restore(ctx, w, "a", 1, rev(t, e, "a")))
	if got.Source != nil {
		t.Errorf("source = %+v", got.Source)
	}
	evs := eventsOf(t, e, "restored")
	if !strings.Contains(string(evs[0].Data), `"source_dropped":"owner/repo skills/a"`) {
		t.Errorf("event = %s", evs[0].Data)
	}
}

func TestWriterOverrideWithoutFindingsIsRefused(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	mk(t, e, "a", "git", "")
	_, err := e.Publish(t.Context(), writer(), "a", skills.PublishInput{DraftRev: rev(t, e, "a"), Override: true})
	if !errors.Is(err, skills.ErrForbidden) {
		t.Errorf("err = %v", err)
	}
	if got := must(e.Versions(t.Context(), writer(), "a")); len(got) != 0 {
		t.Errorf("versions = %v", got)
	}
}

func TestPublishChecksFilesThatAreNotUTF8(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	ctx, w := t.Context(), writer()
	mk(t, e, "a", "git", "")
	putFile(t, e, w, "a", "blob.bin", append([]byte(token()+"\n"), 0xff))
	_, err := e.Publish(ctx, w, "a", skills.PublishInput{DraftRev: rev(t, e, "a")})
	var ce *skills.CheckError
	if !errors.As(err, &ce) || len(ce.Findings) != 1 || ce.Findings[0].File != "blob.bin" {
		t.Errorf("err = %v", err)
	}
}

func TestPutSkillEmptyFieldsKeepTheCurrentOnes(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	ctx, w := t.Context(), writer()
	must(e.PutSkill(ctx, w, skills.PutInput{SkillInput: skills.SkillInput{Name: "a", Description: "d1", Trigger: "t1", Category: "git", Markdown: "# A\n"}}))
	must(e.PutSkill(ctx, w, skills.PutInput{SkillInput: skills.SkillInput{Name: "a", Markdown: "# A\n\nMore.\n"}, DraftRev: rev(t, e, "a")}))
	doc := must(e.GetSkill(ctx, reader(), "a", 0))
	if doc.Description != "d1" || doc.Trigger != "t1" || doc.Category != "git" || doc.Version != 2 {
		t.Errorf("doc = %+v", doc.SkillSummary)
	}
}

func TestFilePathRules(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	ctx, w := t.Context(), writer()
	mk(t, e, "a", "git", "")
	d := must(e.PutFile(ctx, w, "a", skills.FileInput{Path: "Notes/A.txt", Content: []byte("x"), DraftRev: rev(t, e, "a")}))
	_, err := e.PutFile(ctx, w, "a", skills.FileInput{Path: "notes/a.txt", Content: []byte("y"), DraftRev: d.DraftRev})
	wantText(t, err, skills.ErrInvalid, "invalid input: a file named Notes/A.txt already exists; names must differ in more than case")
	for _, path := range []string{"e\u0301.txt", "C:/x", "C:", "C:x", "c:y/z", "z:foo"} {
		if _, err := e.PutFile(ctx, w, "a", skills.FileInput{Path: path, Content: []byte("y"), DraftRev: d.DraftRev}); !errors.Is(err, skills.ErrInvalid) {
			t.Errorf("%q: %v", path, err)
		}
	}
	// A lookalike letter of another script is another name.
	must(e.PutFile(ctx, w, "a", skills.FileInput{Path: "Notes/\u0410.txt", Content: []byte("y"), DraftRev: d.DraftRev}))
	must(e.PutFile(ctx, w, "a", skills.FileInput{Path: "caf\u00e9.txt", Content: []byte("y"), DraftRev: rev(t, e, "a")}))
}

// Two skills put and delete the same content at once: no error may come out.
func TestBlobDropRace(t *testing.T) {
	defer guard(t)
	e := newPostgresEngine(t)
	ctx, w := t.Context(), writer()
	mk(t, e, "x", "git", "")
	mk(t, e, "y", "git", "")
	content := []byte("shared content")
	for round := range 150 {
		must(e.PutFile(ctx, w, "y", skills.FileInput{Path: "f", Content: content, DraftRev: rev(t, e, "y")}))
		dx, dy := rev(t, e, "x"), rev(t, e, "y")
		var wg sync.WaitGroup
		errs := make([]error, 2)
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, errs[0] = e.PutFile(ctx, w, "x", skills.FileInput{Path: fmt.Sprintf("f%d", round), Content: content, DraftRev: dx})
		}()
		go func() {
			defer wg.Done()
			_, errs[1] = e.DeleteFile(ctx, w, "y", "f", dy)
		}()
		wg.Wait()
		for _, err := range errs {
			if err != nil {
				t.Fatalf("round %d: %v", round, err)
			}
		}
		if got := must(e.DraftFile(ctx, w, "x", fmt.Sprintf("f%d", round))); string(got.Content) != string(content) {
			t.Fatalf("round %d: content %q", round, got.Content)
		}
	}
}

// One transaction stores a file with content another skill has just stopped
// using, and holds it open; the other one drops the unused blobs of its file.
// The drop must wait, then find the file, and leave the blob.
func TestBlobDropWaitsForANewUser(t *testing.T) {
	defer guard(t)
	e := newPostgresEngine(t)
	ctx, w := t.Context(), writer()
	mk(t, e, "x", "git", "")
	mk(t, e, "y", "git", "")
	content := []byte("shared content")
	d := must(e.PutFile(ctx, w, "y", skills.FileInput{Path: "f", Content: content, DraftRev: rev(t, e, "y")}))
	sha := d.Files[0].SHA256
	xID := store1(t, e, "x")

	stored, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		done <- e.Store().Tx(ctx, func(tx *store.Tx) error {
			if _, err := engine.PutBlobForTest(ctx, tx, tenantA, content); err != nil {
				return err
			}
			if err := tx.SetDraftFile(ctx, tenantA, xID, store.FileRef{Path: "g", SHA256: sha}); err != nil {
				return err
			}
			close(stored)
			<-release
			return nil
		})
	}()
	<-stored
	dropped := make(chan error, 1)
	go func() { dropped <- e.DeleteFileAndDropForTest(ctx, w, "y", "f", rev(t, e, "y")) }()
	select {
	case err := <-dropped:
		t.Fatalf("the drop did not wait: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := <-dropped; err != nil {
		t.Fatalf("drop: %v", err)
	}
	if got := must(e.DraftFile(ctx, w, "x", "g")); string(got.Content) != string(content) {
		t.Errorf("content %q", got.Content)
	}
}

func TestAgentAdminCannotOverrideTheCheck(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	ctx := t.Context()
	mk(t, e, "a", "git", "")
	ok(t, putHidden(t, e))
	agent := admin()
	agent.AgentClient = true
	_, err := e.Publish(ctx, agent, "a", skills.PublishInput{DraftRev: rev(t, e, "a"), Override: true})
	wantText(t, err, skills.ErrForbidden, "publishing over the check is done by an admin in the web UI")
	if v := must(e.Publish(ctx, admin(), "a", skills.PublishInput{DraftRev: rev(t, e, "a"), Override: true})); !v.Override {
		t.Errorf("admin version %+v", v)
	}
}

func putHidden(t *testing.T, e *engine.Engine) error {
	t.Helper()
	_, err := e.PutFile(t.Context(), writer(), "a", skills.FileInput{Path: "x.txt", Content: []byte("a\u200bb"), DraftRev: rev(t, e, "a")})
	return err
}
