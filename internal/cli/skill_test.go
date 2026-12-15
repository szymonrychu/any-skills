package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/szymonrychu/any-skills/internal/cli"
	"github.com/szymonrychu/any-skills/internal/config"
	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
	"github.com/szymonrychu/any-skills/internal/store/storetest"
)

const sampleSkill = "---\nname: release\ndescription: Cut a release of the service\n---\n# Release\r\n\nRun the script, then tag.\n\n## Steps\n\n1. Check `scripts/run.sh`.\n"

// skillFolder writes a skill folder with a supporting script and a binary file.
func skillFolder(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "release")
	if err := os.MkdirAll(filepath.Join(dir, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	for f, c := range map[string]string{"SKILL.md": sampleSkill, "scripts/run.sh": "#!/bin/sh\necho hi\n", "data.bin": "\xff\xfe\x80"} {
		mode := os.FileMode(0o644)
		if strings.HasSuffix(f, ".sh") {
			mode = 0o755
		}
		if err := os.WriteFile(filepath.Join(dir, f), []byte(c), mode); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func sessions(t *testing.T) map[string]*session {
	return map[string]*session{"local": newSession(t, ""), "remote": remoteSession(t)}
}

func TestPutThenExportIsIdentical(t *testing.T) {
	for name, s := range sessions(t) {
		t.Run(name, func(t *testing.T) {
			src := skillFolder(t)
			s.mustRun("category", "create", "ops")
			if out := s.mustRun("skill", "put", "release", src, "--category", "ops", "--note", "first"); out != "published release version 1\n" {
				t.Fatalf("put %q", out)
			}
			out := filepath.Join(t.TempDir(), "out")
			s.mustRun("skill", "export", "release", out)
			for _, f := range []string{"SKILL.md", "scripts/run.sh", "data.bin"} {
				want, _ := os.ReadFile(filepath.Join(src, f))
				got, err := os.ReadFile(filepath.Join(out, f))
				if err != nil || !bytes.Equal(got, want) {
					t.Errorf("%s: %q, want %q (%v)", f, got, want, err)
				}
			}
			// Windows file systems keep no executable bit: a folder read there
			// has none to store and an exported file has none to show. Content
			// is compared above on every system; the bit only where it exists.
			if runtime.GOOS != "windows" {
				if st, _ := os.Stat(filepath.Join(out, "scripts", "run.sh")); st.Mode().Perm()&0o100 == 0 {
					t.Errorf("run.sh lost its executable bit")
				}
				var f skills.File
				if err := json.Unmarshal([]byte(s.mustRun("-o", "json", "skill", "get", "release", "--file", "scripts/run.sh")), &f); err != nil || !f.Executable {
					t.Errorf("the stored executable flag did not survive put then get: %v %+v", err, f.FileInfo)
				}
			}
			if got := s.mustRun("skill", "get", "release"); got != sampleSkill {
				t.Errorf("get %q", got)
			}
			// A second put of a changed folder needs the draft revision and makes version 2.
			if _, err := s.run("skill", "put", "release", src); err == nil || !strings.Contains(err.Error(), "release exists: pass draft_rev (now ") {
				t.Fatalf("put without a revision: %v", err)
			}
			var drafts []skills.SkillSummary
			if err := json.Unmarshal([]byte(s.mustRun("-o", "json", "skill", "list", "--drafts")), &drafts); err != nil || len(drafts) != 1 || drafts[0].Version != 1 {
				t.Fatalf("list %v %+v", err, drafts)
			}
		})
	}
}

func TestPutOfASingleFileAndStdin(t *testing.T) {
	s := newSession(t, "")
	s.mustRun("category", "create", "ops")
	s.stdin = sampleSkill
	if out := s.mustRun("skill", "put", "release", "-", "--category", "ops"); out != "published release version 1\n" {
		t.Fatalf("put %q", out)
	}
	if got := s.mustRun("skill", "get", "release", "--version", "1"); got != sampleSkill {
		t.Fatalf("get %q", got)
	}
	if out := s.mustRun("skill", "versions", "release"); !strings.HasPrefix(out, "v1\t") {
		t.Fatalf("versions %q", out)
	}
	if out := s.mustRun("skill", "list", "--search", "release"); !strings.HasPrefix(out, "release\tops\tv1") {
		t.Fatalf("search %q", out)
	}
}

func TestExportRefusesExistingFolder(t *testing.T) {
	s := newSession(t, "")
	s.mustRun("category", "create", "ops")
	s.mustRun("skill", "put", "release", skillFolder(t), "--category", "ops")
	out := filepath.Join(t.TempDir(), "out")
	if err := os.Mkdir(out, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "SKILL.md"), []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := s.run("skill", "export", "release", out)
	if err == nil || !strings.Contains(err.Error(), "already exists; pass --overwrite") {
		t.Fatalf("err %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(out, "SKILL.md")); string(b) != "mine" {
		t.Fatalf("the file was replaced: %q", b)
	}
	s.mustRun("skill", "export", "release", out, "--overwrite")
	if b, _ := os.ReadFile(filepath.Join(out, "SKILL.md")); string(b) != sampleSkill {
		t.Fatalf("not replaced with the flag: %q", b)
	}
}

func TestErrorsOnStderrExitCodes(t *testing.T) {
	for name, s := range sessions(t) {
		t.Run(name, func(t *testing.T) {
			s.mustRun("category", "create", "ops")
			s.mustRun("skill", "put", "release", skillFolder(t), "--category", "ops")
			_, err := s.run("skill", "get", "relase")
			if err == nil || err.Error() != `no skill is named "relase"; valid names: release` || cli.ExitCode(err) != cli.ExitRuntime || !errors.Is(err, skills.ErrNotFound) {
				t.Fatalf("unknown skill: %v", err)
			}
			_, err = s.run("skill", "put", "release", skillFolder(t), "--draft-rev", "1")
			if err == nil || !strings.HasPrefix(err.Error(), "the draft of release changed since revision 1 (now ") || !errors.Is(err, skills.ErrConflict) {
				t.Fatalf("stale put: %v", err)
			}
			if _, err = s.run("skill", "restore", "release"); cli.ExitCode(err) != cli.ExitUsage {
				t.Fatalf("restore without a version: %v", err)
			}
		})
	}
}

func TestCategoryCommands(t *testing.T) {
	s := newSession(t, "")
	s.mustRun("category", "create", "git")
	s.mustRun("category", "rename", "git", "vcs")
	if out := s.mustRun("category", "list"); out != "vcs\t0 skills\trev 2\n" {
		t.Fatalf("list %q", out)
	}
	s.mustRun("category", "delete", "vcs")
	var cats []skills.Category
	if err := json.Unmarshal([]byte(s.mustRun("-o", "json", "category", "list")), &cats); err != nil || cats == nil || len(cats) != 0 {
		t.Fatalf("empty list: %v %v", err, cats)
	}
	if _, err := s.run("category", "delete", "vcs"); err == nil || !errors.Is(err, skills.ErrNotFound) {
		t.Fatalf("delete twice: %v", err)
	}
}

func TestDeleteKeepsAndSaysSo(t *testing.T) {
	s := newSession(t, "")
	s.mustRun("category", "create", "ops")
	s.mustRun("skill", "put", "release", skillFolder(t), "--category", "ops")
	if out := s.mustRun("skill", "delete", "release"); !strings.Contains(out, "kept; an admin can bring it back in the web UI") {
		t.Fatalf("delete %q", out)
	}
	if _, err := s.run("skill", "get", "release"); !errors.Is(err, skills.ErrNotFound) {
		t.Fatalf("after delete: %v", err)
	}
}

func TestAdminTenantPurgeCommand(t *testing.T) {
	dir := t.TempDir()
	db := "file:" + filepath.Join(dir, "x.db")
	s := newSession(t, "database: {url: '"+db+"'}\n")
	st, err := store.Open(context.Background(), config.Database{Driver: "sqlite", URL: db})
	if err != nil {
		t.Fatal(err)
	}
	storetest.Fill(t, st, "a")
	storetest.Fill(t, st, "b")
	dump := func(tenant string) []string {
		var rows []string
		if err := st.ExportBackup(context.Background(), func(table string, row map[string]any) error {
			if row["tenant_id"] == tenant {
				b, _ := json.Marshal(row)
				rows = append(rows, table+string(b))
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return rows
	}
	aBefore := dump("a")
	if len(aBefore) == 0 || len(dump("b")) != len(aBefore) {
		t.Fatalf("filled %d and %d rows", len(aBefore), len(dump("b")))
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	reopen := func() *store.Store {
		st, err := store.Open(context.Background(), config.Database{Driver: "sqlite", URL: db})
		if err != nil {
			t.Fatal(err)
		}
		return st
	}

	out, err := s.run("admin", "tenant-purge", "b")
	if cli.ExitCode(err) != cli.ExitUsage || err == nil || err.Error() != "nothing deleted; pass --yes to delete these rows" || !strings.Contains(out, "skills") || strings.Contains(out, " 0 rows") {
		t.Fatalf("without --yes: %v %q", err, out)
	}
	st = reopen()
	if len(dump("b")) == 0 {
		t.Fatal("rows were deleted without --yes")
	}
	_ = st.Close()

	out = s.mustRun("admin", "tenant-purge", "b", "--yes")
	if !strings.Contains(out, "skills") || strings.Contains(out, "\n0 rows") {
		t.Fatalf("purge %q", out)
	}
	st = reopen()
	if len(dump("b")) != 0 || strings.Join(dump("a"), "\n") != strings.Join(aBefore, "\n") {
		t.Fatal("b is not gone, or a changed")
	}
	_ = st.Close()
	if out = s.mustRun("admin", "tenant-purge", "b", "--yes"); out != "0 rows\n" {
		t.Fatalf("second run %q", out)
	}
	if out, err = s.run("admin", "tenant-purge", "b"); out != "0 rows\n" || cli.ExitCode(err) != cli.ExitUsage {
		t.Fatalf("second run without --yes: %v %q", err, out)
	}

	cfgd := newSession(t, "tenancy: {tenants: [{name: live, groups: [g]}]}\n")
	if _, err := cfgd.run("admin", "tenant-purge", "live", "--yes"); cli.ExitCode(err) != cli.ExitConfig || !strings.Contains(err.Error(), "tenant live is still configured: remove it from the config first") {
		t.Fatalf("configured tenant: %v", err)
	}
	remote := newSession(t, "remote: {url: 'https://skills.example.com'}\n")
	if _, err := remote.run("admin", "tenant-purge", "b", "--yes"); cli.ExitCode(err) != cli.ExitConfig {
		t.Fatalf("remote: %v", err)
	}
	if _, err := s.run("admin", "tenant-purge", "Bad Name", "--yes"); cli.ExitCode(err) != cli.ExitUsage {
		t.Fatalf("bad name: %v", err)
	}
}

// A folder put whose publish is refused leaves nothing behind.
func TestRefusedFolderPutUndoesItself(t *testing.T) {
	hidden := "echo\u200b hi\n"
	fresh := map[string]func(t *testing.T) *session{
		"local":  func(t *testing.T) *session { return newSession(t, "") },
		"remote": remoteSession,
	}
	for name, mk := range fresh {
		t.Run(name+" new skill", func(t *testing.T) {
			s := mk(t)
			s.mustRun("category", "create", "ops")
			src := skillFolder(t)
			if err := os.WriteFile(filepath.Join(src, "scripts", "run.sh"), []byte(hidden), 0o755); err != nil {
				t.Fatal(err)
			}
			_, err := s.run("skill", "put", "release", src, "--category", "ops")
			if err == nil || !strings.Contains(err.Error(), "hidden character U+200B") || !strings.Contains(err.Error(), "nothing was kept") {
				t.Fatalf("err %v", err)
			}
			if _, err := s.run("skill", "get", "release"); !errors.Is(err, skills.ErrNotFound) {
				t.Fatalf("the new skill is still there: %v", err)
			}
		})
		t.Run(name+" existing skill", func(t *testing.T) {
			s := mk(t)
			s.mustRun("category", "create", "ops")
			src := skillFolder(t)
			s.mustRun("skill", "put", "release", src, "--category", "ops")
			_, err := s.run("skill", "put", "release", src)
			m := regexp.MustCompile(`now (\d+)\)`).FindStringSubmatch(fmt.Sprint(err))
			if m == nil {
				t.Fatalf("no revision in %v", err)
			}
			if err := os.WriteFile(filepath.Join(src, "scripts", "run.sh"), []byte(hidden), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(src, "extra.txt"), []byte("new"), 0o644); err != nil {
				t.Fatal(err)
			}
			_, err = s.run("skill", "put", "release", src, "--draft-rev", m[1])
			if err == nil || !strings.Contains(err.Error(), "hidden character U+200B") || !strings.Contains(err.Error(), "nothing was kept") {
				t.Fatalf("err %v", err)
			}
			// The draft is what version 1 was: publishing it gives the old script and no extra file.
			s.mustRun("skill", "publish", "release")
			out := filepath.Join(t.TempDir(), "out")
			s.mustRun("skill", "export", "release", out)
			if b, _ := os.ReadFile(filepath.Join(out, "scripts", "run.sh")); string(b) != "#!/bin/sh\necho hi\n" {
				t.Errorf("run.sh = %q", b)
			}
			if _, err := os.Stat(filepath.Join(out, "extra.txt")); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("extra.txt was kept: %v", err)
			}
		})
	}
}
