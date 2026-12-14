package cli_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/szymonrychu/any-skills/internal/cli"
	"github.com/szymonrychu/any-skills/internal/skills"
)

func seeded(t *testing.T) *session {
	t.Helper()
	s := newSession(t, "")
	s.mustRun("spec", "create", "alpha", "--title", "Alpha", "--label", "x")
	s.mustRun("task", "create", "alpha", "--title", "one", "--assignee", "bob")
	return s
}

func TestAdminRoundTripIsAFullCopy(t *testing.T) {
	src := seeded(t)
	archive := filepath.Join(t.TempDir(), "b.tar.gz")
	out := src.mustRun("admin", "export", "--out", archive)
	if !strings.Contains(out, "sqlite, schema 6") {
		t.Fatalf("export out %q", out)
	}
	dst := newSession(t, "")
	dst.mustRun("admin", "import", archive)
	for _, args := range [][]string{{"spec", "get", "alpha", "-o", "json"}, {"task", "list", "-o", "json"}, {"history", "-o", "json"}} {
		if got, want := dst.mustRun(args...), src.mustRun(args...); got != want {
			t.Fatalf("%v differs:\n got  %s\n want %s", args, got, want)
		}
	}
}

func TestAdminImportNeedsReplaceIntoNonEmptyDatabase(t *testing.T) {
	s := seeded(t)
	archive := filepath.Join(t.TempDir(), "b.tar.gz")
	s.mustRun("admin", "export", "--out", archive)
	if _, err := s.run("admin", "import", archive); !errors.Is(err, skills.ErrExists) || !strings.Contains(err.Error(), "--replace") {
		t.Fatalf("err %v", err)
	}
	s.mustRun("admin", "import", "--replace", archive)
}

func TestAdminRefusesNonAdminWithoutTouchingTheDatabase(t *testing.T) {
	dir := t.TempDir()
	s := newSession(t, "database: {url: 'file:"+filepath.Join(dir, "x.db")+"'}\nlocal: {principal: {subject: dev, groups: [dev]}}\naccess: {writers: [dev], admins: [ops]}\n")
	out := filepath.Join(dir, "b.tar.gz")
	if _, err := s.run("admin", "export", "--out", out); !errors.Is(err, skills.ErrForbidden) {
		t.Fatalf("err %v", err)
	}
	for _, f := range []string{"x.db", "b.tar.gz"} {
		if _, err := os.Stat(filepath.Join(dir, f)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s exists after a refused run: %v", f, err)
		}
	}
}

func TestAdminRefusesRemote(t *testing.T) {
	_, _, err := run(t, "remote: {url: 'https://skills.example.com'}\n", "admin", "import", "x.tar.gz")
	if cli.ExitCode(err) != cli.ExitConfig {
		t.Fatalf("err %v", err)
	}
}

func TestAdminImportRejectsGarbage(t *testing.T) {
	s := newSession(t, "")
	bad := filepath.Join(t.TempDir(), "bad.tar.gz")
	if err := os.WriteFile(bad, []byte("not an archive"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.run("admin", "import", bad); !errors.Is(err, skills.ErrInvalid) {
		t.Fatalf("err %v", err)
	}
}
