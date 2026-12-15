package cli

import (
	"context"
	"errors"
	"net"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/szymonrychu/any-skills/internal/config"
	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/skills"
)

func TestPublicErrorTextOfNetworkErrorsOnlyForRemote(t *testing.T) {
	for name, err := range map[string]error{
		"net":     &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused to skills.example.com:443")},
		"url":     &url.Error{Op: "Get", URL: "https://skills.example.com/api", Err: errors.New("boom")},
		"context": context.DeadlineExceeded,
	} {
		t.Run(name, func(t *testing.T) {
			if got := publicError(err, true); got.Error() != err.Error() {
				t.Errorf("remote: %q, want its own text", got)
			}
			if got := publicError(err, false); got.Error() != "internal error" {
				t.Errorf("local: %q, want the fixed word", got)
			}
		})
	}
}

// failingRestore fails the put of one file's old content, as a restore that cannot be done.
type failingRestore struct {
	skills.Service
	failOn string
}

func (f failingRestore) PutFile(ctx context.Context, p skills.Principal, name string, in skills.FileInput) (skills.Draft, error) {
	if string(in.Content) == f.failOn {
		return skills.Draft{}, errors.New("disk on fire")
	}
	return f.Service.PutFile(ctx, p, name, in)
}

func undoFixture(t *testing.T) (*engine.Engine, skills.Principal, skills.PutInput) {
	t.Helper()
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	cfg.Database = config.Database{Driver: "sqlite", URL: "file:" + filepath.Join(cfg.DataDir, "u.db")}
	e, err := engine.New(t.Context(), &cfg, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.Close() })
	p := e.LocalPrincipal()
	if _, err := e.CreateCategory(t.Context(), p, "ops"); err != nil {
		t.Fatal(err)
	}
	in := skills.PutInput{SkillInput: skills.SkillInput{Name: "release", Description: "Release it", Category: "ops", Markdown: "# Release\n\nGo.\n"}}
	clean := []putFile{{path: "run.sh", content: []byte("echo old\n"), executable: true}}
	if _, err := putWithFiles(t.Context(), e, p, in, clean); err != nil {
		t.Fatal(err)
	}
	d, err := e.GetDraft(t.Context(), p, "release")
	if err != nil {
		t.Fatal(err)
	}
	in.DraftRev = d.DraftRev
	return e, p, in
}

var refusedFiles = []putFile{{path: "run.sh", content: []byte("echo\u200b new\n")}, {path: "extra.txt", content: []byte("x")}}

func TestUndoRestoresTheExecutableFlagOfAReplacedFile(t *testing.T) {
	e, p, in := undoFixture(t)
	_, err := putWithFiles(t.Context(), e, p, in, refusedFiles)
	var kept *keptNothing
	if !errors.As(err, &kept) || kept.undoFail {
		t.Fatalf("err %v", err)
	}
	f, err := e.DraftFile(t.Context(), p, "release", "run.sh")
	if err != nil || string(f.Content) != "echo old\n" || !f.Executable {
		t.Fatalf("run.sh after the undo: %q executable=%v (%v)", f.Content, f.Executable, err)
	}
	if _, err := e.DraftFile(t.Context(), p, "release", "extra.txt"); !errors.Is(err, skills.ErrNotFound) {
		t.Fatalf("extra.txt is still in the draft: %v", err)
	}
}

func TestUndoFailureIsSaid(t *testing.T) {
	e, p, in := undoFixture(t)
	svc := failingRestore{Service: e, failOn: "echo old\n"}
	_, err := putWithFiles(t.Context(), svc, p, in, refusedFiles)
	got := publicError(err, false)
	if !strings.Contains(got.Error(), "hidden character U+200B") || !strings.Contains(got.Error(), "the draft may still hold files of this put: check it") || strings.Contains(got.Error(), "nothing was kept") || strings.Contains(got.Error(), "disk on fire") {
		t.Fatalf("text %q", got)
	}
}
