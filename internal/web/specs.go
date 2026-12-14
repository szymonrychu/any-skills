package web

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// registerSpecs adds the spec pages.
func registerSpecs(page pageRegistrar) {
	page("GET /specs", (*handler).specList)
	page("GET /specs/{spec}", (*handler).specPage)
}

func specURL(name string) string { return "/specs/" + url.PathEscape(name) }

func docURL(spec string, kind skills.DocKind, version int) string {
	return specURL(spec) + "/docs/" + url.PathEscape(string(kind)) + "?version=" + strconv.Itoa(version)
}

var specStatuses = []skills.SpecStatus{skills.SpecDraft, skills.SpecReview, skills.SpecApproved, skills.SpecInProgress, skills.SpecDone, skills.SpecArchived}

// defaultSpecStatuses is the spec list filter with no status chosen: work
// that is new or running, plus anything blocked; done and archived are hidden.
var defaultSpecStatuses = []string{string(skills.SpecDraft), string(skills.SpecReview), string(skills.SpecApproved), string(skills.SpecInProgress), blockedStatus}

// statusOpt is one checkbox of the spec list status filter.
type statusOpt struct {
	Value string
	On    bool
}

// specStatusFilter reads the multi-select status filter from the query: the
// chosen statuses (and "blocked"), or the default when none is given. A
// submitted form (filtered=1) with nothing checked means any status, which
// the returned empty set stands for.
func specStatusFilter(q url.Values) (sel map[string]bool, isDefault bool) {
	sel = map[string]bool{}
	for _, v := range q["status"] {
		if _, ok := statusShapes[v]; ok {
			sel[v] = true
		}
	}
	if len(sel) > 0 || q.Get("filtered") != "" {
		return sel, false
	}
	for _, v := range defaultSpecStatuses {
		sel[v] = true
	}
	return sel, true
}

// matchStatus reports whether s passes the status filter sel; blocked matches
// an unfinished spec waiting on a dependency, whatever its status.
func matchStatus(sel map[string]bool, s skills.Spec) bool {
	return len(sel) == 0 || sel[string(s.Status)] || (sel[blockedStatus] && specBlocked(s))
}

func (h *handler) specList(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	sel, isDefault := specStatusFilter(q)
	f := skills.SpecFilter{Label: q.Get("label")}
	specs, err := h.o.Service.ListSpecs(r.Context(), p, f)
	if err != nil {
		return err
	}
	type row struct {
		Spec     skills.Spec
		Blocked  bool
		Progress skills.Progress
	}
	rows := make([]row, 0, len(specs))
	for _, s := range specs {
		if !matchStatus(sel, s) {
			continue
		}
		var pr skills.Progress
		if s.Progress != nil {
			pr = *s.Progress
		}
		rows = append(rows, row{s, specBlocked(s), pr})
	}
	opts := make([]statusOpt, 0, len(specStatuses)+1)
	for _, s := range specStatuses {
		opts = append(opts, statusOpt{string(s), sel[string(s)]})
	}
	opts = append(opts, statusOpt{blockedStatus, sel[blockedStatus]})
	name := "specs.html"
	if isHTMX(r) {
		name = "specrows"
	}
	h.render(w, r, http.StatusOK, name, map[string]any{
		"Title": "Specs", "Subject": p.Subject, "Specs": rows, "Hidden": len(specs) - len(rows),
		"StatusOpts": opts, "Default": isDefault, "Label": f.Label,
	})
	return nil
}

func (h *handler) specPage(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	v, err := h.o.Service.GetSpec(r.Context(), p, r.PathValue("spec"))
	if err != nil {
		return err
	}
	v.Spec.Blocked = len(v.BlockedBy) > 0
	docs := docRows(v)
	yes := true
	open, err := h.o.Service.ListDecisions(r.Context(), p, skills.DecisionFilter{Spec: v.Spec.Name, Open: &yes})
	if err != nil {
		return err
	}
	h.render(w, r, http.StatusOK, "spec.html", map[string]any{"Title": v.Spec.Name, "Subject": p.Subject, "View": v, "Docs": docs, "Steps": lifecycle(v.Spec.Status), "OpenDecisions": len(open)})
	return nil
}

// step is one status of the spec lifecycle stepper: Class is "past", "now" or empty.
type step struct {
	Status skills.SpecStatus
	Class  string
}

// lifecycle lists the main path of a spec with the current status marked; an
// archived spec is shown as its own last step.
func lifecycle(cur skills.SpecStatus) []step {
	path := []skills.SpecStatus{skills.SpecDraft, skills.SpecReview, skills.SpecApproved, skills.SpecInProgress, skills.SpecDone}
	if cur == skills.SpecArchived {
		path = append(path, skills.SpecArchived)
	}
	now := slices.Index(path, cur)
	out := make([]step, len(path))
	for i, s := range path {
		out[i].Status = s
		switch {
		case i < now:
			out[i].Class = "past"
		case i == now:
			out[i].Class = "now"
		}
	}
	return out
}
