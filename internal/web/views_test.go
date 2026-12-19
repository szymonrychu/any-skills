package web_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/szymonrychu/any-skills/internal/api"
	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/web"
)

func TestViewsRequireToken(t *testing.T) {
	auth := func(r *http.Request) (skills.Principal, error) {
		if r.Header.Get("Authorization") == "" {
			return skills.Principal{}, skills.ErrUnauthenticated
		}
		return skills.Principal{}, fmt.Errorf("%w: several tenants granted, select one with %s", skills.ErrForbidden, skills.TenantHeader)
	}
	srv := api.New(api.Options{Auth: auth})
	api1 := httptest.NewServer(srv.Handler())
	defer api1.Close()
	views := httptest.NewServer(web.NewViews(web.Options{Auth: auth}, srv.Fail))
	defer views.Close()
	for _, token := range []string{"", "Bearer two-tenants"} {
		get := func(url string) (int, string, string) {
			req, _ := http.NewRequest(http.MethodGet, url, nil)
			if token != "" {
				req.Header.Set("Authorization", token)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = resp.Body.Close() }()
			var b struct{ Error string }
			_ = json.NewDecoder(resp.Body).Decode(&b)
			return resp.StatusCode, resp.Header.Get("Content-Type"), b.Error
		}
		wantCode, wantType, wantErr := get(api1.URL + "/api/v1/skills")
		code, ct, msg := get(views.URL + "/views/graph")
		if code != wantCode || ct != wantType || msg != wantErr || wantErr == "" {
			t.Errorf("token %q: views gave %d %q %q, api gave %d %q %q", token, code, ct, msg, wantCode, wantType, wantErr)
		}
	}
}

type viewNode struct {
	ID, Category, Slot string
	Changed            bool
}

func TestGraphView(t *testing.T) {
	s := newSite(t)
	s.mk("w", "base", "git", "# Base\n\nText.\n")
	s.mk("w", "user", "testing", "# Use\n\nUse [[skill:base]].\n")
	s.publish("w", "base", 1, false)
	s.publish("w", "user", 1, false, "base")
	s.mk("w", "wip", "testing", "# Wip\n\nText.\n")

	read := func(who, query string) (int, map[string]viewNode, []map[string]string) {
		resp, body := s.as(who).getView("/views/graph" + query)
		var g struct {
			Nodes []viewNode
			Edges []map[string]string
		}
		if resp.StatusCode == 200 {
			if err := json.Unmarshal([]byte(body), &g); err != nil {
				t.Fatal(err, body)
			}
		}
		nodes := map[string]viewNode{}
		for _, n := range g.Nodes {
			nodes[n.ID] = n
		}
		return resp.StatusCode, nodes, g.Edges
	}
	code, nodes, edges := read("r", "")
	if code != 200 || len(nodes) != 2 || nodes["base"].Slot != "cat-0" || nodes["user"].Slot != "cat-1" || nodes["base"].Category != "git" {
		t.Errorf("reader graph = %d %+v", code, nodes)
	}
	if len(edges) != 1 || edges[0]["source"] != "user" || edges[0]["target"] != "base" {
		t.Errorf("edges = %v", edges)
	}
	if code, _, _ := read("r", "?drafts=true"); code != 403 {
		t.Errorf("reader drafts = %d, want 403", code)
	}
	code, nodes, _ = read("w", "?drafts=true")
	if code != 200 || len(nodes) != 3 || !nodes["wip"].Changed || nodes["base"].Changed {
		t.Errorf("writer drafts = %d %+v", code, nodes)
	}
	if _, nodes, _ = read("w", ""); len(nodes) != 2 || nodes["wip"].ID != "" {
		t.Errorf("writer without drafts = %+v", nodes)
	}
	resp, body := s.as("r").getView("/views/graph-style")
	wantStatus(t, resp, body, 200)
	var st struct {
		Layout    struct{ Name string }
		Slots     map[string]struct{ Fill, Border string }
		Selectors []struct{ Selector string }
	}
	if err := json.Unmarshal([]byte(body), &st); err != nil {
		t.Fatal(err, body)
	}
	if st.Layout.Name != "fcose" || len(st.Selectors) == 0 || st.Slots["cat-0"].Fill == "" || st.Slots["cat-0"].Border == "" || st.Slots["cat-other"].Fill == "" {
		t.Errorf("graph-style = %s", body)
	}
	for _, n := range []string{"base", "user"} {
		if _, ok := st.Slots[nodes[n].Slot]; !ok {
			t.Errorf("slot %q of %s is not in graph-style", nodes[n].Slot, n)
		}
	}
}

func TestSkillView(t *testing.T) {
	s := newSite(t)
	s.seed()
	resp, body := s.as("r").getView("/views/skill/git-workflow")
	wantStatus(t, resp, body, 200)
	var v struct {
		Name        string
		MentionsIn  []string `json:"mentions_in"`
		MentionsOut []string `json:"mentions_out"`
		Versions    []struct{ Version int }
		History     []struct{ Action string }
	}
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		t.Fatal(err, body)
	}
	if v.Name != "git-workflow" || len(v.MentionsIn) != 2 || len(v.MentionsOut) != 0 || len(v.Versions) != 1 || v.Versions[0].Version != 1 {
		t.Errorf("git-workflow view = %s", body)
	}
	resp, body = s.as("w").getView("/views/skill/code-review")
	wantStatus(t, resp, body, 200)
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		t.Fatal(err, body)
	}
	if len(v.MentionsOut) != 1 || v.MentionsOut[0] != "git-workflow" || len(v.History) == 0 {
		t.Errorf("code-review view = %s", body)
	}
	resp, body = s.as("r").getView("/views/skill/draft-only")
	wantStatus(t, resp, body, 404)
}

func TestHomeView(t *testing.T) {
	s := newSite(t)
	s.seed()
	type home struct {
		Groups []struct {
			Category struct{ Name string }
			Skills   []struct{ Name string }
		}
		Latest  []struct{ Name string }
		Found   []struct{ Name string }
		Deleted *int
	}
	read := func(who, query string) home {
		resp, body := s.as(who).getView("/views/home" + query)
		wantStatus(t, resp, body, 200)
		var h home
		if err := json.Unmarshal([]byte(body), &h); err != nil {
			t.Fatal(err, body)
		}
		return h
	}
	h := read("r", "")
	if len(h.Groups) != 2 || h.Groups[0].Category.Name != "git" || len(h.Groups[0].Skills) != 3 || len(h.Latest) != 4 || h.Deleted != nil {
		t.Errorf("reader home = %+v", h)
	}
	for _, g := range h.Groups {
		for _, sk := range g.Skills {
			if sk.Name == "draft-only" {
				t.Errorf("reader sees the draft")
			}
		}
	}
	if h = read("w", ""); len(h.Groups[1].Skills) != 2 || len(h.Latest) != 4 {
		t.Errorf("writer home = %+v", h)
	}
	if h = read("w", "?q=review"); len(h.Found) != 1 || h.Found[0].Name != "code-review" || len(h.Groups) != 0 {
		t.Errorf("search = %+v", h)
	}
	if h = read("adm", ""); h.Deleted == nil || *h.Deleted != 0 {
		t.Errorf("admin deleted = %v", h.Deleted)
	}
}
