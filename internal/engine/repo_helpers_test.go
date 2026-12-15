package engine_test

import (
	"strings"
	"testing"

	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/ghskills"
	"github.com/szymonrychu/any-skills/internal/ghskills/ghskillstest"
	"github.com/szymonrychu/any-skills/internal/skills"
)

// Made-up commits of the fake repositories.
var (
	shaV1 = strings.Repeat("a", 40)
	shaV2 = strings.Repeat("b", 40)
)

// skillMD is a SKILL.md with a header.
func skillMD(name, desc, body string) []byte {
	return []byte("---\nname: " + name + "\ndescription: " + desc + "\n---\n\n" + body)
}

// useGitHub gives e a fake GitHub that serves repo.
func useGitHub(e *engine.Engine, f *ghskillstest.Fake) {
	e.Apply(engine.WithGitHub(ghskills.New(f)))
}

// importAs imports one made-up skill at path of repo as name, so a test has a
// skill with a source.
func importAs(t *testing.T, e *engine.Engine, name, category, repo, path, body string) {
	t.Helper()
	f := ghskillstest.Server(t, repo, map[string]string{"main": shaV1},
		map[string][]ghskillstest.Entry{shaV1: {{Path: path + "/SKILL.md", Content: skillMD("x-"+name, "About "+name, body)}}})
	useGitHub(e, f)
	res := must(e.RepoImport(t.Context(), writer(), skills.RepoImportInput{Repo: repo, Version: "main", SHA: shaV1,
		Skills: []skills.RepoPick{{Path: path, Name: name, Category: category}}}))
	if len(res.Results) != 1 || res.Results[0].Result != "imported" {
		t.Fatalf("import of %s: %+v", name, res)
	}
}

// versionEditing is the body of a published version in editing form: the
// version is restored into the draft and read back, then the draft text is put
// back as it was.
func versionEditing(t *testing.T, e *engine.Engine, p skills.Principal, name string, version int) string {
	t.Helper()
	ctx := t.Context()
	d := must(e.GetDraft(ctx, p, name))
	was := string(must(e.DraftFile(ctx, p, name, "SKILL.md")).Content)
	d = must(e.Restore(ctx, p, name, version, d.DraftRev))
	got := strings.TrimPrefix(string(must(e.DraftFile(ctx, p, name, "SKILL.md")).Content), d.Header)
	must(e.ImportOutline(ctx, p, name, "SKILL.md", was, d.DraftRev))
	return got
}
