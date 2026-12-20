package web

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/szymonrychu/any-skills/internal/skills"
)

const suggestMax = 20

// registerGraph adds the graph page, its data and the name suggestions the
// editor completes from.
func registerGraph(page pageRegistrar) {
	page("GET /graph", func(h *handler, p skills.Principal, w http.ResponseWriter, r *http.Request) error {
		c, err := h.capsOf(r.Context(), p)
		if err != nil {
			return err
		}
		data := base(p, c, "Graph", "graph")
		data["Src"] = "/graph/data"
		h.render(w, r, http.StatusOK, "graph.html", data)
		return nil
	})
	page("GET /graph/data", (*handler).graphData)
	page("GET /skills/suggest", (*handler).suggest)
}

type graphNode struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Category    string `json:"category"`
	Description string `json:"description"`
	URL         string `json:"url,omitempty"`
	Links       int    `json:"links"`
	Published   bool   `json:"published"`
	Changed     bool   `json:"changed"`
	Slot        string `json:"slot,omitempty"`
}

type graphOut struct {
	Nodes []graphNode `json:"nodes"`
	Edges []graphEdge `json:"edges"`
}

type graphEdge struct {
	ID     string `json:"id"`
	Source string `json:"source"`
	Target string `json:"target"`
}

// graphData is the graph of the caller's tenant: a writer sees every live skill
// and the mentions of the drafts, a reader the published skills and the mentions
// of their published versions. Skills without a mention are nodes too. Every
// text is data of a JSON document that the script puts on the page as text.
func (h *handler) graphData(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	c, err := h.capsOf(r.Context(), p)
	if err != nil {
		return err
	}
	out, err := h.buildGraph(r.Context(), p, c.Write, false)
	if err != nil {
		return err
	}
	return writeJSON(w, out)
}

func (h *handler) buildGraph(ctx context.Context, p skills.Principal, drafts, view bool) (graphOut, error) {
	g, err := h.o.Service.Graph(ctx, p, drafts)
	if err != nil {
		return graphOut{}, err
	}
	out := graphOut{Nodes: []graphNode{}, Edges: []graphEdge{}}
	slots := categorySlots(g.Nodes)
	for _, n := range g.Nodes {
		gn := graphNode{ID: n.Name, Label: n.Name, Category: n.Category, Description: n.Description,
			Links: n.Degree, Published: n.Published, Changed: drafts && n.Changed}
		if view {
			gn.Slot = slots[n.Category]
		} else {
			gn.URL = skillURL(n.Name)
		}
		out.Nodes = append(out.Nodes, gn)
	}
	for i, e := range g.Edges {
		out.Edges = append(out.Edges, graphEdge{ID: "e" + strconv.Itoa(i), Source: e.From, Target: e.To})
	}
	return out, nil
}

type suggestion struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// suggest lists up to 20 skills whose name contains q, for the editor's
// completion of a reference. Writers only: it lists drafts too. A q that starts
// with "tool:" lists the live tools as server/name instead.
func (h *handler) suggest(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	if tq, ok := strings.CutPrefix(q, "tool:"); ok {
		return h.suggestTools(p, w, r, tq)
	}
	list, err := h.o.Service.Skills(r.Context(), p, skills.SkillFilter{Drafts: true})
	if err != nil {
		return err
	}
	out := []suggestion{}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	for _, s := range list {
		if strings.Contains(s.Name, q) {
			if out = append(out, suggestion{s.Name, s.Description}); len(out) == suggestMax {
				break
			}
		}
	}
	return writeJSON(w, out)
}

func (h *handler) suggestTools(p skills.Principal, w http.ResponseWriter, r *http.Request, q string) error {
	list, err := h.o.Service.ToolList(r.Context(), p, "")
	if err != nil {
		return err
	}
	out := []suggestion{}
	sort.Slice(list, func(i, j int) bool { return list[i].Server+"/"+list[i].Name < list[j].Server+"/"+list[j].Name })
	for _, t := range list {
		name := t.Server + "/" + t.Name
		if t.GoneAt.IsZero() && strings.Contains(strings.ToLower(name), q) {
			if out = append(out, suggestion{name, t.Description}); len(out) == suggestMax {
				break
			}
		}
	}
	return writeJSON(w, out)
}

// writeJSON writes v as JSON; encoding/json escapes <, > and & as \u00XX.
func writeJSON(w http.ResponseWriter, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_, err = w.Write(b)
	return err
}
