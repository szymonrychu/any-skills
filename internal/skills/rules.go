package skills

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Limits (Global Constraints and C5).
const (
	MaxName        = 64       // skill and category names
	MaxDescription = 1024     // characters
	MaxTrigger     = MaxLine  // characters, one line
	MaxMarkdown    = 1 << 20  // SKILL.md and any markdown input, bytes
	MaxPath        = 512      // bytes of a file path
	MaxFiles       = 512      // files per skill
	MaxSkillBytes  = 16 << 20 // supporting files per skill
	MaxFileBytes   = MaxSkillBytes
	MaxCardNodes   = 500 // nodes of one card tree add
)

var nameRE = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

const nameHelp = "use lowercase letters, digits and single hyphens, 1 to 64 characters"

func invalid(format string, a ...any) error {
	return Refused(ErrInvalid, ErrInvalid.Error()+": "+fmt.Sprintf(format, a...))
}

// ValidName reports whether name can name a skill or a category: lowercase
// letters, digits and single hyphens, 1 to 64 characters.
func ValidName(name string) bool {
	return len(name) <= MaxName && nameRE.MatchString(name)
}

// ValidSkillName is ValidName without the names that collide with web routes.
func ValidSkillName(name string) bool {
	return ValidName(name) && name != "new" && name != "suggest"
}

