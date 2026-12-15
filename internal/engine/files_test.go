package engine_test

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

func blobExists(t *testing.T, e *engine.Engine, sha string) bool {
	t.Helper()
	found := false
	ok(t, e.Store().Read(t.Context(), func(tx *store.Tx) error {
		_, err := tx.GetBlob(t.Context(), tenantA, sha)
		found = err == nil
		if err != nil && !errors.Is(err, skills.ErrNotFound) {
			return err
		}
		return nil
	}))
	return found
}

func TestFileLimits(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		mk(t, e, "many", "git", "")
		rev := rev(t, e, "many")
		for i := range skills.MaxFiles {
			d := must(e.PutFile(ctx, w, "many", skills.FileInput{Path: "f/" + strconv.Itoa(i), Content: []byte(strconv.Itoa(i)), DraftRev: rev}))
			rev = d.DraftRev
		}
		_, err := e.PutFile(ctx, w, "many", skills.FileInput{Path: "one-more", Content: []byte("x"), DraftRev: rev})
		wantText(t, err, skills.ErrInvalid, "invalid input: a skill holds at most 512 files")
		// Replacing a file of a full skill is fine.
		must(e.PutFile(ctx, w, "many", skills.FileInput{Path: "f/0", Content: []byte("changed"), DraftRev: rev}))

		mk(t, e, "big", "git", "")
		d := must(e.PutFile(ctx, w, "big", skills.FileInput{Path: "big.bin", Content: make([]byte, skills.MaxSkillBytes), DraftRev: rev0(t, e, "big")}))
		_, err = e.PutFile(ctx, w, "big", skills.FileInput{Path: "x", Content: []byte("x"), DraftRev: d.DraftRev})
		wantText(t, err, skills.ErrInvalid, "invalid input: the files of a skill are at most 16777216 bytes together")
		if _, err := e.PutFile(ctx, w, "big", skills.FileInput{Path: "huge", Content: make([]byte, skills.MaxSkillBytes+1), DraftRev: d.DraftRev}); !errors.Is(err, skills.ErrInvalid) {
			t.Errorf("one file over the limit: %v", err)
		}
		// A smaller file replaces the big one.
		must(e.PutFile(ctx, w, "big", skills.FileInput{Path: "big.bin", Content: []byte("small"), DraftRev: d.DraftRev}))
	})
}

func rev0(t *testing.T, e *engine.Engine, name string) int {
	t.Helper()
	return must(e.GetDraft(t.Context(), writer(), name)).DraftRev
}

func TestFilePaths(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	ctx, w := t.Context(), writer()
	mk(t, e, "a", "git", "")
	r := rev0(t, e, "a")
	for _, path := range []string{"SKILL.md", "skill.MD", "../x", "/abs", "a//b", "a\\b", "", "a/./b", strings.Repeat("x", 513)} {
		if _, err := e.PutFile(ctx, w, "a", skills.FileInput{Path: path, Content: []byte("x"), DraftRev: r}); !errors.Is(err, skills.ErrInvalid) {
			t.Errorf("%q: %v", path, err)
		}
	}
	d := must(e.PutFile(ctx, w, "a", skills.FileInput{Path: "dir/file", Content: []byte("x"), DraftRev: r}))
	for _, path := range []string{"dir", "dir/file/more"} {
		if _, err := e.PutFile(ctx, w, "a", skills.FileInput{Path: path, Content: []byte("x"), DraftRev: d.DraftRev}); !errors.Is(err, skills.ErrInvalid) {
			t.Errorf("%q: %v", path, err)
		}
	}
	if _, err := e.PutFile(ctx, w, "a", skills.FileInput{Path: "other", DraftRev: 1}); !errors.Is(err, skills.ErrConflict) {
		t.Errorf("stale: %v", err)
	}
	if _, err := e.DeleteFile(ctx, w, "a", "nope", d.DraftRev); !errors.Is(err, skills.ErrNotFound) {
		t.Errorf("delete unknown: %v", err)
	}
	// The same content again changes nothing.
	same := must(e.PutFile(ctx, w, "a", skills.FileInput{Path: "dir/file", Content: []byte("x"), DraftRev: d.DraftRev}))
	if same.DraftRev != d.DraftRev {
		t.Errorf("draft_rev %d, was %d", same.DraftRev, d.DraftRev)
	}
	exe := must(e.PutFile(ctx, w, "a", skills.FileInput{Path: "dir/file", Content: []byte("x"), Executable: true, DraftRev: d.DraftRev}))
	if !exe.Files[0].Executable || exe.DraftRev != d.DraftRev+1 {
		t.Errorf("executable: %+v", exe.Files)
	}
	f := must(e.DraftFile(ctx, w, "a", "dir/file"))
	if !f.Executable || string(f.Content) != "x" {
		t.Errorf("file = %+v", f)
	}
	if _, err := e.DraftFile(ctx, w, "a", "nope"); !errors.Is(err, skills.ErrNotFound) {
		t.Errorf("unknown draft file: %v", err)
	}
	var s *skills.StaleError
	_, err := e.PutFile(ctx, w, "a", skills.FileInput{Path: "other", DraftRev: 1})
	if !errors.As(err, &s) || !strings.HasPrefix(err.Error(), "the draft of a changed since revision 1 (now 3), so nothing was saved. Current text:\n\n---\n") {
		t.Errorf("stale text: %v", err)
	}
}

