package cli

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestExportRefusesUnsafeNames(t *testing.T) {
	for _, tc := range []struct {
		name  string
		files []putFile
		bad   bool
	}{
		{"plain", []putFile{{path: "SKILL.md"}, {path: "scripts/run.sh"}}, false},
		{"dotdot", []putFile{{path: "../x"}}, true},
		{"absolute", []putFile{{path: "/etc/x"}}, true},
		{"drive relative", []putFile{{path: "C:x"}}, true},
		{"drive relative folder", []putFile{{path: "C:/x"}}, true},
		{"windows device", []putFile{{path: "scripts/NUL.txt"}}, true},
		{"stream", []putFile{{path: "a.txt:b"}}, true},
		{"backslash", []putFile{{path: `a\b`}}, true},
		{"case twins", []putFile{{path: "SKILL.md"}, {path: "docs/a.md"}, {path: "docs/A.md"}}, true},
		{"file and folder twins", []putFile{{path: "SKILL.md"}, {path: "ref"}, {path: "REF/b.md"}}, true},
		{"supporting file named like the skill file", []putFile{{path: "SKILL.md"}, {path: "skill.md"}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "out")
			err := writeExport(dir, tc.files, false)
			if tc.bad != (err != nil) {
				t.Fatalf("err %v", err)
			}
			if tc.bad {
				if _, serr := os.Stat(dir); !errors.Is(serr, os.ErrNotExist) {
					t.Fatalf("the folder was left behind: %v", serr)
				}
			}
		})
	}
}

func TestExportDoesNotFollowSymlinks(t *testing.T) {
	base := t.TempDir()
	outside := filepath.Join(base, "outside")
	if err := os.Mkdir(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(base, "out")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "scripts")); err != nil {
		t.Skip("no symlinks here")
	}
	if err := os.Symlink(filepath.Join(outside, "target"), filepath.Join(dir, "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	err := writeExport(dir, []putFile{{path: "scripts/x.sh", content: []byte("x")}}, true)
	if err == nil {
		t.Fatal("wrote through a symlinked folder")
	}
	err = writeExport(dir, []putFile{{path: "SKILL.md", content: []byte("x")}}, true)
	if err == nil {
		t.Fatal("wrote through a symlinked file")
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Fatalf("something landed outside: %v", entries)
	}
}

func TestExportOverwriteReplacesOnlySameNames(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "out")
	if err := writeExport(dir, []putFile{{path: "SKILL.md", content: []byte("one")}, {path: "a/b.sh", content: []byte("x"), executable: true}}, false); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "mine.txt"), []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeExport(dir, []putFile{{path: "SKILL.md", content: []byte("two")}}, false); err == nil {
		t.Fatal("overwrote without the flag")
	}
	if err := writeExport(dir, []putFile{{path: "SKILL.md", content: []byte("two")}}, true); err != nil {
		t.Fatal(err)
	}
	for f, want := range map[string]string{"SKILL.md": "two", "mine.txt": "keep", "a/b.sh": "x"} {
		if b, _ := os.ReadFile(filepath.Join(dir, f)); string(b) != want {
			t.Errorf("%s = %q, want %q", f, b, want)
		}
	}
	if st, _ := os.Stat(filepath.Join(dir, "a", "b.sh")); st.Mode().Perm()&0o100 == 0 {
		t.Errorf("the executable bit is lost: %v", st.Mode())
	}
}
