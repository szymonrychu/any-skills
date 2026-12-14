package web

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// registerGraph adds the deliverable graph and the history timeline.
func registerGraph(page pageRegistrar) {
	page("GET /specs/{spec}/graph", (*handler).graphPage)
	page("GET /specs/{spec}/graph/data", (*handler).graphData)
	page("GET /history", (*handler).historyPage)
}

func (h *handler) graphPage(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	spec := r.PathValue("spec")
	g, err := h.o.Service.Graph(r.Context(), p, spec)
	if err != nil {
		return err
	}
	type row struct {
		skills.Node
		URL string
	}
	rows := make([]row, 0, len(g.Nodes))
	for _, n := range g.Nodes {
		rows = append(rows, row{Node: n, URL: nodeURL(g, n)})
	}
	h.render(w, r, http.StatusOK, "graph.html", map[string]any{
		"Title": spec + " graph", "Subject": p.Subject, "Spec": spec, "Graph": g, "Rows": rows,
	})
	return nil
}

type graphNode struct {
	ID        string   `json:"id"`
	Label     string   `json:"label"`
	Title     string   `json:"title"`
	Status    string   `json:"status"`
	Class     string   `json:"class"` // the status; "blocked", "blocker" and "external" are added
	Kind      string   `json:"kind,omitempty"`
	Done      int      `json:"done"`
	Total     int      `json:"total"`
	Parent    bool     `json:"parent,omitempty"` // has part_of children (or is the spec)
	External  bool     `json:"external,omitempty"`
	BlockedBy []string `json:"blocked_by,omitempty"`
	URL       string   `json:"url"`
}

type graphEdge struct {
	ID     string `json:"id"`
	Source string `json:"source"`
	Target string `json:"target"`
	Label  string `json:"label"`
	Open   bool   `json:"open,omitempty"` // depends_on whose target is not done yet
}

// nodeURL links a task to its page and a spec to its page (by S-<id> when it
// is another spec's node).
func nodeURL(g skills.Graph, n skills.Node) string {
	if n.Ref.Type == skills.NodeTask {
		return taskURL(skills.TaskID(n.Ref.ID))
	}
	if !n.External {
		return specURL(g.Spec)
	}
	return specURL(n.Ref.String())
}

// graphData is the JSON cytoscape draws: one node per graph node with its
// status, rollup and open blockers, one edge per relation plus the derived
// spec-to-task containment edges.
func (h *handler) graphData(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	g, err := h.o.Service.Graph(r.Context(), p, r.PathValue("spec"))
	if err != nil {
		return err
	}
	status := map[skills.Ref]string{}
	parent := map[skills.Ref]bool{}
	for _, n := range g.Nodes {
		status[n.Ref] = n.Status
	}
	for _, e := range g.Edges {
		if e.Relation == skills.RelPartOf {
			parent[e.To] = true
		}
	}
	blockedBy := skills.BlockedBy(g.Edges, status)
	out := struct {
		Nodes []graphNode `json:"nodes"`
		Edges []graphEdge `json:"edges"`
	}{Nodes: []graphNode{}, Edges: []graphEdge{}}
	for _, n := range g.Nodes {
		gn := graphNode{
			ID: n.Ref.String(), Label: n.Ref.String() + " " + n.Title, Title: n.Title, Status: n.Status, Class: n.Status,
			Kind: string(n.Kind), External: n.External, Done: n.Done, Total: n.Total, URL: nodeURL(g, n),
			Parent: parent[n.Ref] || (n.Ref.Type == skills.NodeSpec && !n.External),
		}
		for _, b := range blockedBy[n.Ref] {
			gn.BlockedBy = append(gn.BlockedBy, b.String())
		}
		if n.Blocked {
			gn.Class += " blocked"
		}
		if n.Kind == skills.KindBlocker {
			gn.Class += " blocker"
		}
		if n.External {
			gn.Class += " external"
		}
		out.Nodes = append(out.Nodes, gn)
	}
	for _, e := range append(g.Edges, skills.Contains(g)...) {
		out.Edges = append(out.Edges, graphEdge{
			ID: e.From.String() + ">" + string(e.Relation) + ">" + e.To.String(), Source: e.From.String(), Target: e.To.String(), Label: string(e.Relation),
			Open: e.Relation == skills.RelDependsOn && !skills.Satisfied(e.To.Type, status[e.To]),
		})
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(out)
}

func (h *handler) historyPage(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	f := skills.HistoryFilter{Spec: q.Get("spec"), Limit: 50}
	if v := q.Get("task"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			return skills.ErrInvalid
		}
		f.Task = skills.TaskID(n)
	}
	if v := q.Get("after"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			return skills.ErrInvalid
		}
		f.After = n
	}
	evs, err := h.o.Service.History(r.Context(), p, f)
	if err != nil {
		return err
	}
	var next int64 // the "newer" link continues after the last event shown
	if len(evs) == f.Limit {
		next = evs[len(evs)-1].Seq
	}
	h.render(w, r, http.StatusOK, "history.html", map[string]any{
		"Title": "History", "Subject": p.Subject, "Events": evs, "Filter": f, "Next": next,
	})
	return nil
}
