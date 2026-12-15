package web_test

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/ghskills"
	"github.com/szymonrychu/any-skills/internal/ghskills/ghskillstest"
	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/web"
)

// Made-up commits of the fake repository.
var (
	shaV1 = strings.Repeat("a", 40)
	shaV2 = strings.Repeat("b", 40)
)

const repoName = "example-org/skills"

func skillMD(name, desc, body string) []byte {
	return []byte("---\nname: " + name + "\ndescription: " + desc + "\n---\n\n" + body)
}

// fixture is the fake repository at two versions: v1 and v2 (also main).
func fixture(v int) []ghskillstest.Entry {
	tdd, review := "# Cycle\n\nRed, green.\n", "# Steps\n\nLook.\n"
	desc := "Use when testing."
	if v == 2 {
		tdd, review = "# Cycle\n\nRed, green, refactor.\n", "# Steps\n\nLook twice.\n"
		desc = "Use <b>bold</b> when testing."
	}
	return []ghskillstest.Entry{
		{Path: "engineering/tdd/SKILL.md", Content: skillMD("tdd", desc, tdd)},
		{Path: "engineering/tdd/scripts/run.sh", Content: []byte("#!/bin/sh\necho hi\n"), Mode: 0o755},
		{Path: "engineering/review/SKILL.md", Content: skillMD("review", "Use when reviewing.", review)},
		{Path: "misc/same/SKILL.md", Content: skillMD("same", "Use when the same.", "# Same\n\nText.\n")},
		{Path: "misc/notes/SKILL.md", Content: []byte("---\nname: notes\ndescription: Use when: writing notes\n---\n\n# Notes\n\nText.\n")},
		{Path: "tools/bad/SKILL.md", Content: []byte("---\nname: bad\n---\n\n# Bad\n")},
		{Path: "tools/taken/SKILL.md", Content: skillMD("taken-name", "Use when taken.", "# Taken\n\nText.\n")},
	}
}

// importSite is a site whose engine reaches the fake GitHub only.
func importSite(t *testing.T, opts ...engine.Option) (*site, *ghskillstest.Fake, map[string]string) {
	t.Helper()
	refs := map[string]string{"v1": shaV1, "v2": shaV2, "main": shaV2}
	f := ghskillstest.Server(t, repoName, refs, map[string][]ghskillstest.Entry{shaV1: fixture(1), shaV2: fixture(2)})
	s := newSiteWith(t, append([]engine.Option{engine.WithGitHub(ghskills.New(f))}, opts...)...)
	return s, f, refs
}

// scanned prepares every status: tdd and review and same imported at v1, review
// edited here, a local skill with the name taken-name.
func (s *site) scanned() {
	s.t.Helper()
	ctx := s.t.Context()
	w := s.who("w")
	res, err := s.e.RepoImport(ctx, w, skills.RepoImportInput{Repo: repoName, Version: "v1", SHA: shaV1, Skills: []skills.RepoPick{{Path: "engineering/tdd"}, {Path: "engineering/review"}, {Path: "misc/same"}}})
	if err != nil {
		s.t.Fatal(err)
	}
	for _, r := range res.Results {
		if r.Result != "imported" {
			s.t.Fatalf("seed import: %+v", r)
		}
	}
	d := s.draft("review")
	if _, err := s.e.ImportOutline(ctx, w, "review", "SKILL.md", s.text("review")+"\nEdited here.\n", d.DraftRev); err != nil {
		s.t.Fatal(err)
	}
	s.mk("w", "taken-name", "misc", "# T\n\nText.\n")
}

func (u *user) scan(repo, version, folder string) (*http.Response, string) {
	return u.post("/import/scan", url.Values{"repo": {repo}, "version": {version}, "folder": {folder}})
}

// importForm posts the import form the way the scan page builds it.
func (u *user) importForm(sha string, v url.Values) (*http.Response, string) {
	v.Set("repo", repoName)
	v.Set("version", "v2")
	v.Set("sha", sha)
	return u.post("/import", v)
}

func count(t *testing.T, s *site) int {
	t.Helper()
	list, err := s.e.Skills(t.Context(), s.who("w"), skills.SkillFilter{Drafts: true})
	if err != nil {
		t.Fatal(err)
	}
	return len(list)
}

