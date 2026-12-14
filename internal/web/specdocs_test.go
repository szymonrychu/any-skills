package web_test

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"github.com/szymonrychu/any-sdd/internal/sdd"
)

type specDocsService struct {
	outlineService
	imported sdd.OutlineImport
}

func (f *specDocsService) GetSpec(_ context.Context, _ sdd.Principal, name string) (sdd.SpecView, error) {
	return sdd.SpecView{
		Spec: sdd.Spec{ID: 1, Name: name, Title: "Alpha", Status: sdd.SpecDraft},
		Docs: []sdd.DocMeta{
			{Spec: name, Kind: sdd.DocPlan, Version: 3},
			{Spec: name, Kind: sdd.DocResearch, Topic: "cache & co", Version: 2},
			{Spec: name, Kind: "runbook", Version: 1},
		},
		Trees: []sdd.CardKey{{Kind: sdd.DocPlan}, {Kind: "adr"}, {Kind: "runbook"}},
	}, nil
}

func (f *specDocsService) ImportOutline(_ context.Context, _ sdd.Principal, _ string, in sdd.OutlineImport) ([]sdd.Card, error) {
	f.imported = in
	return []sdd.Card{{ID: 1}}, nil
}

func TestSpecPageListsEveryDocumentKind(t *testing.T) {
	_, body := get(t, start(t, &specDocsService{}, local())+"/specs/alpha")
	wantAll(t, body,
		`<td>research: cache &amp; co</td>`, `href="/specs/alpha/outline/research?topic=cache&#43;%26&#43;co"`,
		`<td>adr</td><td><span class="muted">none</span>`, `href="/specs/alpha/outline/adr"`,
		`href="/specs/alpha/docs/runbook?version=1"`, `action="/specs/alpha/outline"`, `name="kind"`)
}

func TestNewDocumentOpensEditor(t *testing.T) {
	base := start(t, &specDocsService{}, local())
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Get(base + "/specs/alpha/outline?kind=adr")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/specs/alpha/outline/adr" {
		t.Errorf("status %d location %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	if resp, _ := get(t, base+"/specs/alpha/outline?kind=Not+A+Kind"); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("bad kind = %d, want 400", resp.StatusCode)
	}
}

func TestEmptyTreeOffersImport(t *testing.T) {
	base := start(t, &specDocsService{}, local())
	_, body := get(t, base+"/specs/alpha/outline/plan")
	wantAll(t, body, `id="form-import-doc"`, "Convert latest document into cards", `id="form-import-md"`)
	_, body = get(t, base+"/specs/alpha/outline/adr")
	wantAll(t, body, `id="form-import-md"`, `href="/specs/alpha/outline/adr" class="on"`)
}

func TestOutlineImportPostsAndRedirects(t *testing.T) {
	f := &specDocsService{}
	base := start(t, f, local())
	resp := postDoc(t, base+"/specs/alpha/outline/research/import", url.Values{"csrf": {"t"}, "topic": {"x"}, "from_document": {"1"}, "split_level": {"2"}}, "t")
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/specs/alpha/outline/research?topic=x" {
		t.Fatalf("status %d location %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	want := sdd.OutlineImport{CardKey: sdd.CardKey{Kind: sdd.DocResearch, Topic: "x"}, SplitLevel: 2, FromDocument: true}
	if f.imported != want {
		t.Errorf("imported %+v", f.imported)
	}
}
