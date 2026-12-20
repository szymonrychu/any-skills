package cli_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/szymonrychu/any-skills/internal/cli"
	"github.com/szymonrychu/any-skills/internal/config"
	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

func TestAdminRoundTripOfTheEmptySchema(t *testing.T) {
	src := newSession(t, "")
	archive := filepath.Join(t.TempDir(), "b.tar.gz")
	out := src.mustRun("admin", "export", "--out", archive)
	if !strings.Contains(out, "13 tables, 0 rows (sqlite, schema 5)") {
		t.Fatalf("export out %q", out)
	}
	dst := newSession(t, "")
	if out := dst.mustRun("admin", "import", archive); !strings.Contains(out, "(sqlite, schema 5)") {
		t.Fatalf("import out %q", out)
	}
	dst.mustRun("admin", "import", "--replace", archive)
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

func TestAdminReindexPrintsRelinkedAndEdited(t *testing.T) {
	dir := t.TempDir()
	db := "file:" + filepath.Join(dir, "x.db")
	s := newSession(t, "database: {url: '"+db+"'}\n")
	path := filepath.Join(t.TempDir(), "cfg.yaml")
	if err := os.WriteFile(path, []byte(s.yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := config.Load(config.Options{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	e, err := engine.New(t.Context(), cfg, "")
	if err != nil {
		t.Fatal(err)
	}
	p := e.LocalPrincipal()
	if _, err := e.CreateCategory(t.Context(), p, "all"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.CreateSkill(t.Context(), p, skills.SkillInput{Name: "caller", Description: "Caller", Category: "all", Markdown: "# Caller\n"}); err != nil {
		t.Fatal(err)
	}
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(t.Context(), config.Database{Driver: "sqlite", URL: db})
	if err != nil {
		t.Fatal(err)
	}
	err = st.Tx(t.Context(), func(tx *store.Tx) error {
		sk, err := tx.SkillByName(t.Context(), p.TenantID, "caller")
		if err != nil {
			return err
		}
		sk.Source = &store.SkillSource{Repo: "owner/repo", Path: "skills/caller", Version: "main", SHA: "abc", Digest: "stale"}
		return tx.UpdateSkillRow(t.Context(), p.TenantID, sk)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	if out := s.mustRun("admin", "reindex"); out != "relinked 1\nedited caller\ncopied caller-local\n" {
		t.Fatalf("reindex %q", out)
	}
}
