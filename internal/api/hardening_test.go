package api_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/szymonrychu/any-skills/internal/api"
	"github.com/szymonrychu/any-skills/internal/auth"
	"github.com/szymonrychu/any-skills/internal/auth/authtest"
	"github.com/szymonrychu/any-skills/internal/config"
	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/skills/skillstest"
)

func fakeServer(t *testing.T, f *skillstest.Fake) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(api.New(api.Options{Service: f, Auth: api.Local(local)}).Handler())
	t.Cleanup(ts.Close)
	return ts
}

func request(t *testing.T, method, url, ctype, body string, hdr map[string]string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var b strings.Builder
	_, _ = fmt.Fprint(&b, readAll(resp))
	return resp.StatusCode, b.String()
}

func readAll(resp *http.Response) string {
	var sb strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := resp.Body.Read(buf)
		sb.Write(buf[:n])
		if err != nil {
			return sb.String()
		}
	}
}

func TestErrorTextsDoNotLeakWrappedDetail(t *testing.T) {
	const leak = "pq: relation skills_t7 does not exist"
	for _, tc := range []struct {
		name string
		err  error
		code int
		want string // shown in the body, "" for none
	}{
		{"400 wrapped store error", fmt.Errorf("load: %w: %s", skills.ErrInvalid, leak), 400, "invalid input"},
		{"400 joined with a driver error", fmt.Errorf("%w: %w", skills.ErrInvalid, errors.New(leak)), 400, ""},
		{"400 untyped, even in the validation shape", fmt.Errorf("%w: %s", skills.ErrInvalid, leak), 400, "invalid input"},
		{"400 refusal", skills.Refused(skills.ErrInvalid, "title is required"), 400, "title is required"},
		{"403", fmt.Errorf("%w: %s", skills.ErrForbidden, leak), 403, ""},
		{"404", fmt.Errorf("%w: %s", skills.ErrNotFound, leak), 404, ""},
		{"409 exists", fmt.Errorf("%w: %s", skills.ErrExists, leak), 409, ""},
		{"409 conflict", fmt.Errorf("%w: %s", skills.ErrConflict, leak), 409, ""},
		{"404 subject", fmt.Errorf("get: %s: %w", leak, skills.NotFound("skill %s", "tdd")), 404, "skill tdd"},
		{"stale inside a wrapper", fmt.Errorf("%s: %w", leak, &skills.StaleError{What: "card 4", Got: 1, Now: 2, Title: "T", Text: "b"}), 409, "card 4 changed since revision 1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &skillstest.Fake{CategoriesFunc: func(context.Context, skills.Principal) ([]skills.Category, error) { return nil, tc.err }}
			code, body := request(t, "GET", fakeServer(t, f).URL+"/api/v1/categories", "", "", nil)
			if code != tc.code || strings.Contains(body, leak) || strings.Contains(body, "relation") || !strings.Contains(body, tc.want) {
				t.Errorf("= %d %s, want %d showing %q and no store text", code, body, tc.code, tc.want)
			}
		})
	}
}

func TestWritesNeedJSONContentType(t *testing.T) {
	var called bool
	f := &skillstest.Fake{CreateCategoryFunc: func(context.Context, skills.Principal, string) (skills.Category, error) {
		called = true
		return skills.Category{Name: "git"}, nil
	}}
	url := fakeServer(t, f).URL + "/api/v1/categories"
	for _, ct := range []string{"", "text/plain", "application/x-www-form-urlencoded", "application/json; charset=latin1"} {
		if code, _ := request(t, "POST", url, ct, `{"name":"git"}`, nil); code != 415 || called {
			t.Errorf("content type %q = %d (called %v), want 415", ct, code, called)
		}
	}
	for _, ct := range []string{"application/json", "application/json; charset=utf-8"} {
		if code, body := request(t, "POST", url, ct, `{"name":"git"}`, nil); code != 201 {
			t.Errorf("content type %q = %d %s, want 201", ct, code, body)
		}
	}
}

