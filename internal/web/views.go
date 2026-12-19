package web

import (
	"log/slog"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/szymonrychu/any-skills/internal/skills"
)

type viewFunc func(*handler, skills.Principal, http.ResponseWriter, *http.Request) error

func NewViews(o Options, fail func(http.ResponseWriter, *http.Request, error)) http.Handler {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	h := &handler{o: o}
	mux := http.NewServeMux()
	view := func(pattern string, f viewFunc) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			p, err := o.Auth(r)
			if err == nil {
				err = f(h, p, w, r)
			}
			if err != nil {
				fail(w, r, err)
			}
		})
	}
	view("GET /views/graph", (*handler).viewGraph)
	view("GET /views/home", (*handler).viewHome)
	view("GET /views/skill/{name}", (*handler).viewSkill)
	view("GET /views/graph-style", (*handler).viewGraphStyle)
	view("/", func(*handler, skills.Principal, http.ResponseWriter, *http.Request) error {
		return skills.NotFound("view")
	})
	return mux
}

var categoryRoles = []string{"primary", "secondary", "tertiary", "error", "primary-container", "secondary-container", "tertiary-container", "error-container"}

const slotOther = "cat-other"

func categorySlots(nodes []skills.GraphNode) map[string]string {
	counts := map[string]int{}
	for _, n := range nodes {
		counts[n.Category]++
	}
	order := make([]string, 0, len(counts))
	for c := range counts {
		order = append(order, c)
	}
	sort.Slice(order, func(i, j int) bool {
		if counts[order[i]] != counts[order[j]] {
			return counts[order[i]] > counts[order[j]]
		}
		return order[i] < order[j]
	})
	out := map[string]string{}
	for i, c := range order {
		out[c] = slotOther
		if i < len(categoryRoles) {
			out[c] = "cat-" + strconv.Itoa(i)
		}
	}
	return out
}

func (h *handler) viewGraph(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	drafts, _ := strconv.ParseBool(r.URL.Query().Get("drafts"))
	out, err := h.buildGraph(r.Context(), p, drafts, true)
	if err != nil {
		return err
	}
	return writeJSON(w, out)
}

type viewVersion struct {
	Version  int       `json:"version"`
	Note     string    `json:"note"`
	By       string    `json:"by"`
	At       time.Time `json:"at"`
	Override bool      `json:"override"`
}

type viewEvent struct {
	Seq    int64     `json:"seq"`
	Action string    `json:"action"`
	What   string    `json:"what"`
	By     string    `json:"by"`
	At     time.Time `json:"at"`
	Detail string    `json:"detail"`
}

func (h *handler) viewSkill(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	ctx, name := r.Context(), r.PathValue("name")
	c, err := h.capsOf(ctx, p)
	if err != nil {
		return err
	}
	d, doc, err := h.loadSkill(ctx, p, c, name)
	if err != nil {
		return err
	}
	sum := doc.SkillSummary
	if c.Write {
		sum = d.SkillSummary
	}
	g, err := h.buildGraph(ctx, p, c.Write, true)
	if err != nil {
		return err
	}
	out := struct {
		Name        string        `json:"name"`
		Category    string        `json:"category"`
		Description string        `json:"description"`
		Trigger     string        `json:"trigger"`
		Version     int           `json:"version"`
		Changed     bool          `json:"changed"`
		MentionsOut []string      `json:"mentions_out"`
		MentionsIn  []string      `json:"mentions_in"`
		Versions    []viewVersion `json:"versions"`
		History     []viewEvent   `json:"history"`
	}{Name: sum.Name, Category: sum.Category, Description: sum.Description, Trigger: sum.Trigger, Version: sum.Version,
		Changed: c.Write && sum.Changed, MentionsOut: []string{}, MentionsIn: []string{}, Versions: []viewVersion{}, History: []viewEvent{}}
	for _, e := range g.Edges {
		if e.Source == name {
			out.MentionsOut = append(out.MentionsOut, e.Target)
		}
		if e.Target == name {
			out.MentionsIn = append(out.MentionsIn, e.Source)
		}
	}
	slices.Sort(out.MentionsOut)
	slices.Sort(out.MentionsIn)
	vs, err := h.o.Service.Versions(ctx, p, name)
	if err != nil {
		return err
	}
	for _, v := range vs {
		out.Versions = append(out.Versions, viewVersion{Version: v.Version, Note: v.Note, By: v.By, At: v.At, Override: v.Override})
	}
	evs, _, err := h.events(ctx, p, c, name, historyPage, 0)
	if err != nil {
		return err
	}
	for _, e := range evs {
		out.History = append(out.History, viewEvent{Seq: e.Seq, Action: e.Action, What: e.What, By: e.By, At: e.At, Detail: e.Detail})
	}
	return writeJSON(w, out)
}

