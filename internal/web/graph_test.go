package web_test

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/szymonrychu/any-skills/internal/skills"
)

type graphService struct {
	fakeService
	hist skills.HistoryFilter
}

func (g *graphService) Graph(_ context.Context, _ skills.Principal, spec string) (skills.Graph, error) {
	if spec != "alpha" {
		return skills.Graph{}, skills.ErrNotFound
	}
	s, a, b, x := skills.Ref{Type: skills.NodeSpec, ID: 5}, skills.Ref{Type: skills.NodeTask, ID: 1}, skills.Ref{Type: skills.NodeTask, ID: 2}, skills.Ref{Type: skills.NodeSpec, ID: 9}
	return skills.Graph{
		Spec: "alpha",
		Nodes: []skills.Node{
			{Ref: s, Title: "Alpha", Status: "in_progress", Done: 1, Total: 1},
			{Ref: a, Title: "build <it>", Status: "done", Done: 1, Total: 1},
			{Ref: b, Title: "ship", Status: "todo", Blocked: true, Done: 0, Total: 0},
			{Ref: x, Title: "other", Status: "review", External: true},
		},
		Edges:   []skills.Edge{{From: b, Relation: skills.RelPartOf, To: a}, {From: b, Relation: skills.RelDependsOn, To: x}},
		Mermaid: "flowchart TD\n  T1 --> T2\n",
	}, nil
}

func (g *graphService) History(_ context.Context, _ skills.Principal, f skills.HistoryFilter) ([]skills.Event, error) {
	g.hist = f
	return []skills.Event{{
		Seq: 7, Spec: "alpha", Entity: skills.Ref{Type: skills.NodeTask, ID: 1}, Kind: skills.EvTaskStatus, Actor: "ann",
		At: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC), Detail: map[string]string{"to": "done"},
	}}, nil
}

func TestGraphDataJSONShape(t *testing.T) {
	resp, body := get(t, start(t, &graphService{}, local())+"/specs/alpha/graph/data")
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("status %d type %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	var g struct {
		Nodes []struct {
			ID, Class, URL string
			Parent         bool
			BlockedBy      []string `json:"blocked_by"`
		}
		Edges []struct {
			Source, Target, Label string
			Open                  bool
		}
	}
	if err := json.Unmarshal([]byte(body), &g); err != nil {
		t.Fatal(err)
	}
	urls := map[string]string{}
	for _, n := range g.Nodes {
		urls[n.ID] = n.URL
	}
	if want := map[string]string{"S-5": "/specs/alpha", "T-1": "/tasks/1", "T-2": "/tasks/2", "S-9": "/specs/S-9"}; !maps.Equal(urls, want) {
		t.Errorf("urls %v, want %v", urls, want)
	}
	if n := g.Nodes[1]; n.Class != "done" || !n.Parent {
		t.Errorf("parent node %+v", n)
	}
	if n := g.Nodes[2]; n.Class != "todo blocked" || !slices.Equal(n.BlockedBy, []string{"S-9"}) {
		t.Errorf("blocked node %+v", n)
	}
	if n := g.Nodes[3]; n.Class != "review external" {
		t.Errorf("external node %+v", n)
	}
	type edge struct {
		Source, Target, Label string
		Open                  bool
	}
	var edges []edge
	for _, e := range g.Edges {
		edges = append(edges, edge(e))
	}
	want := []edge{{"T-2", "T-1", "part_of", false}, {"T-2", "S-9", "depends_on", true}, {"S-5", "T-1", "contains", false}}
	if !slices.Equal(edges, want) {
		t.Errorf("edges %+v, want %+v", edges, want)
	}
	if resp, _ := get(t, start(t, &graphService{}, local())+"/specs/nope/graph/data"); resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown spec = %d, want 404", resp.StatusCode)
	}
}

func TestGraphPageListsNodesAndMermaid(t *testing.T) {
	_, body := get(t, start(t, &graphService{}, local())+"/specs/alpha/graph")
	wantAll(t, body, `data-src="/specs/alpha/graph/data"`, "build &lt;it&gt;", `<span class="badge blocked">blocked</span>`, "1/1",
		`<a href="/specs/S-9">S-9</a>`, "(other spec)", "<summary>Mermaid source</summary>", "flowchart TD\n  T1 --&gt; T2")
}

func TestHistoryPageFilters(t *testing.T) {
	g := &graphService{}
	base := start(t, g, local())
	_, body := get(t, base+"/history?spec=alpha&task=1&after=5")
	if g.hist.Spec != "alpha" || g.hist.Task != 1 || g.hist.After != 5 {
		t.Errorf("filter %+v", g.hist)
	}
	wantAll(t, body, "<td>7</td>", "ann", "task_status", "T-1", "to=done", "2026-12-01 10:00:00", "first page")
	if resp, _ := get(t, base+"/history?after=x"); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("bad after = %d, want 400", resp.StatusCode)
	}
}
