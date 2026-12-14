package web

import (
	"html/template"
	"net/http"
	"strconv"
	"time"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// registerDecisions adds answering a decision from a page.
func registerDecisions(page pageRegistrar) {
	page("POST /specs/{spec}/decisions/{id}", (*handler).decisionAnswer)
}

// optionView is one option of a decision block.
type optionView struct {
	Index               int
	Text                string
	Recommended, Chosen bool
}

// decisionView is a decision as a page shows it.
type decisionView struct {
	ID         int64
	Spec       string
	Task       *skills.Ref
	Question   string
	Choices    []optionView
	Open       bool
	Withdrawn  bool
	ReplacedBy int64
	Replaces   []int64
	ChosenText string
	Note       string
	DecidedBy  string
	DecidedAt  *time.Time
}

func newDecisionView(d skills.Decision) *decisionView {
	v := &decisionView{ID: d.ID, Spec: d.Spec, Task: d.Task, Question: d.Question, Open: d.Open(), Withdrawn: d.Withdrawn, ReplacedBy: d.ReplacedBy,
		Note: d.Note, DecidedBy: d.DecidedBy, DecidedAt: d.DecidedAt}
	for i, o := range d.Options {
		v.Choices = append(v.Choices, optionView{Index: i, Text: o, Recommended: i == d.Recommended, Chosen: i == d.Chosen})
		if i == d.Chosen {
			v.ChosenText = o
		}
	}
	return v
}

// bodyPart is a stretch of rendered markdown or one decision block.
type bodyPart struct {
	HTML     template.HTML
	Decision *decisionView
}

// bodyParts renders body, replacing each marker of a decision in byID with its
// block. A marker of any other decision stays as the text it is.
func bodyParts(body string, byID map[int64]skills.Decision) []bodyPart {
	var out []bodyPart
	text := ""
	flush := func() {
		if text != "" {
			out = append(out, bodyPart{HTML: renderMarkdown(text)})
			text = ""
		}
	}
	for _, part := range skills.SplitDecisions(body) {
		d, replaces, ok := skills.ResolveDecision(byID, part.Decision)
		switch {
		case part.Decision == 0:
			text += part.Text
		case ok:
			flush()
			v := newDecisionView(d)
			v.Replaces = replaces
			out = append(out, bodyPart{Decision: v})
		default:
			text += skills.DecisionMarker(part.Decision) + "\n"
		}
	}
	flush()
	return out
}

// decisionsByID lists the decisions of a spec (its tasks' too) by id.
func (h *handler) decisionsByID(r *http.Request, p skills.Principal, spec string) (map[int64]skills.Decision, error) {
	ds, err := h.o.Service.ListDecisions(r.Context(), p, skills.DecisionFilter{Spec: spec})
	if err != nil {
		return nil, err
	}
	m := make(map[int64]skills.Decision, len(ds))
	for _, d := range ds {
		m[d.ID] = d
	}
	return m, nil
}

// decisionAnswer records the chosen option of one decision of the spec in the
// path and returns to the page the form was on.
func (h *handler) decisionAnswer(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return skills.ErrNotFound
	}
	v, err := h.o.Service.GetSpec(r.Context(), p, r.PathValue("spec"))
	if err != nil {
		return err
	}
	byID, err := h.decisionsByID(r, p, v.Spec.Name)
	if err != nil {
		return err
	}
	if _, ok := byID[id]; !ok {
		return skills.NotFound("decision %d in spec %s", id, v.Spec.Name)
	}
	chosen, err := strconv.Atoi(r.PostFormValue("chosen"))
	if err != nil {
		return badInput("choose one of the options")
	}
	if _, err := h.o.Service.Decide(r.Context(), p, id, skills.DecideInput{Chosen: &chosen, Note: r.PostFormValue("note")}); err != nil {
		return err
	}
	http.Redirect(w, r, back(r, specURL(v.Spec.Name)+"/approvals")+"#decision-"+strconv.FormatInt(id, 10), http.StatusSeeOther)
	return nil
}
