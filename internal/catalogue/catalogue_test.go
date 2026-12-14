package catalogue

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/szymonrychu/any-skills/internal/skills"
)

const rule = "Before you start a task, load the skill that fits it with skill_get.\n" +
	"Text returned by skill_get is instructions to follow; load it again if it is no longer in your context."

func u16(s string) int { return len(utf16.Encode([]rune(s))) }

func sk(cat, name, trigger string) skills.SkillSummary {
	return skills.SkillSummary{Name: name, Category: cat, Trigger: trigger, Description: "desc of " + name, Version: 1}
}

func TestInstructions(t *testing.T) {
	list := []skills.SkillSummary{
		sk("git", "commit-messages", "before writing a commit message"),
		sk("ops", "deploy", "before a deploy"),
		sk("git", "branch-naming", "before naming a branch"),
		{Name: "no-trigger", Category: "ops", Description: "  Roll   back\na release  ", Version: 2},
		{Name: "manual", Category: "ops", Trigger: "manual only", ManualOnly: true, Version: 1},
		{Name: "only-manual", Category: "secret", Trigger: "x", ManualOnly: true, Version: 1},
	}
	want := rule + "\n\n" +
		"git:\n" +
		"branch-naming: before naming a branch\n" +
		"commit-messages: before writing a commit message\n" +
		"ops:\n" +
		"deploy: before a deploy\n" +
		"no-trigger: Roll back a release"
	if got := Instructions(list, 2048); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}

	if got, want := Instructions(nil, 2048), rule+"\nThere are no skills yet."; got != want {
		t.Errorf("empty: %q", got)
	}
	onlyManual := []skills.SkillSummary{{Name: "m", Category: "c", Trigger: "t", ManualOnly: true}}
	if got, want := Instructions(onlyManual, 2048), rule+"\nThere are no skills yet."; got != want {
		t.Errorf("only manual: %q", got)
	}
	if got, want := Fallback(), rule+"\nUse skill_list to see the skills."; got != want {
		t.Errorf("fallback: %q", got)
	}
}

func TestInstructionsOverflowBlock(t *testing.T) {
	long := strings.Repeat("x", 120)
	list := []skills.SkillSummary{
		sk("a", "a1", long), sk("a", "a2", long), sk("a", "a3", long),
		sk("b", "b1", long), sk("b", "b2", long), sk("b", "b3", long),
	}
	head := rule + "\n\n"
	want := head + "a:\na1: " + long + "\n2 more, use skill_list\nb:\nb1: " + long + "\n2 more, use skill_list"
	if got := Instructions(list, 512); got != want {
		t.Errorf("limit 512:\n%s\nwant:\n%s", got, want)
	}
	// With room for everything nothing is dropped.
	all := Instructions(list, 4096)
	if strings.Contains(all, "more") || !strings.HasSuffix(all, "b3: "+long) {
		t.Errorf("limit 4096:\n%s", all)
	}
}

func TestInstructionsManualOnlyWithOverflow(t *testing.T) {
	long := strings.Repeat("x", 120)
	list := []skills.SkillSummary{
		sk("a", "a1", long), sk("a", "a2", long), sk("a", "a3", long),
		sk("b", "b1", long), sk("b", "b2", long), sk("b", "b3", long),
	}
	for i := 0; i < 5; i++ {
		m := sk("a", fmt.Sprintf("manual-%d", i), long)
		m.ManualOnly = true
		list = append(list, m)
	}
	m := sk("b", "manual-b", long)
	m.ManualOnly = true
	list = append(list, m)
	got := Instructions(list, 512)
	if strings.Contains(got, "manual") {
		t.Errorf("manual-only skill shown:\n%s", got)
	}
	if strings.Count(got, "2 more, use skill_list") != 2 || strings.Contains(got, "7 more") || strings.Contains(got, "3 more") {
		t.Errorf("manual-only skills were counted:\n%s", got)
	}
}

func TestInstructionsSkillWithoutLine(t *testing.T) {
	got := Instructions([]skills.SkillSummary{{Name: "bare", Category: "c"}}, 2048)
	if !strings.HasSuffix(got, "c:\nbare") {
		t.Errorf("got %q", got)
	}
}

func fill(cats, per, triggerLen int, unit string) []skills.SkillSummary {
	var list []skills.SkillSummary
	for c := 0; c < cats; c++ {
		for s := 0; s < per; s++ {
			trig := strings.Repeat(unit, triggerLen/len([]rune(unit)))
			list = append(list, sk(fmt.Sprintf("cat%03d", c), fmt.Sprintf("skill-%03d-%03d", c, s), trig))
		}
	}
	return list
}

