package web_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/web"
)

func (s *site) seed() {
	s.t.Helper()
	s.mk("w", "git-workflow", "git", "# Git\n\nText.\n")
	s.mk("w", "code-review", "git", "# Before you start\n\nUse [[skill:git-workflow]].\n")
	s.mk("w", "release", "git", "# Steps\n\nUse [[skill:git-workflow]].\n")
	s.mk("w", "tdd", "testing", "# Cycle\n\nRed, green.\n")
	s.mk("w", "draft-only", "testing", "# Notes\n\nNothing.\n")
	s.publish("w", "git-workflow", 1, false)
	s.publish("w", "release", 2, true, "git-workflow")
	s.publish("agent", "code-review", 1, false, "git-workflow")
	s.publish("w", "tdd", 1, false)
}

func TestHome(t *testing.T) {
	s := newSite(t)
	s.seed()
	resp, body := s.as("w").get("/")
	wantStatus(t, resp, body, 200)
	wantAll(t, body, `href="/skills/code-review"`, `href="/skills/draft-only"`, `href="/?category=git"`, `href="/?category=testing"`,
		"unpublished", "manual", "Latest publishes", "agents (implementor)", `action="/categories"`, `href="/skills/new"`)
	if strings.Index(body, `id="cat-git"`) > strings.Index(body, `id="cat-testing"`) {
		t.Errorf("categories out of order")
	}
	lacks(t, body, "Deleted skills")

	// The unpublished mark sits on draft-only, not on tdd.
	if i := strings.Index(body, `href="/skills/draft-only"`); !strings.Contains(body[i:i+300], "unpublished") {
		t.Errorf("no unpublished mark on draft-only")
	}
	if i := strings.Index(body, `href="/skills/tdd"`); strings.Contains(body[i:i+120], "unpublished") {
		t.Errorf("unpublished mark on tdd")
	}

	// Search by ?q=.
	resp, body = s.as("w").get("/?q=review")
	wantStatus(t, resp, body, 200)
	wantAll(t, body, `href="/skills/code-review"`)
	lacks(t, body, `href="/skills/tdd"`)
	_, body = s.as("w").get("/?q=zzzz-nothing")
	wantAll(t, body, "No skills match")

	// A reader sees published skills and no buttons.
	resp, body = s.as("r").get("/")
	wantStatus(t, resp, body, 200)
	wantAll(t, body, `href="/skills/tdd"`, `href="/skills/release"`)
	lacks(t, body, "draft-only", "unpublished", `action="/categories`, `href="/skills/new"`, "Rename", "Delete category", "Deleted skills")

	// A writer sees no link to the deleted skills; an admin sees it with the count.
	if _, b := s.as("w").get("/"); strings.Contains(b, "Deleted skills") {
		t.Errorf("writer sees the link")
	}
	_, body = s.as("adm").get("/")
	wantAll(t, body, "Deleted skills (0)")
	d := s.e
	if err := d.DeleteSkill(t.Context(), s.who("w"), "draft-only", 1); err != nil {
		t.Fatal(err)
	}
	_, body = s.as("adm").get("/")
	wantAll(t, body, "Deleted skills (1)")
	lacks(t, body, `href="/skills/draft-only"`)
}

func TestHomeLatestPublishesAreTen(t *testing.T) {
	s := newSite(t)
	for i := 0; i < 12; i++ {
		n := "skill-" + string(rune('a'+i))
		s.mk("w", n, "many", "# T\n\nx\n")
		s.publish("w", n, 1, false)
	}
	_, body := s.as("w").get("/")
	i := strings.Index(body, "Latest publishes")
	if got := strings.Count(body[i:], "<tr><td>"); got != 10 {
		t.Errorf("latest rows = %d, want 10", got)
	}
}

func TestHomeEscapes(t *testing.T) {
	s := newSite(t)
	s.category("w", "bad")
	_, err := s.e.CreateSkill(t.Context(), s.who("w"), skills.SkillInput{Name: "evil", Category: "bad", Description: `<script>alert(1)</script> "q" <img src=x onerror=y>`, Trigger: `<b>x</b>`})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.e.CreateSkill(t.Context(), s.who("w"), skills.SkillInput{Name: "evil-two", Category: "bad", Description: `<script>alert(2)</script>`}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/", "/?q=evil", "/graph/data"} {
		_, body := s.as("w").get(path)
		lacks(t, body, "<script>alert", "<img src=x", "<b>x</b>", "onerror=y>")
	}
	_, body := s.as("w").get("/")
	wantAll(t, body, "&lt;script&gt;")
}

