package api_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/skills/skillstest"
)

const scanBody = `{"repo":"o/r","version":"v1","folder":"skills"}`
const importBody = `{"repo":"o/r","version":"v1","sha":"0123456789012345678901234567890123456789","skills":[{"path":"a","name":"b","category":"c","overwrite":true}],"category":"all","publish":true}`

func TestRepoRoutesPassTheBodyAndAnswerTheShape(t *testing.T) {
	var scanIn skills.RepoScanInput
	var impIn skills.RepoImportInput
	f := &skillstest.Fake{
		RepoScanFunc: func(_ context.Context, _ skills.Principal, in skills.RepoScanInput) (skills.RepoScan, error) {
			scanIn = in
			return skills.RepoScan{Repo: "o/r", Version: "v1", SHA: "abc"}, nil
		},
		RepoImportFunc: func(_ context.Context, _ skills.Principal, in skills.RepoImportInput) (skills.RepoImport, error) {
			impIn = in
			return skills.RepoImport{SHA: "abc", Results: []skills.RepoResult{{Path: "a", Skill: "b", Result: "imported"}}}, nil
		},
	}
	ts := fakeServer(t, f)
	code, body := request(t, "POST", ts.URL+"/api/v1/repos/scan", "application/json", scanBody, nil)
	if code != 200 || scanIn != (skills.RepoScanInput{Repo: "o/r", Version: "v1", Folder: "skills"}) {
		t.Fatalf("scan = %d %s, in %+v", code, body, scanIn)
	}
	var scan map[string]any
	if err := json.Unmarshal([]byte(body), &scan); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"repo", "version", "sha", "folder", "skills", "problems"} {
		if _, ok := scan[k]; !ok {
			t.Errorf("scan has no %q: %s", k, body)
		}
	}
	if !strings.Contains(body, `"skills":[]`) || !strings.Contains(body, `"problems":[]`) {
		t.Errorf("lists must be [] not null: %s", body)
	}
	code, body = request(t, "POST", ts.URL+"/api/v1/repos/import", "application/json", importBody, nil)
	want := skills.RepoPick{Path: "a", Name: "b", Category: "c", Overwrite: true}
	if code != 200 || len(impIn.Skills) != 1 || impIn.Skills[0] != want || impIn.Category != "all" || !impIn.Publish || impIn.SHA == "" {
		t.Fatalf("import = %d %s, in %+v", code, body, impIn)
	}
	if !strings.Contains(body, `"results":[{"path":"a","skill":"b","result":"imported"`) {
		t.Errorf("body = %s", body)
	}
}

func TestRepoRoutesNeedJSONAndRefuseForeignPages(t *testing.T) {
	called := false
	f := &skillstest.Fake{
		RepoScanFunc: func(context.Context, skills.Principal, skills.RepoScanInput) (skills.RepoScan, error) {
			called = true
			return skills.RepoScan{}, nil
		},
		RepoImportFunc: func(context.Context, skills.Principal, skills.RepoImportInput) (skills.RepoImport, error) {
			called = true
			return skills.RepoImport{}, nil
		},
	}
	ts := fakeServer(t, f)
	for _, c := range []struct{ path, body string }{{"/repos/scan", scanBody}, {"/repos/import", importBody}} {
		for _, ct := range []string{"", "text/plain", "application/x-www-form-urlencoded"} {
			if code, _ := request(t, "POST", ts.URL+"/api/v1"+c.path, ct, c.body, nil); code != 415 {
				t.Errorf("%s %q = %d, want 415", c.path, ct, code)
			}
		}
		for _, h := range []map[string]string{{"Sec-Fetch-Site": "cross-site"}, {"Origin": "https://evil.example"}} {
			if code, _ := request(t, "POST", ts.URL+"/api/v1"+c.path, "application/json", c.body, h); code != 403 {
				t.Errorf("%s %v = %d, want 403", c.path, h, code)
			}
		}
		if code, _ := request(t, "GET", ts.URL+"/api/v1"+c.path, "", "", nil); code == 200 {
			t.Errorf("GET %s answered 200", c.path)
		}
	}
	if code, _ := request(t, "POST", ts.URL+"/api/v1/repos/scan", "application/json", `{"repo":"o/r","version":"v1","extra":1}`, nil); code != 400 || called {
		t.Errorf("unknown field = %d (called %v)", code, called)
	}
	if code, _ := request(t, "POST", ts.URL+"/api/v1/repos/import", "application/json", `{"repo":"o/r","version":"v1","sha":"x","skills":[]}`, nil); code != 400 || called {
		t.Errorf("invalid input = %d (called %v)", code, called)
	}
}

func TestRepoRoutesMapErrors(t *testing.T) {
	for _, tc := range []struct {
		err  error
		code int
		text string
	}{
		{skills.Refused(skills.ErrForbidden, "agents may import only from the repositories listed in import.agent_repos, and evil/repo is not one of them; ask the owner to import it in the web UI or to add it to the list"), 403, "evil/repo is not one of them"},
		{skills.Refused(skills.ErrNotFound, "GitHub has no public repository o/r"), 404, "GitHub has no public repository o/r"},
		{skills.Refused(skills.ErrUnavailable, "GitHub did not answer in time; try again"), 502, "GitHub did not answer in time; try again"},
		{skills.Refused(skills.ErrInvalid, "give the version and the folder in their own fields"), 400, "give the version and the folder in their own fields"},
	} {
		f := &skillstest.Fake{
			RepoScanFunc: func(context.Context, skills.Principal, skills.RepoScanInput) (skills.RepoScan, error) {
				return skills.RepoScan{}, tc.err
			},
			RepoImportFunc: func(context.Context, skills.Principal, skills.RepoImportInput) (skills.RepoImport, error) {
				return skills.RepoImport{}, tc.err
			},
		}
		ts := fakeServer(t, f)
		for path, body := range map[string]string{"/repos/scan": scanBody, "/repos/import": importBody} {
			code, got := request(t, "POST", ts.URL+"/api/v1"+path, "application/json", body, nil)
			if code != tc.code || !strings.Contains(got, `"kind":"refused"`) || !strings.Contains(got, tc.text) {
				t.Errorf("%s %v = %d %s, want %d", path, tc.err, code, got, tc.code)
			}
		}
	}
}