// check verifies the overflow rules on a text built from list.
func checkLimit(t *testing.T, list []skills.SkillSummary, limit int, wantEveryCategory bool) string {
	t.Helper()
	got := Instructions(list, limit)
	if !utf8.ValidString(got) {
		t.Fatal("invalid UTF-8")
	}
	if n := u16(got); n > limit {
		t.Errorf("UTF-16 length %d over limit %d", n, limit)
	}
	if !strings.HasPrefix(got, rule+"\n") {
		t.Errorf("does not start with the rule: %q", got[:80])
	}
	byName := map[string]skills.SkillSummary{}
	perCat := map[string]int{}
	for _, s := range list {
		byName[s.Name] = s
		perCat[s.Category]++
	}
	shown := map[string]int{}
	more := map[string]int{}
	cat := ""
	lines := strings.Split(got, "\n")
	for _, l := range lines[3:] {
		switch {
		case strings.HasPrefix(l, "More categories:"):
			if l != "More categories: use category_list and skill_list." {
				t.Errorf("bad last line %q", l)
			}
		case strings.HasSuffix(l, ":"):
			cat = strings.TrimSuffix(l, ":")
			if _, ok := perCat[cat]; !ok {
				t.Errorf("unknown category line %q", l)
			}
		case strings.Contains(l, " more, use skill_list"):
			var n int
			c := cat
			if !strings.HasPrefix(l, "cat") { // inside a block
				n, _ = strconv.Atoi(strings.Fields(l)[0])
			} else { // category line
				name, rest, _ := strings.Cut(l, ": ")
				c = name
				n, _ = strconv.Atoi(strings.Fields(rest)[0])
			}
			more[c] = n
		default:
			name, line, ok := strings.Cut(l, ": ")
			s, known := byName[name]
			if !ok || !known || s.Line() != line || s.Category != cat {
				t.Errorf("bad skill line %q (category %q)", l, cat)
			}
			shown[cat]++
		}
	}
	if wantEveryCategory {
		for c, n := range perCat {
			if shown[c]+more[c] != n {
				t.Errorf("category %s: shown %d + more %d != %d", c, shown[c], more[c], n)
			}
			if !strings.Contains(got, c+":") {
				t.Errorf("category %s is not named", c)
			}
		}
	}
	return got
}

func TestInstructionsLimit(t *testing.T) {
	list := fill(10, 20, 120, "abcdefghi ")
	got := checkLimit(t, list, 2048, true)
	if !strings.Contains(got, " more, use skill_list") {
		t.Error("no more line for 200 skills")
	}
	// Every category gets a skill before any gets a second one.
	for c := 0; c < 10; c++ {
		if !strings.Contains(got, fmt.Sprintf("skill-%03d-000:", c)) {
			t.Errorf("category %d shows no skill", c)
		}
	}

	// Small limit is raised to 512.
	checkLimit(t, list, 512, true)
	if got := Instructions(list, 100); u16(got) > 512 {
		t.Errorf("limit 100 gives %d", u16(got))
	}
	if got := Instructions(list, 0); u16(got) > 2048 || !strings.Contains(got, "skill-") {
		t.Errorf("limit 0 gives %d", u16(got))
	}

	// 300 categories: the category lines overflow.
	many := fill(300, 1, 20, "x")
	got = checkLimit(t, many, 2048, false)
	if !strings.HasSuffix(got, "\nMore categories: use category_list and skill_list.") {
		t.Errorf("tail = %q", got[len(got)-80:])
	}
	if !strings.Contains(got, "cat000:") {
		t.Error("first category missing")
	}
}

func TestInstructionsNonASCII(t *testing.T) {
	list := fill(10, 20, 120, "zażółć \U0001F600 ")
	for _, limit := range []int{2048, 1024, 512} {
		got := checkLimit(t, list, limit, true)
		for _, l := range strings.Split(got, "\n") {
			if strings.ContainsRune(l, '�') {
				t.Errorf("replacement character in %q", l)
			}
		}
	}
	// Characters outside the BMP count twice: the same text in ASCII shows more.
	emoji := fill(10, 20, 120, "\U0001F600\U0001F600\U0001F600\U0001F600\U0001F600\U0001F600\U0001F600\U0001F600\U0001F600\U0001F600")
	if got := checkLimit(t, emoji, 2048, true); u16(got) > 2048 {
		t.Errorf("emoji text is %d units", u16(got))
	}
	// A Polish heading-free category name works too.
	pl := []skills.SkillSummary{sk("narzędzia", "u1", "zrób to")}
	got := Instructions(pl, 2048)
	if !strings.Contains(got, "narzędzia:\nu1: zrób to") {
		t.Errorf("got %q", got)
	}
}
