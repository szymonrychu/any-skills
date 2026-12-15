package skills

import (
	"strings"
	"unicode/utf8"
)

// MaxPicks is the most skills one RepoImport call may name (C12).
const MaxPicks = 500

// Validate checks what can be checked of a scan request without GitHub: the
// version and the folder are refused by the fetching code with their own texts.
func (in RepoScanInput) Validate() error {
	if strings.TrimSpace(in.Repo) == "" {
		return Refused(ErrInvalid, "give the repository as owner/name")
	}
	if strings.TrimSpace(in.Version) == "" {
		return Refused(ErrInvalid, "give the version: a tag, a branch or a commit")
	}
	return nil
}

// Validate checks an import request: a repository, a version, picks with a path, a valid name and category each and no
// path twice, at most MaxPicks, and a valid category for all.
func (in RepoImportInput) Validate() error {
	switch {
	case strings.TrimSpace(in.Repo) == "":
		return Refused(ErrInvalid, "give the repository as owner/name")
	case strings.TrimSpace(in.Version) == "":
		return Refused(ErrInvalid, "give the version the scan was made at; it is stored with the skills")
	case len(in.Skills) == 0:
		return Refused(ErrInvalid, "name at least one skill to import")
	case len(in.Skills) > MaxPicks:
		return Refused(ErrInvalid, "at most 500 skills can be imported in one call")
	case !utf8.ValidString(in.Version) || len(in.Version) > 200:
		return Refused(ErrInvalid, "the version is not a tag, branch or commit name")
	}
	if in.Category != "" {
		if err := checkName("category", in.Category); err != nil {
			return err
		}
	}
	seen := map[string]bool{}
	for _, p := range in.Skills {
		if err := p.Validate(); err != nil {
			return err
		}
		if seen[p.Path] {
			return Refused(ErrInvalid, "the path "+p.Path+" is named twice")
		}
		seen[p.Path] = true
	}
	return nil
}

// Validate checks one pick: its path is "." or a clean relative path, its name
// and category, when given, are valid names.
func (p RepoPick) Validate() error {
	if p.Path == "" {
		return Refused(ErrInvalid, "every skill to import needs its path")
	}
	if p.Path != "." && !ValidFilePath(p.Path) {
		return Refused(ErrInvalid, "the path "+quoteShort(p.Path)+" is not a clean relative path")
	}
	if p.Name != "" {
		if err := checkSkillName(p.Name); err != nil {
			return err
		}
	}
	if p.Category != "" {
		if err := checkName("category", p.Category); err != nil {
			return err
		}
	}
	return nil
}

func quoteShort(s string) string {
	r := []rune(s)
	if len(r) > 64 {
		s = string(r[:64]) + "..."
	}
	return `"` + s + `"`
}