func TestDeletedFileLeavesBlobs(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		mk(t, e, "a", "git", "")
		d := must(e.PutFile(ctx, w, "a", skills.FileInput{Path: "kept", Content: []byte("in a version"), DraftRev: rev0(t, e, "a")}))
		keptSHA := d.Files[0].SHA256
		publish(t, e, w, "a", 1)
		d = must(e.PutFile(ctx, w, "a", skills.FileInput{Path: "gone", Content: []byte("only a draft"), DraftRev: rev0(t, e, "a")}))
		var goneSHA string
		for _, f := range d.Files {
			if f.Path == "gone" {
				goneSHA = f.SHA256
			}
		}
		d = must(e.PutFile(ctx, w, "a", skills.FileInput{Path: "replaced", Content: []byte("first"), DraftRev: d.DraftRev}))
		firstSHA := d.Files[len(d.Files)-1].SHA256
		d = must(e.PutFile(ctx, w, "a", skills.FileInput{Path: "replaced", Content: []byte("second"), DraftRev: d.DraftRev}))
		d = must(e.DeleteFile(ctx, w, "a", "kept", d.DraftRev))
		d = must(e.DeleteFile(ctx, w, "a", "gone", d.DraftRev))
		if blobExists(t, e, goneSHA) || blobExists(t, e, firstSHA) {
			t.Error("a blob nothing holds is still stored")
		}
		if !blobExists(t, e, keptSHA) {
			t.Error("the blob of a version is gone")
		}
		if f := must(e.GetFile(ctx, reader(), "a", "kept", 1)); string(f.Content) != "in a version" {
			t.Errorf("file of version 1 = %q", f.Content)
		}
		if got := must(e.GetDraft(ctx, w, "a")); len(got.Files) != 1 || got.Files[0].Path != "replaced" {
			t.Errorf("files = %+v", got.Files)
		}
	})
}

func TestFileAndVersionTenantsAreIsolated(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx := t.Context()
		wa, wb := writer(), who(tenantB, "w")
		mk(t, e, "secret", "git", "# S\n\nSecret.\n")
		putFile(t, e, wa, "secret", "f.txt", []byte("private"))
		publish(t, e, wa, "secret", 1)
		rb := who(tenantB, "r")
		calls := map[string]error{
			"GetSkill":  func() error { _, err := e.GetSkill(ctx, rb, "secret", 0); return err }(),
			"GetFile":   func() error { _, err := e.GetFile(ctx, rb, "secret", "f.txt", 0); return err }(),
			"Versions":  func() error { _, err := e.Versions(ctx, rb, "secret"); return err }(),
			"DraftFile": func() error { _, err := e.DraftFile(ctx, wb, "secret", "f.txt"); return err }(),
			"PutFile": func() error {
				_, err := e.PutFile(ctx, wb, "secret", skills.FileInput{Path: "x", DraftRev: 1})
				return err
			}(),
			"DeleteFile": func() error { _, err := e.DeleteFile(ctx, wb, "secret", "f.txt", 1); return err }(),
			"Changes":    func() error { _, err := e.Changes(ctx, wb, "secret"); return err }(),
			"Publish":    func() error { _, err := e.Publish(ctx, wb, "secret", skills.PublishInput{DraftRev: 1}); return err }(),
			"Restore":    func() error { _, err := e.Restore(ctx, wb, "secret", 1, 1); return err }(),
		}
		for name, err := range calls {
			var u *skills.UnknownSkillError
			if !errors.As(err, &u) || len(u.Valid) != 0 {
				t.Errorf("%s: %#v", name, err)
			}
		}
		// Tenant b may use the same name and path without seeing a's file.
		must(e.CreateCategory(ctx, wb, "x"))
		must(e.CreateSkill(ctx, wb, skills.SkillInput{Name: "secret", Description: "d", Category: "x"}))
		if _, err := e.DraftFile(ctx, wb, "secret", "f.txt"); !errors.Is(err, skills.ErrNotFound) {
			t.Errorf("b sees a file: %v", err)
		}
		// Putting the same bytes in b must not reach a's blob or fail on it.
		must(e.PutFile(ctx, wb, "secret", skills.FileInput{Path: "f.txt", Content: []byte("private"), DraftRev: must(e.GetDraft(ctx, wb, "secret")).DraftRev}))
	})
}