func TestForeignPageCannotWrite(t *testing.T) {
	var calls int
	f := &skillstest.Fake{
		PublishFunc: func(context.Context, skills.Principal, string, skills.PublishInput) (skills.Version, error) {
			calls++
			return skills.Version{}, nil
		},
		UndeleteSkillFunc: func(context.Context, skills.Principal, skills.SkillID, skills.UndeleteInput) (skills.Draft, error) {
			calls++
			return skills.Draft{}, nil
		},
	}
	ts := fakeServer(t, f)
	for _, h := range []map[string]string{
		{"Sec-Fetch-Site": "cross-site"},
		{"Sec-Fetch-Site": "same-site"},
		{"Origin": "https://evil.example"},
	} {
		// a body-less POST and a simple-request JSON POST from a page
		for _, path := range []string{"/api/v1/deleted/4/restore", "/api/v1/skills/tdd/publish"} {
			if code, _ := request(t, "POST", ts.URL+path, "", "", h); code != 403 {
				t.Errorf("%v %s = %d, want 403", h, path, code)
			}
			if code, _ := request(t, "POST", ts.URL+path, "text/plain", `{"draft_rev":1}`, h); code != 403 {
				t.Errorf("%v %s with a body = %d, want 403", h, path, code)
			}
		}
	}
	if calls != 0 {
		t.Fatalf("the service was reached %d times from a foreign page", calls)
	}
	same := map[string]string{"Sec-Fetch-Site": "same-origin"}
	if code, _ := request(t, "POST", ts.URL+"/api/v1/deleted/4/restore", "", "", same); code != 200 {
		t.Errorf("same-origin body-less POST = %d, want 200", code)
	}
	if code, _ := request(t, "POST", ts.URL+"/api/v1/deleted/4/restore", "", "", nil); code != 200 {
		t.Errorf("non-browser POST = %d, want 200", code)
	}
}

func TestBodyIsOneValidJSONValue(t *testing.T) {
	var got skills.PublishInput
	f := &skillstest.Fake{PublishFunc: func(_ context.Context, _ skills.Principal, _ string, in skills.PublishInput) (skills.Version, error) {
		got = in
		return skills.Version{}, nil
	}}
	ts := fakeServer(t, f)
	for name, body := range map[string]string{
		"second value":  `{"draft_rev":1}{"draft_rev":2}`,
		"trailing text": `{"draft_rev":1} nope`,
		"negative rev":  `{"draft_rev":-1}`,
		"unknown field": `{"draft_rev":1,"x":1}`,
	} {
		if code, _ := request(t, "POST", ts.URL+"/api/v1/skills/tdd/publish", "application/json", body, nil); code != 400 {
			t.Errorf("%s = %d, want 400", name, code)
		}
	}
	if code, _ := request(t, "POST", ts.URL+"/api/v1/skills/tdd/publish", "application/json", `{"draft_rev":3} `, nil); code != 201 || got.DraftRev != 3 {
		t.Errorf("one value = %d %+v", code, got)
	}
	// a body that is required
	code, body := request(t, "POST", ts.URL+"/api/v1/categories", "application/json", "", nil)
	if code != 400 || !strings.Contains(body, "needs a JSON body") {
		t.Errorf("empty required body = %d %s", code, body)
	}
	code, _ = request(t, "POST", ts.URL+"/api/v1/cards/4/split", "application/json", `{"rev":-1}`, nil)
	if code != 400 {
		t.Errorf("negative rev in a hand-made body = %d, want 400", code)
	}
}

func TestFileRoutesCheckThePath(t *testing.T) {
	f := &skillstest.Fake{}
	ts := fakeServer(t, f)
	for _, p := range []string{"a%5Cb", "a%2F%2Fb", "SKILL.md", "a%2F..%2Fb", "x%00y"} {
		for _, route := range []string{"files", "draft/files"} {
			if code, _ := request(t, "GET", ts.URL+"/api/v1/skills/tdd/"+route+"/"+p, "", "", nil); code != 400 {
				t.Errorf("GET %s %s = %d, want 400", route, p, code)
			}
		}
		if code, _ := request(t, "DELETE", ts.URL+"/api/v1/skills/tdd/draft/files/"+p+"?draft_rev=1", "", "", nil); code != 400 {
			t.Errorf("DELETE %s = %d, want 400", p, code)
		}
		if code, _ := request(t, "PUT", ts.URL+"/api/v1/skills/tdd/draft/files/"+p+"?draft_rev=1", "application/octet-stream", "x", nil); code != 400 {
			t.Errorf("PUT %s = %d, want 400", p, code)
		}
	}
}