func (h *handler) viewGraphStyle(_ skills.Principal, w http.ResponseWriter, _ *http.Request) error {
	type slot struct {
		Fill   string `json:"fill"`
		Border string `json:"border"`
	}
	slots := map[string]slot{slotOther: {"outline", "surface"}}
	for i, role := range categoryRoles {
		slots["cat-"+strconv.Itoa(i)] = slot{role, "surface"}
	}
	type rule struct {
		Selector string         `json:"selector"`
		Style    map[string]any `json:"style"`
	}
	return writeJSON(w, map[string]any{
		"layout": map[string]any{
			"name": "fcose", "quality": "default", "randomize": true, "animate": true, "animationDuration": 400,
			"nodeDimensionsIncludeLabels": false, "packComponents": true, "tile": true,
			"tilingPaddingVertical": 14, "tilingPaddingHorizontal": 14, "nodeRepulsion": 20000, "idealEdgeLength": 90,
			"edgeElasticity": 0.4, "gravity": 0.3, "gravityRange": 3.2, "nodeSeparation": 80, "numIter": 2500, "padding": 24,
		},
		"slots": slots,
		"selectors": []rule{
			{"node", map[string]any{"width": "mapData(links, 0, 20, 10, 36)", "height": "mapData(links, 0, 20, 10, 36)", "color": "on-surface", "text-outline-color": "surface"}},
			{"node[!published]", map[string]any{"border-style": "dashed", "border-width": 2, "border-color": "on-surface"}},
			{"edge", map[string]any{"width": 1, "line-color": "outline-variant", "target-arrow-color": "outline-variant", "target-arrow-shape": "triangle", "opacity": 0.55}},
			{"edge.hl", map[string]any{"width": 2, "line-color": "primary", "target-arrow-color": "primary", "opacity": 1}},
		},
	})
}

type viewRow struct {
	skills.SkillSummary
	Line string `json:"line"`
}

func viewRows(rows []row) []viewRow {
	out := make([]viewRow, len(rows))
	for i, r := range rows {
		out[i] = viewRow{r.SkillSummary, r.Line}
	}
	return out
}

func (h *handler) viewHome(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	c, err := h.capsOf(ctx, p)
	if err != nil {
		return err
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	only := r.URL.Query().Get("category")
	parts, err := h.homeOf(ctx, p, c, q, only)
	if err != nil {
		return err
	}
	if parts.searchErr != nil {
		return parts.searchErr
	}
	type viewGroup struct {
		Category skills.Category `json:"category"`
		Skills   []viewRow       `json:"skills"`
	}
	out := struct {
		Groups  []viewGroup           `json:"groups"`
		Found   []viewRow             `json:"found"`
		Latest  []skills.SkillSummary `json:"latest"`
		Deleted *int                  `json:"deleted,omitempty"`
	}{Groups: []viewGroup{}, Found: viewRows(parts.Found), Latest: parts.Latest}
	for _, g := range parts.Groups {
		out.Groups = append(out.Groups, viewGroup{g.Category, viewRows(g.Skills)})
	}
	if out.Latest == nil {
		out.Latest = []skills.SkillSummary{}
	}
	if c.Admin {
		out.Deleted = &parts.Deleted
	}
	return writeJSON(w, out)
}
