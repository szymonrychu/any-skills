// Package ghskills resolves a version of a public GitHub repository, downloads
// its archive as a stream and groups it into skills. It does no database work.
//
// The code downloads untrusted data, so it is a security boundary: only
// api.github.com and codeload.github.com over https, redirects only within the
// host, no credentials of any kind, every limit enforced while streaming,
// nothing written to disk and nothing run.
package ghskills

import (
	"regexp"
	"slices"
	"strings"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// Error is a failure with a message fit to show to a person as it is. Kind, when
// set, is the skills sentinel it belongs to (ErrInvalid, ErrNotFound); upstream
// failures such as a rate limit or a timeout have no kind.
type Error struct {
	Msg  string
	Kind error

	// cut marks a complaint about the archive that a stream cut short also
	// causes; when the download ran out of time it is a timeout instead.
	cut bool
}

func (e *Error) Error() string { return e.Msg }

// Unwrap gives errors.Is the kind.
func (e *Error) Unwrap() error { return e.Kind }

func invalid(msg string) error { return &Error{Msg: msg, Kind: skills.ErrInvalid} }

// cutInvalid is invalid for a complaint that a cut stream explains.
func cutInvalid(msg string) error {
	return &Error{Msg: msg, Kind: skills.ErrInvalid, cut: true}
}

var (
	ownerRE   = regexp.MustCompile(`^[A-Za-z0-9](-?[A-Za-z0-9]){0,38}$`)
	nameRE    = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
	versionRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/+@-]{0,199}$`)
	shaRE     = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

const urlPrefix = "https://github.com/"

// ParseRepo accepts owner/name or https://github.com/owner/name (with an
// optional .git or final slash) and returns owner/name in lower case.
func ParseRepo(s string) (string, error) {
	rest := s
	if len(rest) >= len(urlPrefix) && strings.EqualFold(rest[:len(urlPrefix)], urlPrefix) {
		rest = rest[len(urlPrefix):]
	} else if strings.Contains(rest, "://") {
		return "", invalid("the repository must be owner/name or https://github.com/owner/name")
	}
	if strings.ContainsAny(rest, "?#\\ \t\r\n") || strings.ContainsFunc(rest, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return "", invalid("the repository must be owner/name or https://github.com/owner/name")
	}
	rest = strings.TrimSuffix(rest, "/")
	rest = strings.TrimSuffix(rest, ".git")
	parts := strings.Split(rest, "/")
	if len(parts) > 2 {
		return "", invalid("give the version and the folder in their own fields")
	}
	if len(parts) != 2 || !ownerRE.MatchString(parts[0]) || !nameRE.MatchString(parts[1]) || parts[1] == "." || parts[1] == ".." {
		return "", invalid("the repository must be owner/name or https://github.com/owner/name")
	}
	return strings.ToLower(parts[0] + "/" + parts[1]), nil
}

// IsSHA reports whether s is a full commit sha: 40 lower case hex digits.
func IsSHA(s string) bool { return shaRE.MatchString(s) }

// CheckVersion refuses a version that is not a plausible tag, branch or commit,
// without any request.
func CheckVersion(v string) error { return checkVersion(v) }

// checkVersion refuses a version that is not a plausible tag, branch or commit.
func checkVersion(v string) error {
	if !versionRE.MatchString(v) || strings.Contains(v, "..") || strings.Contains(v, "//") || strings.HasSuffix(v, "/") || slices.Contains(strings.Split(v, "/"), ".") {
		return invalid("the version must be a tag, branch or commit name of letters, digits and . _ / + @ -, up to 200 characters")
	}
	return nil
}

// repoPathOK reports whether p is a clean relative repository path by the rules
// of skills.ValidFilePath. A SKILL.md is fine here: a skill folder holds one.
func repoPathOK(p string) bool {
	return strings.EqualFold(p, "SKILL.md") || skills.ValidFilePath(p)
}

func checkFolder(f string) error {
	if f == "" {
		return nil
	}
	if !skills.ValidFilePath(f) {
		return invalid("the folder must be a relative path with / as separator, up to 512 bytes, and no empty, . or .. part")
	}
	return nil
}