func TestScanPage(t *testing.T) {
	s, _, _ := importSite(t)
	s.scanned()
	before := count(t, s)
	u := s.as("w")
	resp, body := u.scan("https://github.com/Example-Org/skills.git", "v2", "")
	wantStatus(t, resp, body, 200)
	m := fullMain(body)
	wantAll(t, m,
		`name="sha" value="`+shaV2+`"`, `name="version" value="v2"`, "bbbbbbb",
		// new and update are ticked
		`name="pick" value="misc/notes" checked`, `name="pick" value="engineering/tdd" checked`,
		// edited and taken are not
		`name="pick" value="engineering/review"`, `name="overwrite:engineering/review"`,
		`name="pick" value="tools/taken"`, `name="name:tools/taken"`,
		"new", "update", "edited", "taken", "unchanged", "blocked",
		"changed upstream", "run.sh", "executable",
		// problems: the lenient header note, the blocked reason, escaped markup
		"not strict YAML", "&lt;b&gt;bold&lt;/b&gt;",
		`name="category"`, `name="publish"`, `action="/import"`, `name="csrf"`,
		`href="/skills/review"`, `href="/skills/taken-name"`)
	lacks(t, m, `name="pick" value="misc/same"`, `name="pick" value="tools/bad"`, `name="overwrite:engineering/tdd"`, `name="name:engineering/tdd"`, "<b>bold</b>")
	lacks(t, m, `name="pick" value="engineering/review" checked`, `name="pick" value="tools/taken" checked`)
	lacks(t, m, `id="group-engineering"`)
	if i, j := strings.Index(m, `<h2>engineering`), strings.Index(m, `<h2>misc`); i < 0 || j < i {
		t.Errorf("groups by category out of order")
	}
	if after := count(t, s); after != before {
		t.Errorf("a scan changed the skills: %d -> %d", before, after)
	}
}

func TestLongDescriptionIsCut(t *testing.T) {
	long := strings.Repeat("word ", 100) + "TAILMARK"
	f := ghskillstest.Server(t, repoName, map[string]string{"v1": shaV1}, map[string][]ghskillstest.Entry{shaV1: {{Path: "a/b/SKILL.md", Content: skillMD("b", long, "# B\n")}}})
	s := newSiteWith(t, engine.WithGitHub(ghskills.New(f)))
	_, body := s.as("w").scan(repoName, "v1", "")
	m := fullMain(body)
	wantAll(t, m, "<details", "TAILMARK")
	if i := strings.Index(m, "TAILMARK"); i < strings.Index(m, "<details") {
		t.Errorf("the tail of a long description is not folded")
	}
}

func TestScanOfAShaSaysItMayBeAFork(t *testing.T) {
	s, _, _ := importSite(t)
	resp, body := s.as("w").scan(repoName, shaV2, "")
	wantStatus(t, resp, body, 200)
	wantAll(t, fullMain(body), "taken as given", "fork")
}

func TestScanFolderNarrows(t *testing.T) {
	s, _, _ := importSite(t)
	resp, body := s.as("w").scan(repoName, "v2", "misc")
	wantStatus(t, resp, body, 200)
	wantAll(t, fullMain(body), `value="misc/notes"`, `name="folder" value="misc"`)
	lacks(t, fullMain(body), `value="engineering/tdd"`)
}

func TestImportPostsTheSHA(t *testing.T) {
	s, f, refs := importSite(t)
	u := s.as("w")
	resp, body := u.scan(repoName, "main", "")
	wantStatus(t, resp, body, 200)
	if !regexp.MustCompile(`name="sha" value="` + shaV2 + `"`).MatchString(body) {
		t.Fatalf("scan page does not post the sha:\n%s", mainOf(body))
	}
	refs["main"] = shaV1 // the branch moves after the scan
	before := len(f.Requests())
	resp, body = u.post("/import", url.Values{"repo": {repoName}, "version": {"main"}, "sha": {shaV2}, "pick": {"misc/same"}})
	wantStatus(t, resp, body, 200)
	for _, r := range f.Requests()[before:] {
		if r.Host == "api.github.com" {
			t.Errorf("the import resolved the version again: %s", r.Path)
		}
	}
	d := s.draft("same")
	if d.Source == nil || d.Source.SHA != shaV2 || d.Source.Version != "main" || d.Source.Repo != repoName || d.Source.Path != "misc/same" {
		t.Errorf("source = %+v", d.Source)
	}
}

func TestPickedOnly(t *testing.T) {
	s, _, _ := importSite(t)
	u := s.as("w")
	resp, body := u.importForm(shaV2, url.Values{"pick": {"misc/notes"}, "category": {"imported"}})
	wantStatus(t, resp, body, 200)
	if _, err := s.e.GetDraft(t.Context(), s.who("w"), "notes"); err != nil {
		t.Errorf("notes was not imported: %v", err)
	}
	for _, n := range []string{"tdd", "same", "review"} {
		if _, err := s.e.GetDraft(t.Context(), s.who("w"), n); !errors.Is(err, skills.ErrNotFound) {
			t.Errorf("%s: %v, want not found", n, err)
		}
	}
	if d := s.draft("notes"); d.Category != "imported" {
		t.Errorf("category = %q", d.Category)
	}
	// nothing picked
	resp, body = u.importForm(shaV2, url.Values{})
	wantStatus(t, resp, body, 400)
	wantAll(t, fullMain(body), "name at least one skill to import", `name="repo" value="`+repoName+`"`)
}

