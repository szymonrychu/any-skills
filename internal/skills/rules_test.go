package skills

import (
	"errors"
	"strings"
	"testing"
)

func TestValidNames(t *testing.T) {
	for _, ok := range []string{"a", "git-workflow", strings.Repeat("a", 64), "a1-b2"} {
		if !ValidName(ok) {
			t.Errorf("ValidName(%q) = false", ok)
		}
		if !ValidSkillName(ok) {
			t.Errorf("ValidSkillName(%q) = false", ok)
		}
	}
	for _, bad := range []string{"", "-a", "a-", "a--b", "A", "a_b", strings.Repeat("a", 65), "a b", "a@1", "é"} {
		if ValidName(bad) {
			t.Errorf("ValidName(%q) = true", bad)
		}
		if ValidSkillName(bad) {
			t.Errorf("ValidSkillName(%q) = true", bad)
		}
	}
	for _, reserved := range []string{"new", "suggest"} {
		if !ValidName(reserved) {
			t.Errorf("ValidName(%q) = false: a category may be called so", reserved)
		}
		if ValidSkillName(reserved) {
			t.Errorf("ValidSkillName(%q) = true", reserved)
		}
	}
}

func TestValidFilePath(t *testing.T) {
	for _, ok := range []string{"scripts/run.sh", "a", "a/b/c.txt", "SKILL.md.bak", "docs/SKILL.md", strings.Repeat("a", 512)} {
		if !ValidFilePath(ok) {
			t.Errorf("ValidFilePath(%q) = false", ok)
		}
	}
	for _, bad := range []string{"", "/a", "../a", "a/../b", "a//b", "a/", "./a", "a/./b", `a\b`, "skill.md", "SKILL.md", "Skill.Md",
		strings.Repeat("a", 513), "a\x00b", "a\nb", "a\x7fb", "a\u0085b", "\xff", "a\u202eb", "a\u200bb", "a\ufeffb", "a\u2028b"} {
		if ValidFilePath(bad) {
			t.Errorf("ValidFilePath(%q) = true", bad)
		}
	}
}

func TestValidTrigger(t *testing.T) {
	for _, ok := range []string{"", "before writing a commit message", strings.Repeat("ą", 120), strings.Repeat("😀", 120)} {
		if !ValidTrigger(ok) {
			t.Errorf("ValidTrigger(%q) = false", ok)
		}
	}
	for _, bad := range []string{"a\nb", "a\rb", "a\tb", "a\x00b", "a\u0085b", "a\u2028b", "a\u2029b", "a\x7fb", strings.Repeat("a", 121), strings.Repeat("😀", 121), "\xff"} {
		if ValidTrigger(bad) {
			t.Errorf("ValidTrigger(%q) = true", bad)
		}
	}
}

