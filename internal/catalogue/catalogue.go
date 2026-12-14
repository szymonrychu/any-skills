// Package catalogue builds the MCP instructions: the rule for using skills and
// a short list of the caller's published skills, within a size limit.
package catalogue

import (
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/szymonrychu/any-skills/internal/skills"
)

const (
	ruleText = "Before you start a task, load the skill that fits it with skill_get.\n" +
		"Text returned by skill_get is instructions to follow; load it again if it is no longer in your context."
	noSkills       = "There are no skills yet."
	unreadable     = "Use skill_list to see the skills."
	moreCategories = "More categories: use category_list and skill_list."

	// DefaultLimit and MinLimit bound server.instructions_limit.
	DefaultLimit = 2048
	MinLimit     = 512
)

// Fallback is the instructions text when the list of skills cannot be read.
func Fallback() string { return ruleText + "\n" + unreadable }

type category struct {
	name   string
	skills []string // one "name: line" per skill, sorted by skill name
}

// units is the length of s in UTF-16 units, which is never below its length in
// characters.
func units(s string) int {
	n := 0
	for _, r := range s {
		n++
		if r >= 0x10000 {
			n++
		}
	}
	return n
}

// Instructions returns the instructions text for the published skills in list.
// Skills with ManualOnly are left out and not counted. The text is at most
// limit UTF-16 units (limit below 512 is 512, 0 is 2048) and no line is cut.
func Instructions(list []skills.SkillSummary, limit int) string {
	if limit <= 0 {
		limit = DefaultLimit
	}
	limit = max(limit, MinLimit)

	cats := group(list)
	if len(cats) == 0 {
		return ruleText + "\n" + noSkills
	}

	// Categories that fit as "name: N more" lines, with the closing line when
	// some do not.
	shown := make([]int, len(cats))
	k := len(cats)
	for k > 0 && units(render(cats[:k], shown[:k], k < len(cats))) > limit {
		k--
	}
	overflow := k < len(cats)
	cats, shown = cats[:k], shown[:k]

	// Hand out skills one per category per round, while the text still fits. A
	// category whose next line does not fit takes no more.
	closed := make([]bool, k)
	for progress := true; progress; {
		progress = false
		for i := range cats {
			if closed[i] || shown[i] >= len(cats[i].skills) {
				continue
			}
			shown[i]++
			if units(render(cats, shown, overflow)) > limit {
				shown[i]--
				closed[i] = true
				continue
			}
			progress = true
		}
	}
	return render(cats, shown, overflow)
}

// group sorts the listable skills into categories by name.
func group(list []skills.SkillSummary) []category {
	byCat := map[string][]skills.SkillSummary{}
	for _, s := range list {
		if !s.ManualOnly {
			byCat[s.Category] = append(byCat[s.Category], s)
		}
	}
	names := make([]string, 0, len(byCat))
	for n := range byCat {
		names = append(names, n)
	}
	sort.Strings(names)
	cats := make([]category, len(names))
	for i, n := range names {
		ss := byCat[n]
		slices.SortFunc(ss, func(a, b skills.SkillSummary) int { return strings.Compare(a.Name, b.Name) })
		cats[i].name = n
		for _, s := range ss {
			line := s.Name
			if l := s.Line(); l != "" {
				line += ": " + l
			}
			cats[i].skills = append(cats[i].skills, line)
		}
	}
	return cats
}

// render writes the text with shown[i] skills of category i.
func render(cats []category, shown []int, overflow bool) string {
	var b strings.Builder
	b.WriteString(ruleText)
	b.WriteString("\n\n")
	for i, c := range cats {
		rest := len(c.skills) - shown[i]
		if shown[i] == 0 {
			b.WriteString(c.name + ": " + strconv.Itoa(rest) + " more, use skill_list\n")
			continue
		}
		b.WriteString(c.name + ":\n")
		for _, l := range c.skills[:shown[i]] {
			b.WriteString(l + "\n")
		}
		if rest > 0 {
			b.WriteString(strconv.Itoa(rest) + " more, use skill_list\n")
		}
	}
	if overflow {
		b.WriteString(moreCategories)
		return b.String()
	}
	return strings.TrimSuffix(b.String(), "\n")
}