func TestPerSkillFields(t *testing.T) {
	s, _, _ := importSite(t)
	s.scanned()
	u := s.as("w")
	resp, body := u.importForm(shaV2, url.Values{
		"pick":                         {"tools/taken", "engineering/review", "engineering/tdd", "misc/notes"},
		"name:tools/taken":             {"taken-too"},
		"category:tools/taken":         {"extra"},
		"overwrite:engineering/review": {"1"},
		"category:misc/notes":          {"notes-cat"},
		"category":                     {"fallback"},
		"publish":                      {"1"},
	})
	wantStatus(t, resp, body, 200)
	m := fullMain(body)
	wantAll(t, m, `href="/skills/taken-too"`, `href="/skills/review"`, `href="/skills/tdd"`, `href="/skills/notes"`)
	for name, cat := range map[string]string{"taken-too": "extra", "notes": "notes-cat"} {
		if d := s.draft(name); d.Category != cat || d.Version != 1 {
			t.Errorf("%s: category %q version %d", name, d.Category, d.Version)
		}
	}
	if got := s.text("review"); strings.Contains(got, "Edited here") || !strings.Contains(got, "Look twice") {
		t.Errorf("overwrite did not replace review:\n%s", got)
	}
	// without overwrite the edited one is refused and named
	s2, _, _ := importSite(t)
	s2.scanned()
	resp, body = s2.as("w").importForm(shaV2, url.Values{"pick": {"engineering/review", "misc/notes"}})
	wantStatus(t, resp, body, 200)
	wantAll(t, fullMain(body), "refused", "was changed here since", "imported")
	if got := s2.text("review"); !strings.Contains(got, "Edited here") {
		t.Errorf("a refused skill was changed")
	}
}

func TestResultPage(t *testing.T) {
	s, _, _ := importSite(t)
	s.scanned()
	resp, body := s.as("w").importForm(shaV2, url.Values{"pick": {"engineering/review", "engineering/tdd", "misc/same", "misc/notes", "tools/bad"}})
	wantStatus(t, resp, body, 200)
	m := fullMain(body)
	wantAll(t, m, "engineering/review", "engineering/tdd", "misc/same", "misc/notes", "tools/bad",
		"refused", "updated", "unchanged", "imported",
		`href="/skills/tdd"`, `href="/skills/same"`, `href="/skills/notes"`, `href="/import?repo=`)
	lacks(t, m, `href="/skills/bad"`, "invalid input")
	wantAll(t, m, "the description must be 1 to 1024 characters of text without control characters")
	if !regexp.MustCompile(`(?s)tools/bad.*refused`).MatchString(m) {
		t.Errorf("tools/bad is not refused:\n%s", m)
	}
}

func TestScanErrorsKeepTheForm(t *testing.T) {
	s, _, _ := importSite(t)
	u := s.as("w")
	resp, body := u.scan(repoName, "v9", "misc")
	wantStatus(t, resp, body, 400)
	wantAll(t, fullMain(body), `example-org/skills has no tag, branch or commit &#34;v9&#34;`, `name="repo" value="`+repoName+`"`, `name="version" value="v9"`, `name="folder" value="misc"`)
	resp, body = u.scan("no-slash", "v1", "")
	wantStatus(t, resp, body, 400)
	wantAll(t, fullMain(body), `name="repo" value="no-slash"`)
	resp, body = u.scan("", "", "")
	wantStatus(t, resp, body, 400)
	wantAll(t, fullMain(body), "the repository must be owner/name")
}

// slowService answers repo calls the way the engine does when GitHub is slow.
type slowService struct {
	skills.Service
	err error
}

func (s slowService) RepoScan(context.Context, skills.Principal, skills.RepoScanInput) (skills.RepoScan, error) {
	return skills.RepoScan{}, s.err
}

func (s slowService) RepoImport(context.Context, skills.Principal, skills.RepoImportInput) (skills.RepoImport, error) {
	return skills.RepoImport{}, s.err
}

