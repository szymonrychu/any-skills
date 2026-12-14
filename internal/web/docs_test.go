package web_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/szymonrychu/any-skills/internal/skills"
)

type docService struct {
	skills.Service
	put     skills.DocInput
	putCall int
	putErr  error
	asked   int
	body    string // replaces the default document body when set
}

func (f *docService) GetDoc(_ context.Context, _ skills.Principal, spec string, kind skills.DocKind, version int) (skills.Document, error) {
	if spec != "alpha" {
		return skills.Document{}, skills.ErrNotFound
	}
	f.asked = version
	if version == 0 {
		version = 3
	}
	d := skills.Document{DocMeta: skills.DocMeta{Spec: spec, Kind: kind, Version: version, CreatedBy: "ann", CreatedAt: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}, Body: "body v" + string(rune('0'+version)) + " <script>x</script> [x](javascript:alert(1))"}
	if f.body != "" {
		d.Body = f.body
	}
	switch kind {
	case skills.DocResearch:
		d.Topic = "cache <i>design</i>"
	case skills.DocImplPlan:
		d.ImplPlan = &skills.ImplPlan{Goal: "ship it", Architecture: "arch", TechStack: "go", Constraints: []string{"c1", "c2"}, ReviewFocus: []string{"r1"}}
	}
	return d, nil
}

func (f *docService) ListDocs(context.Context, skills.Principal, string, skills.DocKind) ([]skills.DocMeta, error) {
	return []skills.DocMeta{{Version: 2, Kind: skills.DocPlan, Note: "second", CreatedBy: "bob", CreatedAt: time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)}, {Version: 1, Kind: skills.DocPlan, Note: "first", CreatedBy: "ann"}}, nil
}

func (f *docService) PutDoc(_ context.Context, _ skills.Principal, _ string, in skills.DocInput) (skills.Document, error) {
	f.put, f.putCall = in, f.putCall+1
	return skills.Document{}, f.putErr
}

// postDoc sends a form with the CSRF cookie set to token (none when empty).
func postDoc(t *testing.T, u string, form url.Values, token string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, u, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if token != "" {
		req.AddCookie(&http.Cookie{Name: "anyskills_csrf", Value: token})
	}
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp
}

func TestDocPageShowsLatestAndVersion(t *testing.T) {
	f := &docService{}
	base := start(t, f, local())
	resp, body := get(t, base+"/specs/alpha/docs/plan")
	if resp.StatusCode != 200 {
		t.Fatalf("status %d", resp.StatusCode)
	}
	wantAll(t, body, "v3", "body v3", "by ann", `/specs/alpha/docs/plan/versions`)
	_, body = get(t, base+"/specs/alpha/docs/plan?version=2")
	wantAll(t, body, "body v2")
	_, body = get(t, base+"/specs/alpha/docs/research")
	wantAll(t, body, "Topic: cache &lt;i&gt;design&lt;/i&gt;")
	_, body = get(t, base+"/specs/alpha/docs/impl_plan")
	wantAll(t, body, "<dt>Goal</dt><dd>ship it</dd>", "<li>c2</li>", "<li>r1</li>")
	_, body = get(t, base+"/specs/alpha/docs/plan/versions")
	wantAll(t, body, "second", "bob", "first", "2026-12-02 09:00")
	if resp, _ := get(t, base+"/specs/alpha/docs/plan?version=x"); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("bad version = %d, want 400", resp.StatusCode)
	}
}

func TestImplPlanFormSplitsLines(t *testing.T) {
	f := &docService{}
	base := start(t, f, local())
	_, form := get(t, base+"/specs/alpha/docs/impl_plan/edit")
	wantAll(t, form, `name="goal" value="ship it"`, "c1\nc2</textarea>", `name="csrf"`)
	resp := postDoc(t, base+"/specs/alpha/docs/impl_plan", url.Values{
		"csrf": {"tok"}, "goal": {"g"}, "architecture": {"a"}, "tech_stack": {"go"},
		"constraints": {"one\r\n\r\n two \n"}, "review_focus": {"x\ny"}, "body": {"b"}, "note": {"n"},
	}, "tok")
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/specs/alpha/docs/impl_plan" {
		t.Fatalf("post = %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	ip := f.put.ImplPlan
	if f.put.Kind != skills.DocImplPlan || ip == nil || ip.Goal != "g" || strings.Join(ip.Constraints, "|") != "one|two" || strings.Join(ip.ReviewFocus, "|") != "x|y" || f.put.Body != "b" || f.put.Note != "n" {
		t.Errorf("put %+v plan %+v", f.put, ip)
	}
}

func TestPlanFormAndSaveRedirectToOutline(t *testing.T) {
	f := &docService{}
	base := start(t, f, local())
	resp, _ := get(t, base+"/specs/alpha/docs/plan/edit")
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/specs/alpha/outline/plan" {
		t.Errorf("get = %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	resp = postDoc(t, base+"/specs/alpha/docs/plan", url.Values{"csrf": {"t"}, "body": {"b"}}, "t")
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/specs/alpha/outline/plan" {
		t.Errorf("post = %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	if f.putCall != 0 {
		t.Errorf("PutDoc called %d times", f.putCall)
	}
}

func TestResearchPostCarriesTopic(t *testing.T) {
	f := &docService{}
	base := start(t, f, local())
	postDoc(t, base+"/specs/alpha/docs/research", url.Values{"csrf": {"t"}, "topic": {"caches"}, "body": {"b"}}, "t")
	if f.put.Topic != "caches" || f.put.ImplPlan != nil {
		t.Errorf("put %+v", f.put)
	}
}

func TestDocPostWithoutCSRFRejected(t *testing.T) {
	f := &docService{}
	base := start(t, f, local())
	form := url.Values{"csrf": {"tok"}, "body": {"b"}}
	for name, resp := range map[string]*http.Response{
		"no cookie":    postDoc(t, base+"/specs/alpha/docs/plan", form, ""),
		"wrong cookie": postDoc(t, base+"/specs/alpha/docs/plan", form, "other"),
		"no field":     postDoc(t, base+"/specs/alpha/docs/plan", url.Values{"body": {"b"}}, "tok"),
	} {
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s = %d, want 403", name, resp.StatusCode)
		}
	}
	if f.putCall != 0 {
		t.Errorf("PutDoc called %d times", f.putCall)
	}
}

func TestInvalidKindIs404(t *testing.T) {
	base := start(t, &docService{}, local())
	for _, p := range []string{"/docs/NotAKind", "/docs/NotAKind/versions", "/docs/NotAKind/edit"} {
		if resp, _ := get(t, base+"/specs/alpha"+p); resp.StatusCode != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", p, resp.StatusCode)
		}
	}
	if resp := postDoc(t, base+"/specs/alpha/docs/NotAKind", url.Values{"csrf": {"t"}}, "t"); resp.StatusCode != http.StatusNotFound {
		t.Errorf("POST unknown kind = %d, want 404", resp.StatusCode)
	}
}

