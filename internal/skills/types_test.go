package skills

import (
	"strings"
	"testing"
)

func TestPrincipalBy(t *testing.T) {
	tests := []struct {
		p    Principal
		want string
	}{
		{Principal{Subject: "u-1", Name: "kagent-agents", Agent: "implementor"}, "kagent-agents (implementor)"},
		{Principal{Subject: "u-1", Name: "alice"}, "alice"},
		{Principal{Subject: "u-1"}, "u-1"},
		{Principal{Subject: "u-1", Agent: "x"}, "u-1 (x)"},
	}
	for _, tc := range tests {
		if got := tc.p.By(); got != tc.want {
			t.Errorf("By() = %q, want %q", got, tc.want)
		}
	}
}

func TestSourceURL(t *testing.T) {
	s := Source{Repo: "owner/repo", Path: "skills/tdd", SHA: strings.Repeat("a", 40)}
	if got, want := s.URL(), "https://github.com/owner/repo/tree/"+s.SHA+"/skills/tdd"; got != want {
		t.Errorf("URL() = %q, want %q", got, want)
	}
	s.Path = "."
	if got, want := s.URL(), "https://github.com/owner/repo/tree/"+s.SHA; got != want {
		t.Errorf("root URL() = %q, want %q", got, want)
	}
}

func TestSummaryLine(t *testing.T) {
	long := strings.Repeat("ą", 130)
	tests := []struct{ name, trigger, desc, want string }{
		{"trigger wins", "before a commit", "Some description", "before a commit"},
		{"trigger collapsed", "before  a\tcommit ", "d", "before a commit"},
		{"description fallback", "", "Writes  commit\nmessages", "Writes commit messages"},
		{"description cut in characters", "", long, strings.Repeat("ą", 120)},
		{"blank trigger falls back", "  \t", "d", "d"},
		{"cut after collapse", "", strings.Repeat("a ", 100), strings.TrimSpace(strings.Repeat("a ", 60))},
	}
	for _, tc := range tests {
		got := SkillSummary{Trigger: tc.trigger, Description: tc.desc}.Line()
		if got != tc.want {
			t.Errorf("%s: Line() = %q, want %q", tc.name, got, tc.want)
		}
	}
}