func TestTimeoutAndUnavailableTexts(t *testing.T) {
	s := newSite(t)
	for _, text := range []string{"GitHub did not answer in time; try again", "GitHub allows no more requests from this address until 14:05 UTC"} {
		svc := slowService{Service: s.e, err: skills.Refused(skills.ErrUnavailable, text)}
		auth := func(*http.Request) (skills.Principal, error) { return s.who("w"), nil }
		ui := web.New(web.Options{Service: svc, Auth: auth})
		for _, tc := range []struct{ path, form string }{
			{"/import/scan", "repo=o%2Fr&version=v1"},
			{"/import", "repo=o%2Fr&version=v1&sha=" + shaV1 + "&pick=a"},
		} {
			rec := newRecorder()
			req, _ := http.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.form+"&csrf=t"))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.AddCookie(&http.Cookie{Name: "anyskills_csrf", Value: "t"})
			ui.ServeHTTP(rec, req)
			if rec.code != http.StatusBadGateway {
				t.Errorf("%s: status %d, want 502", tc.path, rec.code)
			}
			wantAll(t, rec.body.String(), text, `name="repo" value="o/r"`)
		}
	}
}

func TestStaleShaIsHandled(t *testing.T) {
	s, _, _ := importSite(t)
	resp, body := s.as("w").post("/import", url.Values{"repo": {repoName}, "version": {"v2"}, "sha": {strings.Repeat("c", 40)}, "pick": {"misc/same"}})
	if resp.StatusCode < 400 {
		t.Fatalf("status %d for a sha GitHub does not have", resp.StatusCode)
	}
	wantAll(t, fullMain(body), "scan again", `name="repo" value="`+repoName+`"`)
	resp, body = s.as("w").post("/import", url.Values{"repo": {repoName}, "version": {"v2"}, "sha": {"nonsense"}, "pick": {"misc/same"}})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status %d for a bad sha:\n%s", resp.StatusCode, mainOf(body))
	}
}

func TestSourceOnSkillPage(t *testing.T) {
	s, _, _ := importSite(t)
	s.scanned()
	u := s.as("w")
	_, body := u.get("/skills/tdd")
	link := `href="https://github.com/example-org/skills/tree/` + shaV1 + `/engineering/tdd"`
	wantAll(t, fullMain(body), link, `rel="noopener noreferrer"`, "v1", "aaaaaaa", `href="/import?folder=engineering%2Ftdd&amp;repo=example-org%2Fskills"`)
	lacks(t, fullMain(body), "changed here")
	s.publishReal("w", "review") // the published text differs from the import: modified
	_, body = u.get("/skills/review")
	wantAll(t, fullMain(body), "changed here")
	// a reader sees the link, not the form link
	s.publishReal("w", "tdd")
	_, body = s.as("r").get("/skills/tdd")
	wantAll(t, fullMain(body), link, `rel="noopener noreferrer"`)
	lacks(t, fullMain(body), `href="/import`)
	// a skill with no source has no block
	s.mk("w", "plain", "misc", "# P\n")
	_, body = u.get("/skills/plain")
	lacks(t, fullMain(body), "github.com", "Look for another version")
}

func TestLookForAnotherVersionFillsTheForm(t *testing.T) {
	s, _, _ := importSite(t)
	_, body := s.as("w").get("/import?repo=example-org%2Fskills&folder=engineering%2Ftdd")
	wantAll(t, fullMain(body), `name="repo" value="example-org/skills"`, `name="folder" value="engineering/tdd"`, `action="/import/scan"`)
	_, body = s.as("w").get("/skills/new")
	wantAll(t, fullMain(body), `href="/import"`)
}

func TestReaderHasNoImport(t *testing.T) {
	s, f, _ := importSite(t)
	s.seed()
	for _, who := range []string{"r", "x"} {
		u := s.as(who)
		_, body := u.get("/")
		lacks(t, body, `href="/import"`)
		resp, _ := u.get("/import")
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s: GET /import = %d", who, resp.StatusCode)
		}
		resp, _ = u.scan(repoName, "v1", "")
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s: scan = %d", who, resp.StatusCode)
		}
		resp, _ = u.importForm(shaV1, url.Values{"pick": {"misc/same"}})
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s: import = %d", who, resp.StatusCode)
		}
	}
	if n := len(f.Requests()); n != 0 {
		t.Errorf("a refused caller reached GitHub %d times", n)
	}
	_, body := s.as("w").get("/")
	wantAll(t, body, `href="/import"`)
}

func TestWebImportIsNotLimitedByAgentRepos(t *testing.T) {
	s, f, _ := importSite(t, engine.WithAgentRepos(nil))
	u := s.as("w")
	resp, body := u.scan(repoName, "v2", "")
	wantStatus(t, resp, body, 200)
	if len(f.Requests()) == 0 {
		t.Fatal("the scan did not reach GitHub")
	}
	resp, body = u.importForm(shaV2, url.Values{"pick": {"misc/same"}})
	wantStatus(t, resp, body, 200)
	wantAll(t, fullMain(body), "imported")
	if _, err := s.e.GetDraft(t.Context(), s.who("w"), "same"); err != nil {
		t.Errorf("not imported: %v", err)
	}
}