func TestRefusalsKeepTheirTextKindAndStatus(t *testing.T) {
	for _, tc := range []struct {
		kind error
		code int
		text string
	}{
		{skills.ErrForbidden, 403, "this login may read skills, not change them"},
		{skills.ErrForbidden, 403, "agents may import only from the repositories listed in import.agent_repos, and evil/repo is not one of them; ask the owner to import it in the web UI or to add it to the list"},
		{skills.ErrForbidden, 403, "only an admin can bring back a deleted skill"},
		{skills.ErrExists, 409, `release cannot be brought back: a skill named "release" exists; give another name`},
		{skills.ErrConflict, 409, "tdd cannot be brought back: its source owner/repo skills/tdd now belongs to the skill tdd-2"},
		{skills.ErrConflict, 409, "a is imported from owner/repo at main; it changes only by importing again"},
		{skills.ErrNotFound, 404, "no such thing here"},
		{skills.ErrInvalid, 400, "only markdown files (.md or .markdown) can be imported, not skill.zip"},
	} {
		want := skills.Refused(tc.kind, tc.text)
		f := &skillstest.Fake{UndeleteSkillFunc: func(context.Context, skills.Principal, skills.SkillID, skills.UndeleteInput) (skills.Draft, error) {
			return skills.Draft{}, fmt.Errorf("engine: %w", want)
		}}
		ts := fakeServer(t, f)
		code, body := request(t, "POST", ts.URL+"/api/v1/deleted/4/restore", "", "", nil)
		if code != tc.code || !strings.Contains(body, `"kind":"refused"`) || !strings.Contains(body, strings.ReplaceAll(strings.ReplaceAll(tc.text, `"`, `\"`), "&", `\u0026`)) {
			t.Errorf("%v = %d %s, want %d with the exact text", tc.kind, code, body, tc.code)
		}
	}
}

func TestLocalModeAnswersOnlyToLoopbackHosts(t *testing.T) {
	ts := httptest.NewServer(api.New(api.Options{
		Service: &skillstest.Fake{RolesFunc: func(context.Context, skills.Principal) ([]skills.Role, error) { return nil, nil }},
		Auth:    api.Local(local),
		MCP:     http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, "mcp") }),
	}).Handler())
	defer ts.Close()
	get := func(path, host string) int {
		req, _ := http.NewRequest("GET", ts.URL+path, nil)
		req.Host = host
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	for _, path := range []string{"/api/v1/whoami", "/mcp"} {
		for _, host := range []string{"evil.example", "evil.example:8080", "127.0.0.1.evil.example", "10.0.0.1:80", "localhost.evil.example"} {
			if code := get(path, host); code != 403 {
				t.Errorf("%s with Host %q = %d, want 403", path, host, code)
			}
		}
		for _, host := range []string{"localhost", "localhost:7878", "127.0.0.1:7878", "127.9.9.9", "[::1]:7878", "[::1]"} {
			if code := get(path, host); code != 200 {
				t.Errorf("%s with Host %q = %d, want 200", path, host, code)
			}
		}
	}
}

func TestAgentHeaderReachesTheService(t *testing.T) {
	iss := authtest.New(t)
	v, err := auth.New(t.Context(), config.Auth{
		OIDC:         config.OIDC{Issuer: iss.URL, Audience: authtest.Audience},
		AgentClients: map[string]string{"agent-proxy": "agents"},
	}, config.Tenancy{DefaultTenant: "t1"}, func(p skills.Principal) skills.Principal { return p })
	if err != nil {
		t.Fatal(err)
	}
	var seen skills.Principal
	f := &skillstest.Fake{RolesFunc: func(_ context.Context, p skills.Principal) ([]skills.Role, error) {
		seen = p
		return nil, nil
	}}
	ts := httptest.NewServer(api.New(api.Options{Service: f, Auth: v.Authenticate}).Handler())
	defer ts.Close()
	whoami := func(token string) skills.Principal {
		t.Helper()
		seen = skills.Principal{}
		code, body := request(t, "GET", ts.URL+"/api/v1/whoami", "", "", map[string]string{
			"Authorization": "Bearer " + token, skills.AgentHeader: "implementor"})
		if code != 200 {
			t.Fatalf("whoami = %d %s", code, body)
		}
		return seen
	}
	if p := whoami(iss.Token(t, map[string]any{"azp": "agent-proxy", "preferred_username": "someone"})); p.Agent != "implementor" || !p.AgentClient || p.Name != "agents" {
		t.Errorf("listed client: Agent %q AgentClient %v Name %q, want implementor, true, agents", p.Agent, p.AgentClient, p.Name)
	}
	if p := whoami(iss.Token(t, map[string]any{"azp": "reviewer", "preferred_username": "reviewer"})); p.Agent != "" || p.AgentClient || p.Name != "reviewer" {
		t.Errorf("ordinary login: Agent %q AgentClient %v Name %q, want none and reviewer", p.Agent, p.AgentClient, p.Name)
	}
}
