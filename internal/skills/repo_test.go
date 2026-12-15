package skills_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/szymonrychu/any-skills/internal/skills"
)

func TestRepoInputValidate(t *testing.T) {
	sha := strings.Repeat("a", 40)
	ok := skills.RepoImportInput{Repo: "o/r", Version: "v1", SHA: sha, Skills: []skills.RepoPick{{Path: "a/b"}, {Path: "."}}}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	many := make([]skills.RepoPick, 501)
	for i := range many {
		many[i].Path = strings.Repeat("a", 1+i/26) + string(rune('a'+i%26))
	}
	for name, mutate := range map[string]func(*skills.RepoImportInput){
		"no repo":      func(i *skills.RepoImportInput) { i.Repo = "" },
		"no version":   func(i *skills.RepoImportInput) { i.Version = "" },
		"no picks":     func(i *skills.RepoImportInput) { i.Skills = nil },
		"501 picks":    func(i *skills.RepoImportInput) { i.Skills = many },
		"no path":      func(i *skills.RepoImportInput) { i.Skills = []skills.RepoPick{{}} },
		"dotdot":       func(i *skills.RepoImportInput) { i.Skills = []skills.RepoPick{{Path: "a/../b"}} },
		"absolute":     func(i *skills.RepoImportInput) { i.Skills = []skills.RepoPick{{Path: "/a"}} },
		"bad name":     func(i *skills.RepoImportInput) { i.Skills = []skills.RepoPick{{Path: "a", Name: "A b"}} },
		"reserved":     func(i *skills.RepoImportInput) { i.Skills = []skills.RepoPick{{Path: "a", Name: "new"}} },
		"bad category": func(i *skills.RepoImportInput) { i.Skills = []skills.RepoPick{{Path: "a", Category: "X"}} },
		"bad all":      func(i *skills.RepoImportInput) { i.Category = "X Y" },
		"twice":        func(i *skills.RepoImportInput) { i.Skills = []skills.RepoPick{{Path: "a"}, {Path: "a"}} },
	} {
		in := ok
		mutate(&in)
		if err := in.Validate(); !errors.Is(err, skills.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := (skills.RepoScanInput{Repo: "o/r"}).Validate(); !errors.Is(err, skills.ErrInvalid) {
		t.Errorf("scan without version: %v", err)
	}
}

func TestUnavailableKindSurvivesJSON(t *testing.T) {
	b, err := json.Marshal(skills.Refused(skills.ErrUnavailable, "try again"))
	if err != nil || !strings.Contains(string(b), `"unavailable"`) {
		t.Fatalf("%s %v", b, err)
	}
	var r skills.Refusal
	if err := json.Unmarshal(b, &r); err != nil || !errors.Is(&r, skills.ErrUnavailable) || r.Error() != "try again" {
		t.Errorf("%+v %v", r, err)
	}
}