func TestBodyIsRenderedAsSafeMarkdown(t *testing.T) {
	f := &docService{}
	base := start(t, f, local())
	_, body := get(t, base+"/specs/alpha/docs/plan")
	if strings.Contains(body, "<script>x") {
		t.Errorf("raw html passed through:\n%s", body)
	}
	if strings.Contains(body, "javascript:") {
		t.Errorf("javascript: link passed through:\n%s", body)
	}
	if !strings.Contains(body, "<p>body v3") {
		t.Errorf("body not rendered as markdown:\n%s", body)
	}
}

func TestPlanPageHasNoWriteLink(t *testing.T) {
	base := start(t, &docService{}, local())
	for kind, want := range map[string]bool{"plan": false, "research": true, "retro": true} {
		_, body := get(t, base+"/specs/alpha/docs/"+kind)
		if got := strings.Contains(body, "/docs/"+kind+"/edit"); got != want {
			t.Errorf("%s page write link = %v, want %v", kind, got, want)
		}
		wantAll(t, body, "/specs/alpha/outline/"+kind+"/doc")
	}
}

func TestInvalidPostRerendersForm(t *testing.T) {
	f := &docService{putErr: fmt.Errorf("body is required: %w", skills.ErrInvalid)}
	base := start(t, f, local())
	req, _ := http.NewRequest(http.MethodPost, base+"/specs/alpha/docs/research", strings.NewReader(url.Values{
		"csrf": {"t"}, "topic": {"my <topic>"}, "body": {"draft text"},
	}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(&http.Cookie{Name: "anyskills_csrf", Value: "t"})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status %d, want 400", resp.StatusCode)
	}
	wantAll(t, string(b), "body is required", `value="my &lt;topic&gt;"`, "draft text</textarea>", `name="csrf"`)
}

func TestTablesRenderOnEveryPage(t *testing.T) {
	table := "| a | b |\n|:--|--:|\n| 1 | 2 |\n"
	check := func(t *testing.T, page, marker string) {
		t.Helper()
		i := strings.Index(page, marker)
		if i < 0 {
			t.Fatalf("page lacks %q:\n%s", marker, page)
		}
		rest := page[i:]
		j := strings.Index(rest, "<table")
		if j < 0 {
			t.Fatalf("no <table after %q:\n%s", marker, rest)
		}
		end := strings.Index(rest[j:], "</table>")
		if end < 0 {
			t.Fatalf("unclosed table:\n%s", rest)
		}
		if tbl := rest[j : j+end]; strings.Contains(tbl, "style=") || !strings.Contains(tbl, `align="right"`) {
			t.Errorf("table has a style attribute or lost its alignment:\n%s", tbl)
		}
	}
	t.Run("document", func(t *testing.T) {
		_, page := get(t, start(t, &docService{body: table}, local())+"/specs/alpha/docs/plan")
		check(t, page, `class="doc-body"`)
	})
	t.Run("card tree document", func(t *testing.T) {
		f := &outlineService{tree: []skills.OutlineNode{node(1, "Root", table)}}
		_, page := get(t, start(t, f, local())+"/specs/alpha/outline/plan/doc")
		check(t, page, `class="page"`)
	})
	t.Run("cards view", func(t *testing.T) {
		f := &outlineService{tree: []skills.OutlineNode{node(1, "Root", table)}}
		_, page := get(t, start(t, f, local())+"/specs/alpha/outline/plan")
		check(t, page, `class="ol-snip"`)
	})
}
