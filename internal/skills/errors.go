package skills

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// SubjectError is a sentinel (ErrNotFound or ErrExists) naming the entity the
// caller asked for, such as "skill git-workflow". The subject comes from the
// caller's own input, so frontends may show it where they hide other wrapped
// detail. Through JSON it keeps its kind, so errors.Is still holds on a decoded
// one; any other Err is not carried and decodes to nil.
type SubjectError struct {
	Err     error  `json:"-"`
	Subject string `json:"subject"`
}

func (e *SubjectError) Error() string {
	if e.Err == nil {
		return e.Subject
	}
	return e.Err.Error() + ": " + e.Subject
}

// Unwrap returns the sentinel.
func (e *SubjectError) Unwrap() error { return e.Err }

type subjectJSON struct {
	Kind    string `json:"kind"`
	Subject string `json:"subject"`
}

// MarshalJSON writes the kind (not_found, exists, or empty) and the subject.
func (e *SubjectError) MarshalJSON() ([]byte, error) {
	kind := ""
	switch {
	case errors.Is(e.Err, ErrNotFound):
		kind = "not_found"
	case errors.Is(e.Err, ErrExists):
		kind = "exists"
	}
	return json.Marshal(subjectJSON{kind, e.Subject})
}

// UnmarshalJSON restores the sentinel from the kind.
func (e *SubjectError) UnmarshalJSON(data []byte) error {
	var j subjectJSON
	if err := json.Unmarshal(data, &j); err != nil {
		return err
	}
	e.Subject, e.Err = j.Subject, nil
	switch j.Kind {
	case "not_found":
		e.Err = ErrNotFound
	case "exists":
		e.Err = ErrExists
	}
	return nil
}

// NotFound is ErrNotFound naming the missing entity. The arguments are the
// caller's own input (a name it sent), never an error: the subject is shown to
// the caller as it is.
func NotFound(format string, args ...any) error {
	return &SubjectError{Err: ErrNotFound, Subject: fmt.Sprintf(format, args...)}
}

// Exists is ErrExists naming the taken entity. The arguments are the caller's
// own input, never an error.
func Exists(format string, args ...any) error {
	return &SubjectError{Err: ErrExists, Subject: fmt.Sprintf(format, args...)}
}

// Refusal is a refusal whose text is written for the caller and shown to it as
// it is by every frontend, whatever the transport: Error returns Text exactly
// and Unwrap returns Kind. Kind is one of ErrForbidden, ErrConflict, ErrExists,
// ErrNotFound, ErrInvalid and ErrUnavailable. Through JSON it keeps its kind. An error that is
// not a Refusal is never shown, only its status: it may wrap store or driver
// text.
type Refusal struct {
	Kind error
	Text string
}

// Refused is a Refusal of kind with text.
func Refused(kind error, text string) error { return &Refusal{Kind: kind, Text: text} }

func (e *Refusal) Error() string { return e.Text }

// Unwrap returns the kind.
func (e *Refusal) Unwrap() error { return e.Kind }

var refusalKinds = map[string]error{}

func init() {
	for name, kind := range map[string]error{"forbidden": ErrForbidden, "conflict": ErrConflict, "exists": ErrExists, "not_found": ErrNotFound, "invalid": ErrInvalid, "unavailable": ErrUnavailable} {
		refusalKinds[name] = kind
	}
}

type refusalJSON struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

// MarshalJSON writes the kind (forbidden, conflict, exists, not_found, invalid, unavailable)
// and the text.
func (e *Refusal) MarshalJSON() ([]byte, error) {
	kind := ""
	for name, k := range refusalKinds {
		if errors.Is(e.Kind, k) {
			kind = name
		}
	}
	return json.Marshal(refusalJSON{kind, e.Text})
}

// UnmarshalJSON restores the kind.
func (e *Refusal) UnmarshalJSON(data []byte) error {
	var j refusalJSON
	if err := json.Unmarshal(data, &j); err != nil {
		return err
	}
	e.Text, e.Kind = j.Text, refusalKinds[j.Kind]
	return nil
}

// Sentinel errors; wrap with fmt.Errorf("%w: detail", ErrX) and test with errors.Is.
var (
	ErrNotFound        = errors.New("not found")
	ErrExists          = errors.New("already exists")
	ErrInvalid         = errors.New("invalid input")
	ErrForbidden       = errors.New("forbidden")
	ErrConflict        = errors.New("conflict")
	ErrUnauthenticated = errors.New("unauthenticated")
	ErrNotImplemented  = errors.New("not implemented yet")
	// ErrUnavailable is something a service outside this one cannot answer now
	// (GitHub's rate limit, a timeout, a 5xx). It is a kind of Refusal, HTTP 502.
	ErrUnavailable = errors.New("unavailable")
)

// Unauthenticated is an ErrUnauthenticated carrying a reason.
type Unauthenticated struct {
	Reason string `json:"reason"`
}

func (u *Unauthenticated) Error() string { return "unauthenticated: " + u.Reason }

// Is reports whether target is ErrUnauthenticated.
func (u *Unauthenticated) Is(target error) bool { return target == ErrUnauthenticated }

// MentionedError refuses deleting Skill because By still mention it. Its text
// is fixed (C7) and shown as it is by every frontend. It is an ErrConflict.
type MentionedError struct {
	Skill string    `json:"skill"`
	By    []Mention `json:"by"`
}