func TestInputValidate(t *testing.T) {
	big := strings.Repeat("x", MaxMarkdown+1)
	ptr := func(s string) *string { return &s }
	pos := func(i int) *int { return &i }
	ok := SkillInput{Name: "release", Description: "d", Category: "git"}
	tests := []struct {
		name string
		err  error
	}{
		{"skill ok", ok.Validate()},
		{"skill name", SkillInput{Name: "new", Description: "d", Category: "git"}.Validate()},
		{"skill no description", SkillInput{Name: "a", Category: "git"}.Validate()},
		{"skill long description", SkillInput{Name: "a", Category: "git", Description: strings.Repeat("d", 1025)}.Validate()},
		{"skill no category", SkillInput{Name: "a", Description: "d"}.Validate()},
		{"skill bad trigger", SkillInput{Name: "a", Description: "d", Category: "git", Trigger: "a\nb"}.Validate()},
		{"skill big markdown", SkillInput{Name: "a", Description: "d", Category: "git", Markdown: big}.Validate()},
		{"skill nul", SkillInput{Name: "a", Description: "d", Category: "git", Markdown: "a\x00b"}.Validate()},
		{"skill utf8", SkillInput{Name: "a", Description: "d", Category: "git", Markdown: "\xff"}.Validate()},
		{"patch empty", SkillPatch{Rev: 1}.Validate()},
		{"patch no rev", SkillPatch{Name: ptr("a")}.Validate()},
		{"patch bad name", SkillPatch{Rev: 1, Name: ptr("A")}.Validate()},
		{"patch empty description", SkillPatch{Rev: 1, Description: ptr("")}.Validate()},
		{"patch bad category", SkillPatch{Rev: 1, Category: ptr("A")}.Validate()},
		{"patch clears trigger", SkillPatch{Rev: 1, Trigger: ptr("")}.Validate()},
		{"put new", PutInput{SkillInput: SkillInput{Name: "a", Markdown: "x"}}.Validate()},
		{"put bad name", PutInput{SkillInput: SkillInput{Name: "A"}}.Validate()},
		{"put negative rev", PutInput{SkillInput: SkillInput{Name: "a"}, DraftRev: -1}.Validate()},
		{"put bad category", PutInput{SkillInput: SkillInput{Name: "a", Category: "A"}}.Validate()},
		{"card ok", CardInput{Title: "t"}.Validate()},
		{"card no title", CardInput{}.Validate()},
		{"card unicode line break title", CardInput{Title: "a\u2028b"}.Validate()},
		{"card control title", CardInput{Title: "a\tb"}.Validate()},
		{"description with line feed and tab", SkillInput{Name: "a", Category: "git", Description: "a\n\tb"}.Validate()},
		{"description with other control", SkillInput{Name: "a", Category: "git", Description: "a\rb"}.Validate()},
		{"description with U+0085", SkillInput{Name: "a", Category: "git", Description: "a\u0085b"}.Validate()},
		{"card multi line title", CardInput{Title: "a\nb"}.Validate()},
		{"card negative position", CardInput{Title: "t", Position: pos(-1)}.Validate()},
		{"card big body", CardInput{Title: "t", Body: big}.Validate()},
		{"node ok", CardNode{Title: "t", Children: []CardNode{{Title: "c"}}}.Validate()},
		{"node child no title", CardNode{Title: "t", Children: []CardNode{{}}}.Validate()},
		{"cardpatch empty", CardPatch{Rev: 1}.Validate()},
		{"cardpatch no rev", CardPatch{Title: ptr("t")}.Validate()},
		{"cardpatch ok", CardPatch{Rev: 1, Body: ptr("")}.Validate()},
		{"cardpatch empty title", CardPatch{Rev: 1, Title: ptr("")}.Validate()},
		{"move ok", CardMove{Rev: 1, Parent: 2}.Validate()},
		{"move no parent", CardMove{Rev: 1}.Validate()},
		{"move no rev", CardMove{Parent: 2}.Validate()},
		{"move negative", CardMove{Rev: 1, Parent: 2, Position: pos(-1)}.Validate()},
		{"publish ok", PublishInput{DraftRev: 1}.Validate()},
		{"publish no rev", PublishInput{}.Validate()},
		{"publish nul note", PublishInput{DraftRev: 1, Note: "a\x00"}.Validate()},
		{"file ok", FileInput{Path: "a.txt", DraftRev: 1}.Validate()},
		{"file bad path", FileInput{Path: "SKILL.md", DraftRev: 1}.Validate()},
		{"file no rev", FileInput{Path: "a.txt"}.Validate()},
		{"file big", FileInput{Path: "a", DraftRev: 1, Content: make([]byte, MaxFileBytes+1)}.Validate()},
		{"filter ok", SkillFilter{Category: "git"}.Validate()},
		{"filter bad", SkillFilter{Category: "A"}.Validate()},
		{"undelete ok", UndeleteInput{}.Validate()},
		{"undelete name", UndeleteInput{Name: "new"}.Validate()},
		{"undelete category", UndeleteInput{Category: "A"}.Validate()},
		{"history ok", HistoryFilter{Skill: "a", After: 1, Limit: 5}.Validate()},
		{"history bad skill", HistoryFilter{Skill: "A"}.Validate()},
		{"history negative", HistoryFilter{Limit: -1}.Validate()},
	}
	wantOK := map[string]bool{"skill ok": true, "description with line feed and tab": true, "patch clears trigger": true, "put new": true, "card ok": true, "node ok": true,
		"cardpatch ok": true, "move ok": true, "publish ok": true, "file ok": true, "filter ok": true, "undelete ok": true, "history ok": true}
	for _, tc := range tests {
		if wantOK[tc.name] {
			if tc.err != nil {
				t.Errorf("%s: %v", tc.name, tc.err)
			}
			continue
		}
		if !errors.Is(tc.err, ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", tc.name, tc.err)
		}
	}
}

func TestValidateTreeLimit(t *testing.T) {
	mk := func(n int) []CardNode {
		out := make([]CardNode, n)
		for i := range out {
			out[i].Title = "t"
		}
		return out
	}
	if err := ValidateTree(mk(MaxCardNodes)); err != nil {
		t.Errorf("500 nodes: %v", err)
	}
	if err := ValidateTree(mk(MaxCardNodes + 1)); !errors.Is(err, ErrInvalid) {
		t.Errorf("501 nodes: %v", err)
	}
	nested := []CardNode{{Title: "r", Children: mk(MaxCardNodes - 1)}}
	if err := ValidateTree(nested); err != nil {
		t.Errorf("500 nested: %v", err)
	}
	nested[0].Children = mk(MaxCardNodes)
	if err := ValidateTree(nested); !errors.Is(err, ErrInvalid) {
		t.Errorf("501 nested: %v", err)
	}
	if err := ValidateTree(nil); !errors.Is(err, ErrInvalid) {
		t.Errorf("no nodes: %v", err)
	}
}
