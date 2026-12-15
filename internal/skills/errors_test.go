package skills

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestErrorTexts(t *testing.T) {
	m1 := Mention{Skill: "code-review", CardTitle: "Before you start"}
	m2 := Mention{Skill: "release", Version: 4}
	m3 := Mention{Skill: "alpha", CardTitle: "Steps"}
	m4 := Mention{Skill: "release", CardTitle: "Notes"}
	tests := []struct {
		name string
		err  error
		want string
	}{
		{"one mention", &MentionedError{Skill: "git-workflow", By: []Mention{m1}},
			"git-workflow cannot be deleted: it is mentioned by code-review (card Before you start)"},
		{"two mentions", &MentionedError{Skill: "git-workflow", By: []Mention{m2, m1}},
			"git-workflow cannot be deleted: it is mentioned by code-review (card Before you start) and release (published version 4)"},
		{"three mentions", &MentionedError{Skill: "git-workflow", By: []Mention{m2, m1, m3}},
			"git-workflow cannot be deleted: it is mentioned by alpha (card Steps), code-review (card Before you start) and release (published version 4)"},
		{"places of one skill in one bracket", &MentionedError{Skill: "git-workflow", By: []Mention{{Skill: "release", CardTitle: "Steps"}, m4, m2}},
			"git-workflow cannot be deleted: it is mentioned by release (card Steps, card Notes, published version 4)"},
		{"stale card", &StaleError{What: "card 41", Got: 3, Now: 5, Title: "Steps", Text: "Do it."},
			"card 41 changed since revision 3 (now 5), so nothing was saved. Current text:\n\n# Steps\n\nDo it."},
		{"stale draft", &StaleError{What: "the draft of release", Got: 7, Now: 9, Text: "---\nname: release\n---\n# Release\n"},
			"the draft of release changed since revision 7 (now 9), so nothing was saved. Current text:\n\n---\nname: release\n---\n# Release\n"},
		{"stale skill", &StaleError{What: "release", Got: 2, Now: 3, Text: `name "release", category "git", trigger "t", description "d"`},
			`release changed since revision 2 (now 3), so nothing was saved. Now: name "release", category "git", trigger "t", description "d"`},
		{"unknown", &UnknownSkillError{Name: "git-workflw", Valid: []string{"release", "code-review", "git-workflow"}},
			`no skill is named "git-workflw"; valid names: code-review, git-workflow, release`},
		{"unknown none", &UnknownSkillError{Name: "x"}, `no skill is named "x"; there are no skills yet`},
		{"check", &CheckError{Findings: []Finding{{File: "SKILL.md", Line: 14, Kind: "GitHub token"}, {File: "scripts/run.sh", Line: 3, Kind: "hidden character U+200B"}}},
			"not published: SKILL.md line 14: GitHub token; scripts/run.sh line 3: hidden character U+200B. Remove it, or ask an admin to publish it in the web UI"},
		{"check without a line", &CheckError{Findings: []Finding{{File: "description", Kind: "AWS key"}}},
			"not published: description: AWS key. Remove it, or ask an admin to publish it in the web UI"},
	}
	for _, tc := range tests {
		if got := tc.err.Error(); got != tc.want {
			t.Errorf("%s:\n got  %q\n want %q", tc.name, got, tc.want)
		}
	}
}

func TestTypedErrorsMatchSentinels(t *testing.T) {
	tests := []struct {
		err  error
		is   error
		isnt []error
	}{
		{&MentionedError{Skill: "a"}, ErrConflict, []error{ErrNotFound, ErrInvalid}},
		{&StaleError{What: "card 1"}, ErrConflict, []error{ErrNotFound, ErrInvalid}},
		{&UnknownSkillError{Name: "a"}, ErrNotFound, []error{ErrConflict, ErrInvalid}},
		{&CheckError{}, ErrInvalid, []error{ErrConflict, ErrNotFound}},
	}
	for _, tc := range tests {
		if !errors.Is(tc.err, tc.is) {
			t.Errorf("%T is not %v", tc.err, tc.is)
		}
		for _, no := range tc.isnt {
			if errors.Is(tc.err, no) {
				t.Errorf("%T is %v", tc.err, no)
			}
		}
		wrapped := errors.Join(errors.New("x"), tc.err)
		var found bool
		switch tc.err.(type) {
		case *MentionedError:
			found = errors.As(wrapped, new(*MentionedError))
		case *StaleError:
			found = errors.As(wrapped, new(*StaleError))
		case *UnknownSkillError:
			found = errors.As(wrapped, new(*UnknownSkillError))
		case *CheckError:
			found = errors.As(wrapped, new(*CheckError))
		}
		if !found {
			t.Errorf("errors.As fails for %T", tc.err)
		}
	}
}

func TestUnimplementedAnswersEveryMethod(t *testing.T) {
	var s Service = Unimplemented{}
	if _, err := s.Roles(t.Context(), Principal{}); !errors.Is(err, ErrNotImplemented) {
		t.Fatalf("Roles: %v", err)
	}
	if _, err := s.UndeleteSkill(t.Context(), Principal{}, 1, UndeleteInput{}); !errors.Is(err, ErrNotImplemented) {
		t.Fatalf("UndeleteSkill: %v", err)
	}
}

func TestRefusalKeepsKindAndTextThroughJSON(t *testing.T) {
	for _, kind := range []error{ErrForbidden, ErrConflict, ErrExists, ErrNotFound, ErrInvalid} {
		in := Refused(kind, `text with "quotes" & <more>`)
		b, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		var out Refusal
		if err := json.Unmarshal(b, &out); err != nil {
			t.Fatal(err)
		}
		if out.Error() != in.Error() || !errors.Is(&out, kind) {
			t.Errorf("%v came back as %v (%v)", kind, out.Error(), out.Kind)
		}
	}
	if Refused(ErrInvalid, "x").Error() != "x" {
		t.Error("the text is not exact")
	}
}
