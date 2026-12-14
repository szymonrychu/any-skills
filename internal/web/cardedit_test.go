package web_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"github.com/szymonrychu/any-skills/internal/skills"
)

type refusingEditService struct{ cardOpService }

func (refusingEditService) UpdateCard(context.Context, skills.Principal, string, int, skills.CardPatch) (skills.Card, error) {
	return skills.Card{}, fmt.Errorf("%w: title is required", skills.ErrInvalid)
}

func TestCardEditorShowsCardAndLinksBack(t *testing.T) {
	f := &cardOpService{outlineService: outlineService{tree: opTree()}}
	base := start(t, f, local())
	_, outline := get(t, base+"/specs/alpha/outline/plan?card=3&zoom=1")
	wantAll(t, outline, `id="link-edit"`, `href="/specs/alpha/outline/plan/cards/3/edit?zoom=1"`)
	resp, body := get(t, base+"/specs/alpha/outline/plan/cards/3/edit?zoom=1")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	wantAll(t, body, `value="T3"`, `<textarea name="body"`, `href="/specs/alpha/outline/plan?card=3&amp;zoom=1"`,
		`name="at"`, `name="split_title"`, `value="explode"`, `src="/static/cardedit.js"`)
	if resp, _ := get(t, base+"/specs/alpha/outline/plan/cards/42/edit"); resp.StatusCode != http.StatusNotFound {
		t.Errorf("missing card status %d", resp.StatusCode)
	}
}

func TestCardEditorPostSavesOrSplits(t *testing.T) {
	tests := []struct {
		name string
		form url.Values
		call []string
		loc  string
	}{
		{"save", url.Values{"title": {"a"}, "body": {"b\r\nc"}, "op": {"save"}}, []string{"update 3 a/b\nc"}, "?card=3"},
		{"split saves then cuts", url.Values{"title": {"a"}, "body": {"b"}, "op": {"split"}, "at": {"1"}, "split_title": {"tail"}},
			[]string{"update 3 a/b", "split 3 at 1 tail"}, "?card=98"},
		{"split after CRLF body", url.Values{"title": {"a"}, "body": {"b\r\nc"}, "op": {"split"}, "at": {"3"}, "split_title": {"tail"}},
			[]string{"update 3 a/b\nc", "split 3 at 3 tail"}, "?card=98"},
		{"explode saves then splits by headings", url.Values{"title": {"a"}, "body": {"intro\r\n\r\n## Goal\r\n\r\nship"}, "op": {"explode"}, "split_level": {"2"}},
			[]string{"update 3 a/intro\n\n## Goal\n\nship", "explode 3 level 2"}, "?card=3"},
		{"zoom survives", url.Values{"title": {"a"}, "body": {"b"}, "op": {"save"}, "zoom": {"2"}},
			[]string{"update 3 a/b"}, "?card=3&zoom=2"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := &cardOpService{outlineService: outlineService{tree: opTree()}}
			tc.form.Set("csrf", "t")
			resp := postDoc(t, start(t, f, local())+"/specs/alpha/outline/plan/cards/3/edit", tc.form, "t")
			if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/specs/alpha/outline/plan"+tc.loc {
				t.Fatalf("status %d location %q", resp.StatusCode, resp.Header.Get("Location"))
			}
			if len(f.calls) != len(tc.call) {
				t.Fatalf("calls %q, want %q", f.calls, tc.call)
			}
			for i := range tc.call {
				if f.calls[i] != tc.call[i] {
					t.Errorf("call %d = %q, want %q", i, f.calls[i], tc.call[i])
				}
			}
		})
	}
}

func TestCardEditorRefusalRerendersWithTypedValues(t *testing.T) {
	f := &refusingEditService{cardOpService{outlineService: outlineService{tree: opTree()}}}
	form := url.Values{"csrf": {"t"}, "title": {""}, "body": {"typed body"}, "op": {"save"}}
	resp, body := post(t, start(t, f, local())+"/specs/alpha/outline/plan/cards/3/edit", form, "t")
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status %d", resp.StatusCode)
	}
	wantAll(t, body, "title is required", "typed body")
}

func TestCardEditorRefusedSplitDoesNotSave(t *testing.T) {
	for _, tc := range []struct {
		name, id string
		form     url.Values
		msg      string
	}{
		{"empty title", "3", url.Values{"title": {"a"}, "body": {"b"}, "op": {"split"}, "at": {"1"}, "split_title": {""}}, "needs a title"},
		{"bad offset", "3", url.Values{"title": {"a"}, "body": {"b"}, "op": {"split"}, "at": {"x"}, "split_title": {"t"}}, "whole number"},
		{"negative", "3", url.Values{"title": {"a"}, "body": {"b"}, "op": {"split"}, "at": {"-1"}, "split_title": {"t"}}, "whole number"},
		{"offset past the body in runes", "3", url.Values{"title": {"a"}, "body": {"\u00e9\r\nc"}, "op": {"split"}, "at": {"4"}, "split_title": {"t"}}, "outside the body (0..3)"},
		{"explode without headings", "3", url.Values{"title": {"a"}, "body": {"plain text"}, "op": {"explode"}, "split_level": {"0"}}, "no headings to split at"},
		{"root card", "1", url.Values{"title": {"a"}, "body": {"b"}, "op": {"split"}, "at": {"1"}, "split_title": {"t"}}, "the root cannot get a sibling"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &cardOpService{outlineService: outlineService{tree: opTree()}}
			form := tc.form
			form.Set("csrf", "t")
			resp, body := post(t, start(t, f, local())+"/specs/alpha/outline/plan/cards/"+tc.id+"/edit", form, "t")
			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("status %d", resp.StatusCode)
			}
			wantAll(t, body, tc.msg)
			if len(f.calls) != 0 {
				t.Errorf("calls %q, want none", f.calls)
			}
		})
	}
}