// ValidFilePath reports whether p can be the path of a supporting file:
// relative, "/" as separator, no empty, "." or ".." part, no backslash or
// control character, at most 512 bytes, and not SKILL.md in any case.
func ValidFilePath(p string) bool {
	if p == "" || len(p) > MaxPath || !utf8.ValidString(p) || strings.EqualFold(p, "SKILL.md") {
		return false
	}
	for _, r := range p {
		if r == '\\' || isControl(r) || unicode.Is(unicode.Cf, r) {
			return false
		}
	}
	for part := range strings.SplitSeq(p, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

// ValidTrigger reports whether t can be a trigger line: one line of at most 120
// characters. An empty one is fine, the description stands in for it.
func ValidTrigger(t string) bool {
	return utf8.ValidString(t) && utf8.RuneCountInString(t) <= MaxTrigger && !strings.ContainsFunc(t, isControl)
}

// isControl is a control character (C0, DEL, C1 such as U+0085) or a Unicode
// line or paragraph separator (U+2028, U+2029): anything that breaks a line or
// does not belong in a one-line value.
func isControl(r rune) bool {
	return unicode.IsControl(r) || r == '\u2028' || r == '\u2029'
}

func checkName(what string, name string) error {
	if !ValidName(name) {
		return invalid("%q is not a %s name: %s", name, what, nameHelp)
	}
	return nil
}

func checkSkillName(name string) error {
	if !ValidSkillName(name) {
		return invalid("%q is not a skill name: %s, and not new or suggest", name, nameHelp)
	}
	return nil
}

func checkDescription(d string) error {
	// Line feeds and tabs are fine in a description; no other control character is.
	bad := func(r rune) bool { return r != '\n' && r != '\t' && isControl(r) }
	if d == "" || utf8.RuneCountInString(d) > MaxDescription || !utf8.ValidString(d) || strings.ContainsFunc(d, bad) {
		return invalid("the description must be 1 to %d characters of text without control characters", MaxDescription)
	}
	return nil
}

func checkTrigger(t string) error {
	if !ValidTrigger(t) {
		return invalid("the trigger must be one line of at most %d characters", MaxTrigger)
	}
	return nil
}

// CheckMarkdown refuses markdown input over 1 MiB, with a NUL byte or that is
// not valid UTF-8.
func CheckMarkdown(s string) error {
	switch {
	case len(s) > MaxMarkdown:
		return invalid("the markdown is over %d bytes", MaxMarkdown)
	case !utf8.ValidString(s):
		return invalid("the markdown is not valid UTF-8")
	case strings.ContainsRune(s, 0):
		return invalid("the markdown holds a NUL byte")
	}
	return nil
}

func checkRev(what string, rev int) error {
	if rev < 1 {
		return invalid("pass the %s the change is based on (revisions start at 1)", what)
	}
	return nil
}

// checkTitle checks a card title given as input. Titles that come out of an
// imported file are not limited by it: an import keeps the file's bytes.
func checkTitle(t string) error {
	if strings.TrimSpace(t) == "" || strings.ContainsFunc(t, isControl) || !utf8.ValidString(t) {
		return invalid("a card title is one line of text and not empty")
	}
	return nil
}

func checkPosition(p *int) error {
	if p != nil && *p < 0 {
		return invalid("the position cannot be negative")
	}
	return nil
}

func checkNote(n string) error {
	if !utf8.ValidString(n) || strings.ContainsRune(n, 0) {
		return invalid("the note is not valid text")
	}
	return nil
}

// Validate checks the fields of a new skill: name, description and category are
// required.
func (in SkillInput) Validate() error {
	if err := checkSkillName(in.Name); err != nil {
		return err
	}
	if err := checkDescription(in.Description); err != nil {
		return err
	}
	if err := checkName("category", in.Category); err != nil {
		return err
	}
	return in.validateOptional()
}

// validateOptional checks the fields that are not required.
func (in SkillInput) validateOptional() error {
	if err := checkTrigger(in.Trigger); err != nil {
		return err
	}
	return CheckMarkdown(in.Markdown)
}

// Validate checks a patch: a revision and at least one field, each well formed.
func (in SkillPatch) Validate() error {
	if err := checkRev("revision", in.Rev); err != nil {
		return err
	}
	if in.Name == nil && in.Description == nil && in.Trigger == nil && in.Category == nil {
		return invalid("nothing to change: give a new name, description, trigger or category")
	}
	if in.Name != nil {
		if err := checkSkillName(*in.Name); err != nil {
			return err
		}
	}
	if in.Description != nil {
		if err := checkDescription(*in.Description); err != nil {
			return err
		}
	}
	if in.Trigger != nil {
		if err := checkTrigger(*in.Trigger); err != nil {
			return err
		}
	}
	if in.Category != nil {
		return checkName("category", *in.Category)
	}
	return nil
}

// Validate checks a put: the name is required; description and category are
// checked when given (an existing skill keeps its own, a new one needs them,
// which the engine decides). DraftRev 0 means the skill is new.
func (in PutInput) Validate() error {
	if err := checkSkillName(in.Name); err != nil {
		return err
	}
	if in.Description != "" {
		if err := checkDescription(in.Description); err != nil {
			return err
		}
	}
	if in.Category != "" {
		if err := checkName("category", in.Category); err != nil {
			return err
		}
	}
	if in.DraftRev < 0 {
		return invalid("the draft revision cannot be negative")
	}
	if err := checkNote(in.Note); err != nil {
		return err
	}
	return in.validateOptional()
}

// Validate checks a new card: a title and a body of text.
func (in CardInput) Validate() error {
	if in.Parent < 0 {
		return invalid("the parent card is not valid")
	}
	if err := checkPosition(in.Position); err != nil {
		return err
	}
	if err := checkTitle(in.Title); err != nil {
		return err
	}
	return CheckMarkdown(in.Body)
}

// Validate checks the node and everything under it. The size of a whole tree is
// ValidateTree's to check.
func (n CardNode) Validate() error {
	if err := checkTitle(n.Title); err != nil {
		return err
	}
	if err := CheckMarkdown(n.Body); err != nil {
		return err
	}
	for _, c := range n.Children {
		if err := c.Validate(); err != nil {
			return err
		}
	}
	return nil
}

// ValidateTree checks a card tree to add: at least one node, every node valid,
// and at most 500 nodes in all.
func ValidateTree(nodes []CardNode) error {
	if len(nodes) == 0 {
		return invalid("give at least one card")
	}
	count := 0
	var walk func([]CardNode)
	walk = func(ns []CardNode) {
		for _, n := range ns {
			count++
			walk(n.Children)
		}
	}
	walk(nodes)
	if count > MaxCardNodes {
		return invalid("a card tree holds at most %d cards, this one %d", MaxCardNodes, count)
	}
	for _, n := range nodes {
		if err := n.Validate(); err != nil {
			return err
		}
	}
	return nil
}

// Validate checks a card change: a revision and at least one field.
func (in CardPatch) Validate() error {
	if err := checkRev("card revision", in.Rev); err != nil {
		return err
	}
	if in.Title == nil && in.Body == nil {
		return invalid("nothing to change: give a new title or body")
	}
	if in.Title != nil {
		if err := checkTitle(*in.Title); err != nil {
			return err
		}
	}
	if in.Body != nil {
		return CheckMarkdown(*in.Body)
	}
	return nil
}

// Validate checks a card move: a revision and the parent to move under.
func (in CardMove) Validate() error {
	if err := checkRev("card revision", in.Rev); err != nil {
		return err
	}
	if in.Parent < 1 {
		return invalid("give the card to move under")
	}
	return checkPosition(in.Position)
}

// Validate checks a publish: the draft revision it is based on.
func (in PublishInput) Validate() error {
	if err := checkRev("draft revision", in.DraftRev); err != nil {
		return err
	}
	return checkNote(in.Note)
}

// Validate checks a file: its path, the draft revision and the size.
func (in FileInput) Validate() error {
	if !ValidFilePath(in.Path) {
		return invalid("%q is not a file path: it must be relative, use /, have no empty, . or .. part and not be SKILL.md", in.Path)
	}
	if err := checkRev("draft revision", in.DraftRev); err != nil {
		return err
	}
	if len(in.Content) > MaxFileBytes {
		return invalid("%s is over %d bytes", in.Path, MaxFileBytes)
	}
	return nil
}

// Validate checks the category of a filter.
func (f SkillFilter) Validate() error {
	if f.Category == "" {
		return nil
	}
	return checkName("category", f.Category)
}

// Validate checks the optional name and category.
func (in UndeleteInput) Validate() error {
	if in.Name != "" {
		if err := checkSkillName(in.Name); err != nil {
			return err
		}
	}
	if in.Category != "" {
		return checkName("category", in.Category)
	}
	return nil
}

// Validate checks a history filter.
func (f HistoryFilter) Validate() error {
	if f.Skill != "" {
		if err := checkName("skill", f.Skill); err != nil {
			return err
		}
	}
	if f.After < 0 || f.Before < 0 || f.Limit < 0 {
		return invalid("after, before and limit cannot be negative")
	}
	return nil
}

// ExportPathOK reports whether p may be written below an export folder or
// placed in an exported image.
func ExportPathOK(p string) bool {
	if !ValidFilePath(p) && p != "SKILL.md" {
		return false
	}
	local := filepath.FromSlash(p)
	if !filepath.IsLocal(local) {
		return false
	}
	// Names that mean something else on Windows are refused everywhere, so an
	// exported folder is the same on every system: "C:x" is a drive-relative
	// path, "a:b" a stream, "nul" a device, "a." and "a " lose their end.
	segs := strings.Split(p, "/")
	for i, seg := range segs {
		if i < len(segs)-1 && strings.EqualFold(seg, "SKILL.md") {
			return false
		}
		base, _, _ := strings.Cut(seg, ".")
		base = strings.TrimRight(base, " ")
		if strings.ContainsAny(seg, ":<>\"|?*") || strings.HasSuffix(seg, ".") || strings.HasSuffix(seg, " ") || windowsDevice[strings.ToLower(base)] {
			return false
		}
	}
	return true
}

var windowsDevice = map[string]bool{"conin$": true, "conout$": true, "con": true, "prn": true, "aux": true, "nul": true,
	"com1": true, "com2": true, "com3": true, "com4": true, "com5": true, "com6": true, "com7": true, "com8": true, "com9": true,
	"lpt1": true, "lpt2": true, "lpt3": true, "lpt4": true, "lpt5": true, "lpt6": true, "lpt7": true, "lpt8": true, "lpt9": true}
