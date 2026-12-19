package web

import (
	"log/slog"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"time"

	"github.com/szymonrychu/any-skills/internal/skills"
)

type viewFunc func(*handler, skills.Principal, http.ResponseWriter, *http.Request) error

// NewViews builds the handler of the views listener: JSON data of the pages for
// the agents UI. It authenticates with o.Auth like every page, before routing,
// and reports every error through fail, which the API passes as its own error writer.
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
	view("GET /views/skill/{name}", (*handler).viewSkill)
	view("GET /views/graph-style", (*handler).viewGraphStyle)
	view("/", func(*handler, skills.Principal, http.ResponseWriter, *http.Request) error {
		return skills.NotFound("view")
	})
	return mux
}

var categoryRoles = []string{"primary", "secondary", "tertiary", "error", "primary-container", "secondary-container", "tertiary-container", "error-container"}

const slotOther = "cat-other"

// categorySlots gives each category a colour slot, the most skills first and
// then by name; the categories past the last role share slotOther.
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

// viewGraph is /graph/data with a colour slot per node; drafts=true needs a writer.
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

// viewSkill is the skill page as data: the record, the versions, the history
// and the mentions in and out, as the caller's role reads them.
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

// viewGraphStyle is how the graph is drawn: the colour of each slot as a
// Material 3 colour role name the client resolves against its theme, the
// mention arrows and the fcose layout options.
func (h *handler) viewGraphStyle(_ skills.Principal, w http.ResponseWriter, _ *http.Request) error {
	type slot struct {
		Name string `json:"name"`
		Role string `json:"role"`
	}
	slots := []slot{}
	for i, role := range categoryRoles {
		slots = append(slots, slot{"cat-" + strconv.Itoa(i), role})
	}
	slots = append(slots, slot{slotOther, "outline"})
	return writeJSON(w, map[string]any{
		"slots": slots,
		"node": map[string]any{
			"size": map[string]any{"min": 10, "max": 36, "by": "links"}, "border_role": "surface",
			"draft":      map[string]any{"border_style": "dashed", "border_width": 2, "border_role": "on-surface"},
			"label_role": "on-surface",
		},
		"edge": map[string]any{"role": "outline-variant", "arrow": "triangle", "width": 1, "opacity": 0.55, "highlight_role": "primary"},
		"layout": map[string]any{"name": "fcose", "options": map[string]any{
			"quality": "default", "randomize": true, "animate": true, "animationDuration": 400, "nodeDimensionsIncludeLabels": false,
			"packComponents": true, "tile": true, "tilingPaddingVertical": 14, "tilingPaddingHorizontal": 14,
			"nodeRepulsion": 20000, "idealEdgeLength": 90, "edgeElasticity": 0.4, "gravity": 0.3, "gravityRange": 3.2,
			"nodeSeparation": 80, "numIter": 2500, "padding": 24,
		}},
	})
}
