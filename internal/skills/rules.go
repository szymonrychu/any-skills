package skills

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// MaxBody is the largest document or task body in bytes.
const MaxBody = 1 << 20

var nameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,79}$`)

func conflict(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrConflict, fmt.Sprintf(format, a...))
}

var specStatuses = []SpecStatus{SpecDraft, SpecReview, SpecApproved, SpecInProgress, SpecDone, SpecArchived}
var taskStatuses = []TaskStatus{TaskTodo, TaskInProgress, TaskReview, TaskDone, TaskDropped}

var specManual = map[SpecStatus][]SpecStatus{
	SpecDraft:      {SpecReview, SpecArchived},
	SpecReview:     {SpecDraft, SpecArchived},
	SpecApproved:   {SpecInProgress, SpecArchived},
	SpecInProgress: {SpecDone, SpecArchived},
	SpecDone:       {SpecInProgress, SpecArchived},
}

var taskAllowed = map[TaskStatus][]TaskStatus{
	TaskTodo:       {TaskInProgress, TaskDropped},
	TaskInProgress: {TaskReview, TaskTodo, TaskDropped},
	TaskReview:     {TaskDone, TaskInProgress},
	TaskDone:       {TaskTodo},
	TaskDropped:    {TaskTodo},
}

// SpecTransition returns nil when a manual UpdateSpec may move from to to.
func SpecTransition(from, to SpecStatus) error {
	if !slices.Contains(specStatuses, from) || !slices.Contains(specStatuses, to) {
		return invalid("unknown spec status %q or %q", from, to)
	}
	if from == SpecReview && to == SpecApproved {
		return conflict("review to approved is never manual, use approve")
	}
	if slices.Contains(specManual[from], to) {
		return nil
	}
	return conflict("spec cannot go from %s to %s; allowed from %s: %s", from, to, from, joinStatuses(specManual[from]))
}

// TaskTransition returns nil when a task may move from to to.
func TaskTransition(from, to TaskStatus) error {
	if !slices.Contains(taskStatuses, from) || !slices.Contains(taskStatuses, to) {
		return invalid("unknown task status %q or %q", from, to)
	}
	if slices.Contains(taskAllowed[from], to) {
		return nil
	}
	return conflict("task cannot go from %s to %s; allowed from %s: %s", from, to, from, joinStatuses(taskAllowed[from]))
}

// joinStatuses lists the next statuses of a transition table row.
func joinStatuses[S ~string](next []S) string {
	if len(next) == 0 {
		return "none"
	}
	out := make([]string, len(next))
	for i, n := range next {
		out[i] = string(n)
	}
	return strings.Join(out, ", ")
}

// ValidName checks a spec name.
func ValidName(name string) error {
	if !nameRE.MatchString(name) {
		return invalid("name %q must match %s", name, nameRE)
	}
	return nil
}

func runesBetween(field, s string, lo, hi int) error {
	if n := utf8.RuneCountInString(s); n < lo || n > hi {
		return invalid("%s must be %d..%d characters", field, lo, hi)
	}
	return nil
}

// Validate checks the input.
func (in SpecInput) Validate() error {
	if err := ValidName(in.Name); err != nil {
		return err
	}
	if err := runesBetween("title", in.Title, 1, 200); err != nil {
		return err
	}
	if err := validLabels(in.Labels); err != nil {
		return err
	}
	return validExternalRef(in.ExternalRef)
}

// validLabels allows at most 20 labels of 1 to 50 characters.
func validLabels(labels []string) error {
	if len(labels) > 20 {
		return invalid("at most 20 labels")
	}
	for _, l := range labels {
		if err := runesBetween("label", l, 1, 50); err != nil {
			return err
		}
	}
	return nil
}

// validExternalRef allows an empty ref or one line of at most 500 characters.
func validExternalRef(ref string) error {
	if ref == "" {
		return nil
	}
	if strings.ContainsAny(ref, "\r\n") {
		return invalid("external_ref must be one line")
	}
	return runesBetween("external_ref", ref, 1, 500)
}

func validList(field string, items []string) error {
	if len(items) > 50 {
		return invalid("%s has at most 50 items", field)
	}
	for _, s := range items {
		if err := runesBetween(field+" item", s, 1, 500); err != nil {
			return err
		}
	}
	return nil
}

// Validate checks the key and that exactly one source is given.
func (in OutlineImport) Validate() error {
	if err := in.CardKey.Validate(); err != nil {
		return err
	}
	if len(in.Markdown) > MaxBody {
		return invalid("markdown exceeds %d bytes", MaxBody)
	}
	if in.FromDocument == (strings.TrimSpace(in.Markdown) != "") {
		return invalid("give markdown or from_document, not both or neither")
	}
	if in.SplitLevel < 0 || in.SplitLevel > 6 {
		return invalid("split_level must be 0 to 6")
	}
	return nil
}

// MaxCardTreeNodes is the most nodes one tree add may carry.
const MaxCardTreeNodes = 500

// Validate checks the kind and the topic (research only, at most 200 characters).
func (k CardKey) Validate() error {
	if err := ValidDocKind(k.Kind); err != nil {
		return err
	}
	if k.Topic == "" {
		return nil
	}
	if k.Kind != DocResearch {
		return invalid("topic is only for research documents")
	}
	return runesBetween("topic", k.Topic, 1, 200)
}

// validTitle also refuses line breaks: a title becomes a heading when compiled.
func validTitle(title string) error {
	if strings.ContainsAny(title, "\r\n") {
		return invalid("title must be one line")
	}
	return runesBetween("title", title, 1, 200)
}

func validBody(body string) error {
	if len(body) > MaxBody {
		return invalid("body exceeds %d bytes", MaxBody)
	}
	return nil
}

func validCard(title, body string) error {
	if err := validTitle(title); err != nil {
		return err
	}
	return validBody(body)
}

// Validate checks the input.
func (in CardInput) Validate() error {
	if err := (CardKey{in.Kind, in.Topic}).Validate(); err != nil {
		return err
	}
	if in.Parent < 0 || in.Position < 0 {
		return invalid("parent and position must not be negative")
	}
	return validCard(in.Title, in.Body)
}

// Validate checks the patch.
func (p CardPatch) Validate() error {
	if p.Title == nil && p.Body == nil {
		return invalid("nothing to change")
	}
	if p.Title != nil {
		if err := validTitle(*p.Title); err != nil {
			return err
		}
	}
	if p.Body != nil {
		return validBody(*p.Body)
	}
	return nil
}

// ValidateCardTree checks a nested add: at least one node, at most
// MaxCardTreeNodes in all, every node valid.
func ValidateCardTree(nodes []CardNode) error {
	if len(nodes) == 0 {
		return invalid("tree has no nodes")
	}
	count := 0
	var walk func([]CardNode) error
	walk = func(ns []CardNode) error {
		for _, n := range ns {
			if count++; count > MaxCardTreeNodes {
				return invalid("tree has more than %d nodes", MaxCardTreeNodes)
			}
			if err := validCard(n.Title, n.Body); err != nil {
				return err
			}
			if err := walk(n.Children); err != nil {
				return err
			}
		}
		return nil
	}
	return walk(nodes)
}

// Validate checks the input.
func (in DocInput) Validate() error {
	if err := (CardKey{in.Kind, in.Topic}).Validate(); err != nil {
		return err
	}
	if len(in.Body) > MaxBody {
		return invalid("body exceeds %d bytes", MaxBody)
	}
	if in.SplitLevel < 0 || in.SplitLevel > 6 {
		return invalid("split_level must be 0 to 6")
	}
	if utf8.RuneCountInString(in.Note) > 500 {
		return invalid("note exceeds 500 characters")
	}
	if in.Kind != DocImplPlan {
		if in.ImplPlan != nil {
			return invalid("impl_plan is only for impl_plan documents")
		}
		return nil
	}
	ip := in.ImplPlan
	if ip == nil {
		return invalid("impl_plan is required for impl_plan documents")
	}
	if err := runesBetween("goal", ip.Goal, 1, 500); err != nil {
		return err
	}
	if utf8.RuneCountInString(ip.Architecture) > 4000 {
		return invalid("architecture exceeds 4000 characters")
	}
	if utf8.RuneCountInString(ip.TechStack) > 500 {
		return invalid("tech_stack exceeds 500 characters")
	}
	if err := validList("constraints", ip.Constraints); err != nil {
		return err
	}
	return validList("review_focus", ip.ReviewFocus)
}

// Validate checks the input.
func (in TaskInput) Validate() error {
	if err := runesBetween("title", in.Title, 1, 200); err != nil {
		return err
	}
	if len(in.Body) > MaxBody {
		return invalid("body exceeds %d bytes", MaxBody)
	}
	if in.Kind != "" && in.Kind != KindTask && in.Kind != KindBlocker {
		return invalid("unknown task kind %q", in.Kind)
	}
	if in.PartOf < 0 {
		return invalid("part_of must not be negative")
	}
	if in.Status != "" && !slices.Contains(taskStatuses, in.Status) {
		return invalid("unknown task status %q", in.Status)
	}
	if err := validLabels(in.Labels); err != nil {
		return err
	}
	return validExternalRef(in.ExternalRef)
}

// MaxTaskTreeNodes is the most tasks one tree create may carry.
const MaxTaskTreeNodes = 200

// ValidateTaskTree checks every node, the node count and that keys are unique.
func ValidateTaskTree(nodes []TaskNode) error {
	if len(nodes) == 0 {
		return invalid("nodes is empty")
	}
	keys := map[string]bool{}
	count := 0
	var walk func([]TaskNode) error
	walk = func(ns []TaskNode) error {
		for _, n := range ns {
			if count++; count > MaxTaskTreeNodes {
				return invalid("a task tree takes at most %d nodes", MaxTaskTreeNodes)
			}
			if err := (TaskInput{Title: n.Title, Body: n.Body, Kind: n.Kind, Labels: n.Labels, ExternalRef: n.ExternalRef, Status: n.Status}).Validate(); err != nil {
				return err
			}
			if n.Key != "" {
				if keys[n.Key] {
					return invalid("key %q is used twice", n.Key)
				}
				keys[n.Key] = true
			}
			if err := walk(n.Children); err != nil {
				return err
			}
		}
		return nil
	}
	return walk(nodes)
}

// Validate checks the edge.
func (e Edge) Validate() error {
	if e.Relation != RelPartOf && e.Relation != RelDependsOn {
		return invalid("unknown relation %q", e.Relation)
	}
	for _, r := range []Ref{e.From, e.To} {
		if (r.Type != NodeSpec && r.Type != NodeTask) || r.ID <= 0 {
			return invalid("bad node reference %v", r)
		}
	}
	if e.From == e.To {
		return invalid("self edge on %s", e.From)
	}
	if e.Relation == RelPartOf && (e.From.Type != NodeTask || e.To.Type != NodeTask) {
		return invalid("part_of links a task to a task")
	}
	return nil
}