func (e *MentionedError) Error() string {
	return e.Skill + " cannot be deleted: it is mentioned by " + mentionList(e.By)
}

// Is reports whether target is ErrConflict.
func (e *MentionedError) Is(target error) bool { return target == ErrConflict }

// mentionList names the mentioning skills by name, each with its places in one
// bracket, joined by ", " and a last " and ".
func mentionList(by []Mention) string {
	places := map[string][]string{}
	var names []string
	for _, m := range by {
		if _, ok := places[m.Skill]; !ok {
			names = append(names, m.Skill)
		}
		place := "card " + m.CardTitle
		if m.Version > 0 {
			place = "published version " + strconv.Itoa(m.Version)
		}
		if !slices.Contains(places[m.Skill], place) {
			places[m.Skill] = append(places[m.Skill], place)
		}
	}
	sort.Strings(names)
	items := make([]string, len(names))
	for i, n := range names {
		items[i] = n + " (" + strings.Join(places[n], ", ") + ")"
	}
	return joinAnd(items)
}

// joinAnd joins items with ", " and a last " and ".
func joinAnd(items []string) string {
	if len(items) < 2 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}

// StaleError refuses a change based on an old revision and carries the current
// text, so the caller can merge and try again. It is an ErrConflict.
//
// What is the whole subject of the sentence: "card 41", "the draft of release",
// or the name of a skill or category. A What that starts with "card " is a
// card: Title and Text are its current heading and body. One that starts with
// "the draft of " is a draft: Text is the whole SKILL.md. Any other is a skill
// or category: Text is what it holds now, after "Now: ".
type StaleError struct {
	What  string `json:"what"`
	Got   int    `json:"got"`
	Now   int    `json:"now"`
	Title string `json:"title"`
	Text  string `json:"text"`
}

func (e *StaleError) Error() string {
	head := fmt.Sprintf("%s changed since revision %d (now %d), so nothing was saved.", e.What, e.Got, e.Now)
	switch {
	case strings.HasPrefix(e.What, "card "):
		return head + " Current text:\n\n# " + e.Title + "\n\n" + e.Text
	case strings.HasPrefix(e.What, "the draft of "):
		return head + " Current text:\n\n" + e.Text
	}
	return head + " Now: " + e.Text
}

// Is reports whether target is ErrConflict.
func (e *StaleError) Is(target error) bool { return target == ErrConflict }

// UnknownSkillError is a reference or call naming a skill the caller's tenant
// does not have. Valid lists the names that exist. It is an ErrNotFound.
type UnknownSkillError struct {
	Name  string   `json:"name"`
	Valid []string `json:"valid"`
}

func (e *UnknownSkillError) Error() string {
	if len(e.Valid) == 0 {
		return fmt.Sprintf("no skill is named %q; there are no skills yet", e.Name)
	}
	valid := slices.Clone(e.Valid)
	sort.Strings(valid)
	return fmt.Sprintf("no skill is named %q; valid names: %s", e.Name, strings.Join(valid, ", "))
}

// Is reports whether target is ErrNotFound.
func (e *UnknownSkillError) Is(target error) bool { return target == ErrNotFound }

// UnknownToolError is a reference naming a tool that is not live. Valid lists
// the live tools of the server by name. It is an ErrNotFound.
type UnknownToolError struct {
	Server string   `json:"server"`
	Name   string   `json:"name"`
	Valid  []string `json:"valid"`
}

func (e *UnknownToolError) Error() string {
	if len(e.Valid) == 0 {
		return fmt.Sprintf("no tool %s/%s; the server has no tools yet", e.Server, e.Name)
	}
	valid := slices.Clone(e.Valid)
	sort.Strings(valid)
	return fmt.Sprintf("no tool %s/%s; valid names on %s: %s", e.Server, e.Name, e.Server, strings.Join(valid, ", "))
}

// Is reports whether target is ErrNotFound.
func (e *UnknownToolError) Is(target error) bool { return target == ErrNotFound }

// CheckError is a refused publish: the check found Findings. It is an ErrInvalid.
type CheckError struct {
	Findings []Finding `json:"findings"`
}

func (e *CheckError) Error() string {
	parts := make([]string, len(e.Findings))
	for i, f := range e.Findings {
		parts[i] = f.File + ": " + f.Kind
		if f.Line > 0 {
			parts[i] = f.File + " line " + strconv.Itoa(f.Line) + ": " + f.Kind
		}
	}
	return "not published: " + strings.Join(parts, "; ") + ". Remove it, or ask an admin to publish it in the web UI"
}

// Is reports whether target is ErrInvalid.
func (e *CheckError) Is(target error) bool { return target == ErrInvalid }

// UnpublishedDependencyError refuses a closure because Names have no published
// version. It is an ErrInvalid.
type UnpublishedDependencyError struct {
	Names []string `json:"names"`
}

func (e *UnpublishedDependencyError) Error() string {
	names := slices.Clone(e.Names)
	sort.Strings(names)
	return "not all skills are published: " + joinAnd(names) + " have no published version"
}

// Is reports whether target is ErrInvalid.
func (e *UnpublishedDependencyError) Is(target error) bool { return target == ErrInvalid }