func TestCategoryForms(t *testing.T) {
	s := newSite(t)
	s.seed()
	u := s.as("w")

	// create
	resp, body := u.post("/categories", url.Values{"name": {"ops"}})
	wantStatus(t, resp, body, 303)
	_, body = u.get("/")
	wantAll(t, body, `id="cat-ops"`)

	// rename, with the revision from the page
	rev := regexp.MustCompile(`action="/categories/ops" class="inline">\s*<input type="hidden" name="csrf" value="[^"]*"><input type="hidden" name="rev" value="(\d+)"`).FindStringSubmatch(body)
	if rev == nil {
		t.Fatalf("no rename form for ops:\n%s", body)
	}
	resp, body = u.post("/categories/ops", url.Values{"new_name": {"operations"}, "rev": {rev[1]}})
	wantStatus(t, resp, body, 303)
	_, body = u.get("/")
	wantAll(t, body, `id="cat-operations"`)
	lacks(t, body, `id="cat-ops"`)

	// a stale rename shows both values and changes nothing
	resp, body = u.post("/categories/operations", url.Values{"new_name": {"ops2"}, "rev": {rev[1]}})
	wantStatus(t, resp, body, 409)
	wantAll(t, body, "changed since revision", `id="cat-operations"`)

	// delete: a category with skills shows the C7 text with links
	resp, body = u.post("/categories/git/delete", url.Values{"rev": {"1"}})
	wantStatus(t, resp, body, 409)
	wantAll(t, body, `<a href="/?category=git">git</a> cannot be deleted: it holds <a href="/skills/code-review">code-review</a>, <a href="/skills/git-workflow">git-workflow</a> and <a href="/skills/release">release</a>`)

	// an empty one goes
	cats, _ := s.e.Categories(t.Context(), s.who("w"))
	for _, c := range cats {
		if c.Name == "operations" {
			resp, body = u.post("/categories/operations/delete", url.Values{"rev": {itoa(c.Rev)}})
			wantStatus(t, resp, body, 303)
		}
	}
	_, body = u.get("/")
	lacks(t, body, `id="cat-operations"`)

	// a bad name keeps the page and says why
	resp, body = u.post("/categories", url.Values{"name": {"Bad Name"}})
	wantStatus(t, resp, body, 400)
	wantAll(t, body, "not a category name")

	// a reader cannot, and the text is the one of the engine
	resp, body = s.as("r").post("/categories", url.Values{"name": {"nope"}})
	wantStatus(t, resp, body, 403)
	wantAll(t, body, "this login may read skills, not change them")
	// a login with no role gets the fixed text, never the engine's
	resp, body = s.as("x").post("/categories", url.Values{"name": {"nope"}})
	wantStatus(t, resp, body, 403)
	lacks(t, body, "needs the", "xavier")
	// another tenant has its own categories
	_, body = s.as("wb").get("/")
	lacks(t, body, `id="cat-git"`, "git-workflow")
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func TestNewSkill(t *testing.T) {
	s := newSite(t)
	u := s.as("w")
	resp, body := u.get("/skills/new")
	wantStatus(t, resp, body, 200)
	wantAll(t, body, "There is no category yet")
	s.category("w", "misc")
	s.category("w", "other")
	_, body = u.get("/skills/new?category=other")
	wantAll(t, body, `<option value="other" selected>`, `<option value="misc">`)
	wantAll(t, body, `name="name"`, `enctype="multipart/form-data"`, `type="file"`)

	// by fields
	resp, body = u.postFile("/skills", map[string]string{"name": "first", "category": "misc", "description": "The first", "trigger": "when asked", "markdown": "# Hello\n\nWorld.\n"}, "", "")
	wantStatus(t, resp, body, 303)
	if loc := resp.Header.Get("Location"); loc != "/skills/first" {
		t.Errorf("Location = %q", loc)
	}
	d, err := s.e.GetDraft(t.Context(), s.who("w"), "first")
	if err != nil || len(d.Cards) != 1 || d.Cards[0].Body != "World." {
		t.Fatalf("draft = %+v, %v", d, err)
	}

	// by upload of one .md
	resp, body = u.postFile("/skills", map[string]string{"name": "second", "category": "misc", "description": "From a file", "markdown": "ignored"}, "SKILL.md", "# From file\n\nBody.\n")
	wantStatus(t, resp, body, 303)
	d, err = s.e.GetDraft(t.Context(), s.who("w"), "second")
	if err != nil || len(d.Cards) != 1 || d.Cards[0].Title != "From file" {
		t.Fatalf("draft = %+v, %v", d, err)
	}

	// skill.zip: the C7 text, and the entered fields stay
	resp, body = u.postFile("/skills", map[string]string{"name": "third", "category": "misc", "description": "My description", "trigger": "my trigger", "markdown": "my text"}, "skill.zip", "PK")
	wantStatus(t, resp, body, 400)
	wantAll(t, body, "only markdown files (.md or .markdown) can be imported, not skill.zip", `value="third"`, "My description", `value="my trigger"`, "my text")
	if _, err := s.e.GetDraft(t.Context(), s.who("w"), "third"); err == nil {
		t.Errorf("skill.zip created a skill")
	}

	// a category that does not exist is shown as a bad input
	resp, body = u.postFile("/skills", map[string]string{"name": "fourth", "category": "ghost", "description": "d"}, "", "")
	wantStatus(t, resp, body, 400)
	wantAll(t, body, "no category is named", `value="fourth"`)

	// a name in use shows the C7 text and keeps the fields
	resp, body = u.postFile("/skills", map[string]string{"name": "first", "category": "misc", "description": "Again"}, "", "")
	wantStatus(t, resp, body, 409)
	wantAll(t, body, `a skill named &#34;<a href="/skills/first">first</a>&#34; already exists`, "Again")

	// a reader has no form and cannot post
	resp, body = s.as("r").get("/skills/new")
	wantStatus(t, resp, body, 403)
	resp, body = s.as("r").postFile("/skills", map[string]string{"name": "r1", "category": "misc", "description": "x"}, "", "")
	wantStatus(t, resp, body, 403)
	wantAll(t, body, "this login may read skills, not change them")
}

func TestGraphData(t *testing.T) {
	s := newSite(t)
	s.seed()
	s.mk("wb", "other-tenant", "git", "# X\n\ny\n")
	type node struct {
		ID, Category, URL string
		Links             int
		Published         bool
	}
	type edge struct{ Source, Target string }
	read := func(who string) (nodes map[string]node, edges []edge) {
		resp, body := s.as(who).get("/graph/data")
		wantStatus(t, resp, body, 200)
		if ct := resp.Header.Get("Content-Type"); ct != "application/json" {
			t.Errorf("content type %q", ct)
		}
		var g struct {
			Nodes []node
			Edges []edge
		}
		if err := json.Unmarshal([]byte(body), &g); err != nil {
			t.Fatal(err, body)
		}
		nodes = map[string]node{}
		for _, n := range g.Nodes {
			nodes[n.ID] = n
		}
		return nodes, g.Edges
	}
	nodes, edges := read("w")
	if len(nodes) != 5 || nodes["other-tenant"].ID != "" {
		t.Errorf("writer nodes = %v", nodes)
	}
	if n := nodes["tdd"]; n.Links != 0 || n.Category != "testing" || n.URL != "/skills/tdd" || !n.Published {
		t.Errorf("tdd (no edges) = %+v", n)
	}
	if nodes["draft-only"].Published {
		t.Errorf("draft-only reads as published")
	}
	if len(edges) != 2 {
		t.Fatalf("writer edges = %v", edges)
	}
	for _, e := range edges {
		if e.Target != "git-workflow" || (e.Source != "release" && e.Source != "code-review") {
			t.Errorf("edge %v: the mentioning skill is the source", e)
		}
	}
	if nodes["git-workflow"].Links != 2 {
		t.Errorf("git-workflow degree = %d", nodes["git-workflow"].Links)
	}

	nodes, edges = read("r")
	if len(nodes) != 4 || nodes["draft-only"].ID != "" || nodes["tdd"].ID == "" || len(edges) != 2 {
		t.Errorf("reader sees %v, %v", nodes, edges)
	}
	// a person with no role gets nothing
	resp, body := s.as("x").get("/graph/data")
	wantStatus(t, resp, body, 403)
	// the other tenant sees only its own skill
	nodes, edges = read("wb")
	if len(nodes) != 1 || nodes["other-tenant"].ID == "" || len(edges) != 0 {
		t.Errorf("tenant b sees %v, %v", nodes, edges)
	}
	// the page itself
	resp, body = s.as("w").get("/graph")
	wantStatus(t, resp, body, 200)
	wantAll(t, body, `id="__________cytoscape_stylesheet"`, `data-src="/graph/data"`, `/static/graph.js`, `/static/cytoscape.min.js`)
}

func TestSuggest(t *testing.T) {
	s := newSite(t)
	for i := 0; i < 25; i++ {
		s.mk("w", "many-"+string(rune('a'+i)), "bulk", "# T\n\nx\n")
	}
	s.mk("w", "tdd", "misc", "# T\n\nx\n")
	s.mk("wb", "many-elsewhere", "misc", "# T\n\nx\n")
	get := func(who, q string) (int, []map[string]string) {
		resp, body := s.as(who).get("/skills/suggest?q=" + url.QueryEscape(q))
		var out []map[string]string
		if resp.StatusCode == 200 {
			if err := json.Unmarshal([]byte(body), &out); err != nil {
				t.Fatal(err, body)
			}
		}
		return resp.StatusCode, out
	}
	code, list := get("w", "many")
	if code != 200 || len(list) != 20 {
		t.Fatalf("many: %d, %d items", code, len(list))
	}
	if list[0]["name"] != "many-a" || list[0]["description"] != "About many-a" {
		t.Errorf("first = %v", list[0])
	}
	if _, list = get("w", "dd"); len(list) != 1 || list[0]["name"] != "tdd" {
		t.Errorf("dd = %v", list)
	}
	if _, list = get("w", "elsewhere"); len(list) != 0 {
		t.Errorf("another tenant's skill suggested: %v", list)
	}
	if code, _ = get("r", "many"); code != 403 {
		t.Errorf("reader = %d, want 403", code)
	}
	if code, _ = get("x", "many"); code != 403 {
		t.Errorf("no role = %d, want 403", code)
	}
}

func TestHistory(t *testing.T) {
	s := newSite(t)
	s.seed()
	s.as("w") // session
	a := s.who("agent")
	if _, err := s.e.CreateSkill(t.Context(), a, skills.SkillInput{Name: "by-agent", Description: "d", Category: "git"}); err != nil {
		t.Fatal(err)
	}
	resp, body := s.as("w").get("/history")
	wantStatus(t, resp, body, 200)
	wantAll(t, body, "agents (implementor)", `href="/skills/by-agent"`, "created", "wanda", "in git")
	// newest first
	if strings.Index(body, "by-agent") > strings.Index(body, "git-workflow") {
		t.Errorf("not newest first")
	}
	_, body = s.as("w").get("/history?skill=release")
	wantAll(t, body, `href="/skills/release"`)
	lacks(t, body, "by-agent")

	// a reader sees events of published skills and categories, not of drafts
	_, body = s.as("r").get("/history")
	wantAll(t, body, `href="/skills/tdd"`)
	lacks(t, body, "draft-only", "by-agent")
	// no role: 403
	resp, body = s.as("x").get("/history")
	wantStatus(t, resp, body, 403)
	// another tenant sees nothing of tenant a
	_, body = s.as("wb").get("/history")
	lacks(t, body, "git-workflow", "wanda")
}

func TestHistoryPages(t *testing.T) {
	s := newSite(t)
	s.category("w", "bulk")
	for i := 1; i <= 1000; i++ {
		s.mk("w", fmt.Sprintf("s-%04d", i), "bulk", "# T\n\nx\n")
	}
	re := regexp.MustCompile(`href="/skills/(s-\d{4})"`)
	next, seen, pages := "/history?limit=50", []string{}, 0
	var calls int32
	for next != "" {
		before := s.hist.Load()
		_, body := s.as("w").get(next)
		if d := s.hist.Load() - before; calls == 0 {
			calls = d
		} else if d != calls {
			t.Fatalf("History calls per page: %d then %d", calls, d)
		}
		names := re.FindAllStringSubmatch(body, -1)
		if pages == 0 && (len(names) != 50 || names[0][1] != "s-1000" || names[49][1] != "s-0951") {
			t.Fatalf("first page holds %d, first %v", len(names), names[0])
		}
		for _, m := range names {
			seen = append(seen, m[1])
		}
		pages++
		next = ""
		if m := regexp.MustCompile(`<a href="(/history\?[^"]*)">Older</a>`).FindStringSubmatch(body); m != nil {
			next = strings.ReplaceAll(m[1], "&amp;", "&")
		}
		if pages == 1 {
			// New events do not move a page that was linked before: the link carries the seq.
			s.mk("w", "s-late", "bulk", "# T\n\nx\n")
		}
	}
	if calls != 1 || pages != 21 || len(seen) != 1000 {
		t.Fatalf("calls per page %d, pages %d, skills seen %d", calls, pages, len(seen))
	}
	for i, n := range seen {
		if want := fmt.Sprintf("s-%04d", 1000-i); n != want {
			t.Fatalf("event %d is %s, want %s: a gap or a repeat", i, n, want)
		}
	}
}

func TestReaderHistoryFollowsTheEngine(t *testing.T) {
	s := newSite(t)
	s.mk("w", "gone", "git", "# T\n\nx\n")
	s.publish("w", "gone", 1, false)
	if err := s.e.DeleteSkill(t.Context(), s.who("w"), "gone", 1); err != nil {
		t.Fatal(err)
	}
	s.mk("w", "gone", "git", "# T\n\nx\n") // the name is reused, by a draft
	s.mk("w", "old-name", "git", "# T\n\nx\n")
	s.publish("w", "old-name", 1, false)
	d, _ := s.e.GetDraft(t.Context(), s.who("w"), "old-name")
	newName := "new-name"
	if _, err := s.e.UpdateSkill(t.Context(), s.who("w"), "old-name", skills.SkillPatch{Rev: d.Rev, Name: &newName}); err != nil {
		t.Fatal(err)
	}
	_, body := s.as("r").get("/history")
	wantAll(t, body, `href="/skills/new-name"`)
	lacks(t, body, `href="/skills/gone"`, ">gone<")
	_, body = s.as("w").get("/history")
	wantAll(t, body, `href="/skills/gone"`)
}

// TestCSRFOnEveryPost posts every POST route of the page areas with no token, a
// wrong one and a cross-site mark, and with the token as a control that the
// route exists. The table is the set of C14 routes built so far; a route that is
// registered and not in the table fails the test.
func TestCSRFOnEveryPost(t *testing.T) {
	table := map[string]string{
		"POST /categories":                 "/categories",
		"POST /categories/{name}":          "/categories/git",
		"POST /categories/{name}/delete":   "/categories/git/delete",
		"POST /skills":                     "/skills",
		"POST /skills/{name}/cards":        "/skills/git-workflow/cards",
		"POST /cards/{id}/save":            "/cards/1/save",
		"POST /cards/{id}/move":            "/cards/1/move",
		"POST /cards/{id}/split":           "/cards/1/split",
		"POST /cards/{id}/join":            "/cards/1/join",
		"POST /cards/{id}/explode":         "/cards/1/explode",
		"POST /cards/{id}/delete":          "/cards/1/delete",
		"POST /skills/{name}/settings":     "/skills/git-workflow/settings",
		"POST /skills/{name}/delete":       "/skills/git-workflow/delete",
		"POST /skills/{name}/import":       "/skills/git-workflow/import",
		"POST /import/scan":                "/import/scan",
		"POST /import":                     "/import",
		"POST /skills/{name}/files":        "/skills/git-workflow/files",
		"POST /skills/{name}/files/delete": "/skills/git-workflow/files/delete",
		"POST /skills/{name}/publish":      "/skills/git-workflow/publish",
		"POST /skills/{name}/restore":      "/skills/git-workflow/restore",
		"POST /deleted/{id}/restore":       "/deleted/1/restore",
	}
	s := newSite(t)
	s.seed()
	for _, pattern := range web.PostRoutes(web.Options{Service: s.e}) {
		if _, ok := table[pattern]; !ok {
			t.Errorf("%s is registered but not in the CSRF table", pattern)
		}
	}
	u := s.as("w")
	tok := u.token()
	for pattern, path := range table {
		send := func(cookie bool, field, site string) int {
			req, _ := http.NewRequest(http.MethodPost, s.base+path, strings.NewReader(url.Values{"csrf": {field}, "name": {"zz"}, "rev": {"1"}}.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("X-Test-As", "w")
			if cookie {
				req.AddCookie(&http.Cookie{Name: "anyskills_csrf", Value: tok})
			}
			if site != "" {
				req.Header.Set("Sec-Fetch-Site", site)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			_ = resp.Body.Close()
			return resp.StatusCode
		}
		for name, c := range map[string]struct {
			cookie      bool
			field, site string
		}{"no cookie": {false, tok, ""}, "wrong token": {true, "x", ""}, "no token": {true, "", ""}, "cross-site": {true, tok, "cross-site"}} {
			if got := send(c.cookie, c.field, c.site); got != http.StatusForbidden {
				t.Errorf("%s with %s = %d, want 403", pattern, name, got)
			}
		}
	}
	// the nothing-was-changed check: category git still has its skills, no zz was made
	cats, _ := s.e.Categories(t.Context(), s.who("w"))
	for _, c := range cats {
		if c.Name == "zz" {
			t.Errorf("a rejected post created a category")
		}
	}
}

func TestRolesAndTenantFromSession(t *testing.T) {
	s := newSite(t)
	s.seed()
	// no session at all
	req, _ := http.NewRequest(http.MethodGet, s.base+"/graph/data", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Errorf("anonymous = %d", resp.StatusCode)
	}
	// tenant is not taken from the request
	_, body := s.as("w").get("/?tenant=b")
	wantAll(t, body, "git-workflow")
}

func TestMalformedAndUnsafeUploads(t *testing.T) {
	s := newSite(t)
	s.category("w", "misc")
	u := s.as("w")
	// a multipart content type with no boundary, and a body that is not multipart
	for name, c := range map[string]struct{ ct, body string }{
		"no boundary":  {"multipart/form-data", "x"},
		"bad boundary": {"multipart/form-data; boundary=abc", "--abc\r\nbroken"},
	} {
		resp, body := u.postRaw("/skills", c.ct, c.body)
		if resp.StatusCode != 400 || !strings.Contains(body, "the form could not be read") || strings.Contains(body, "multipart:") {
			t.Errorf("%s: %d %s", name, resp.StatusCode, mainOf(body))
		}
	}
	// multipart with no CSRF token part is refused
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("name", "nope")
	_ = mw.Close()
	resp, body := u.postRaw("/skills", mw.FormDataContentType(), buf.String())
	wantStatus(t, resp, body, 403)
	// oversize, non-UTF-8 and NUL uploads are refused and create nothing
	for name, content := range map[string]string{
		"oversize": strings.Repeat("a", 1<<20+10), "non-utf8": "# T\n\n\xff\xfe\n", "nul": "# T\n\x00\n",
	} {
		resp, body := u.postFile("/skills", map[string]string{"name": "up-" + name[:3], "category": "misc", "description": "d"}, "SKILL.md", content)
		if resp.StatusCode != 400 {
			t.Errorf("%s: status %d", name, resp.StatusCode)
		}
		if _, err := s.e.GetDraft(t.Context(), s.who("w"), "up-"+name[:3]); err == nil {
			t.Errorf("%s created a skill", name)
		}
		_ = body
	}
	// a body over the limit is 413
	resp, body = u.postFile("/skills", map[string]string{"name": "big", "category": "misc", "description": "d"}, "SKILL.md", strings.Repeat("a", 3<<20))
	wantStatus(t, resp, body, 413)
}

func TestMissingThingInTheURLStays404(t *testing.T) {
	s := newSite(t)
	u := s.as("w")
	for _, path := range []string{"/categories/ghost", "/categories/ghost/delete"} {
		resp, body := u.post(path, url.Values{"rev": {"1"}, "new_name": {"x"}})
		if resp.StatusCode != 404 {
			t.Errorf("POST %s = %d, want 404: %s", path, resp.StatusCode, mainOf(body))
		}
	}
}

func TestChangedMark(t *testing.T) {
	s := newSite(t)
	s.mk("w", "a", "git", "# T\n\nx\n")
	s.publish("w", "a", 1, false)
	_, body := s.as("w").get("/")
	lacks(t, body, `badge changed`)
	d, _ := s.e.GetDraft(t.Context(), s.who("w"), "a")
	desc := "a new description"
	if _, err := s.e.UpdateSkill(t.Context(), s.who("w"), "a", skills.SkillPatch{Rev: d.Rev, Description: &desc}); err != nil {
		t.Fatal(err)
	}
	_, body = s.as("w").get("/")
	wantAll(t, body, `badge changed`)
	_, body = s.as("r").get("/")
	lacks(t, body, `badge changed`)
}
