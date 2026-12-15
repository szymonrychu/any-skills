package cli

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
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
		{"trailing dot", []putFile{{path: "a."}}, true},
		{"trailing space", []putFile{{path: "a "}}, true},
		{"NUL byte", []putFile{{path: "a\x00b"}}, true},
		{"console input", []putFile{{path: "CONIN$"}}, true},
		{"device with spaces and extension", []putFile{{path: "nul .txt"}}, true},
		{"skill file as a folder", []putFile{{path: "skill.md/x"}}, true},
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
	// Windows file systems keep no executable bit, so the mode is checked elsewhere only.
	if runtime.GOOS != "windows" {
		if st, _ := os.Stat(filepath.Join(dir, "a", "b.sh")); st.Mode().Perm()&0o100 == 0 {
			t.Errorf("the executable bit is lost: %v", st.Mode())
		}
	}
}

func TestExportFailingWriteKeepsWhatWasThere(t *testing.T) {
	// "x" is a file, so "x/y" cannot be written after it.
	files := []putFile{{path: "a.txt", content: []byte("a")}, {path: "x", content: []byte("x")}, {path: "x/y", content: []byte("y")}}
	fresh := filepath.Join(t.TempDir(), "out")
	if err := writeExport(fresh, files, false); err == nil {
		t.Fatal("no error")
	}
	if _, err := os.Stat(fresh); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the folder it created is still there: %v", err)
	}
	existing := filepath.Join(t.TempDir(), "out")
	if err := os.Mkdir(existing, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(existing, "keep.txt"), []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeExport(existing, files, true); err == nil {
		t.Fatal("no error")
	}
	if b, err := os.ReadFile(filepath.Join(existing, "keep.txt")); err != nil || string(b) != "keep" {
		t.Fatalf("the existing folder lost a file: %q %v", b, err)
	}
}
