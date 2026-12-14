// Package skills is the domain model and the one seam (Service) of any-skills.
// It is pure: no I/O and no dependency on configuration.
package skills

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type (
	// TenantID names one tenant.
	TenantID string
	// SpecID is the numeric id of a spec.
	SpecID int64
	// TaskID is the numeric id of a task.
	TaskID int64
)

// TenantHeader carries the tenant on HTTP requests.
const TenantHeader = "X-Any-Skills-Tenant"

// WildcardGroup in a principal file grants every group.
const WildcardGroup = "*"

// Principal is the authenticated caller.
type Principal struct {
	Subject   string   `json:"subject"`
	TenantID  TenantID `json:"tenant_id"`
	Groups    []string `json:"groups"`
	Admin     bool     `json:"admin"`
	AllGroups bool     `json:"-"` // set only by the local principal loader from "*"
}

// SubjectError is a sentinel (ErrNotFound or ErrExists) naming the entity the
// caller asked for, such as "spec S-9". The subject comes from the caller's own
// input, so frontends may show it where they hide other wrapped detail.
type SubjectError struct {
	Err     error
	Subject string
}

func (e *SubjectError) Error() string { return e.Err.Error() + ": " + e.Subject }
func (e *SubjectError) Unwrap() error { return e.Err }

// NotFound is ErrNotFound naming the missing entity.
func NotFound(format string, args ...any) error {
	return &SubjectError{Err: ErrNotFound, Subject: fmt.Sprintf(format, args...)}
}

// Exists is ErrExists naming the taken entity.
func Exists(format string, args ...any) error {
	return &SubjectError{Err: ErrExists, Subject: fmt.Sprintf(format, args...)}
}

// Sentinel errors; wrap with fmt.Errorf("%w: detail", ErrX) and test with errors.Is.
var (
	ErrNotFound        = errors.New("not found")
	ErrExists          = errors.New("already exists")
	ErrInvalid         = errors.New("invalid input")
	ErrForbidden       = errors.New("forbidden")
	ErrConflict        = errors.New("conflict") // transition not allowed now, lost guarded update, cycle, concurrent version
	ErrUnauthenticated = errors.New("unauthenticated")
	ErrNotImplemented  = errors.New("not implemented yet")
)

// Unauthenticated is an ErrUnauthenticated carrying a reason.
type Unauthenticated struct{ Reason string }

func (u *Unauthenticated) Error() string { return "unauthenticated: " + u.Reason }

// Is reports whether target is ErrUnauthenticated.
func (u *Unauthenticated) Is(target error) bool { return target == ErrUnauthenticated }

type (
	// SpecStatus is the lifecycle state of a spec.
	SpecStatus string
	// TaskStatus is the lifecycle state of a task.
	TaskStatus string
	// TaskKind distinguishes plain tasks from blockers.
	TaskKind string
	// DocKind names a document of a spec; the plan is the spec document itself.
	DocKind string
	// Verdict is an approval decision.
	Verdict string
	// Relation is an edge relation.
	Relation string
	// NodeType is the type of a graph node.
	NodeType string
)

// Spec statuses.
const (
	SpecDraft      SpecStatus = "draft"
	SpecReview     SpecStatus = "review"
	SpecApproved   SpecStatus = "approved"
	SpecInProgress SpecStatus = "in_progress"
	SpecDone       SpecStatus = "done"
	SpecArchived   SpecStatus = "archived"
)

// Task statuses.
const (
	TaskTodo       TaskStatus = "todo"
	TaskInProgress TaskStatus = "in_progress"
	TaskReview     TaskStatus = "review"
	TaskDone       TaskStatus = "done"
	TaskDropped    TaskStatus = "dropped"
)

// Task kinds.
const (
	KindTask    TaskKind = "task"
	KindBlocker TaskKind = "blocker"
)

// Document kinds.
const (
	DocPlan     DocKind = "plan"
	DocResearch DocKind = "research"
	DocImplPlan DocKind = "impl_plan"
	DocRetro    DocKind = "retro"
)

// DocKinds lists the built-in document kinds. A spec may also hold custom
// kinds: any name ValidDocKind accepts.
var DocKinds = []DocKind{DocPlan, DocResearch, DocImplPlan, DocRetro}

// customKind is the shape of a custom document kind name.
var customKind = regexp.MustCompile(CustomKindPattern)

// CustomKindPattern is customKind for schemas and forms.
const CustomKindPattern = `^[a-z][a-z0-9_-]{1,39}$`

// reservedKinds are names that rendered files already use (index.md,
// tasks.md, impl-plan.md); research-<topic>.md is kept off by the prefix.
var reservedKinds = []DocKind{"index", "tasks", "spec", "specs", "impl-plan"}

// Custom reports whether k is not one of the built-in kinds.
func (k DocKind) Custom() bool { return !slices.Contains(DocKinds, k) }

// ValidDocKind checks a built-in kind or a custom kind name: 2 to 40 lowercase
// letters, digits, '-' or '_', starting with a letter, not a reserved name.
func ValidDocKind(k DocKind) error {
	if !k.Custom() {
		return nil
	}
	if !customKind.MatchString(string(k)) || slices.Contains(reservedKinds, k) || strings.HasPrefix(string(k), "research-") {
		return invalid("document kind %q: want plan, research, impl_plan, retro or a custom name of 2 to 40 lowercase letters, digits, '-' or '_' starting with a letter (not index, tasks, spec, specs, impl-plan or research-*)", k)
	}
	return nil
}

// Verdicts.
const (
	VerdictApprove Verdict = "approve"
	VerdictReject  Verdict = "reject"
)

// Relations.
const (
	RelPartOf    Relation = "part_of"
	RelDependsOn Relation = "depends_on"
	// RelContains is derived for display (spec to top-level task), never
	// stored or accepted by AddEdge.
	RelContains Relation = "contains"
)

// Node types.
const (
	NodeSpec NodeType = "spec"
	NodeTask NodeType = "task"
)

// Spec is one specification.
type Spec struct {
	ID          SpecID     `json:"id"`
	Name        string     `json:"name"`
	Title       string     `json:"title"`
	Status      SpecStatus `json:"status"`
	Labels      []string   `json:"labels"`
	ExternalRef string     `json:"external_ref,omitempty"` // id or URL in the source system of an import
	CreatedBy   string     `json:"created_by"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	Progress    *Progress  `json:"progress,omitempty"` // leaf progress; set by ListSpecs only
	// Blocked is true while a depends_on target of the spec is unsatisfied;
	// derived, set by ListSpecs only.
	Blocked bool `json:"blocked,omitempty"`
}

// Ref returns the reference of the spec.
func (s Spec) Ref() Ref { return Ref{Type: NodeSpec, ID: int64(s.ID)} }

// SpecInput creates a spec.
type SpecInput struct {
	Name   string   `json:"name"`
	Title  string   `json:"title"`
	Labels []string `json:"labels"`
	// ExternalRef makes the create idempotent: the spec already holding it
	// is returned unchanged.
	ExternalRef string `json:"external_ref,omitempty"`
}

// SpecPatch updates a spec; nil fields are unchanged.
type SpecPatch struct {
	Title  *string     `json:"title,omitempty"`
	Labels *[]string   `json:"labels,omitempty"`
	Status *SpecStatus `json:"status,omitempty"`
}

// SpecFilter narrows ListSpecs; zero values mean any.
type SpecFilter struct {
	Status      SpecStatus `json:"status"`
	Label       string     `json:"label"`
	ExternalRef string     `json:"external_ref"`
}

// SpecView is the spec with its documents, progress and approval.
type SpecView struct {
	Spec      Spec      `json:"spec"`
	Docs      []DocMeta `json:"docs"`  // latest version per kind present
	Trees     []CardKey `json:"trees"` // card trees present, published or not
	Progress  Progress  `json:"progress"`
	BlockedBy []Ref     `json:"blocked_by"`         // unsatisfied depends_on targets of the spec
	Approval  *Approval `json:"approval,omitempty"` // latest
}

// ImplPlan is the structured header of an impl_plan document.
type ImplPlan struct {
	Goal         string   `json:"goal"`
	Architecture string   `json:"architecture"`
	TechStack    string   `json:"tech_stack"`
	Constraints  []string `json:"constraints"`
	ReviewFocus  []string `json:"review_focus"`
}

// DocMeta identifies one document version.
type DocMeta struct {
	Spec      string    `json:"spec"`
	Kind      DocKind   `json:"kind"`
	Version   int       `json:"version"`
	Topic     string    `json:"topic,omitempty"` // research only
	Note      string    `json:"note"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
}

// Document is one document version with its body.
type Document struct {
	DocMeta
	ImplPlan *ImplPlan `json:"impl_plan,omitempty"` // impl_plan only, required there
	Body     string    `json:"body"`
}

// DocInput stores a new document version.
type DocInput struct {
	Kind     DocKind   `json:"kind"`
	Topic    string    `json:"topic"`
	ImplPlan *ImplPlan `json:"impl_plan"`
	Body     string    `json:"body"`
	Note     string    `json:"note"`
	// SplitLevel is the deepest heading level that becomes a card when the
	// body is turned into the kind's card tree (1 to 6; 0 means 6).
	SplitLevel int `json:"split_level,omitempty"`
}

// OutlineImport builds a card tree from markdown, or from the latest version
// of the tree's own document (FromDocument).
type OutlineImport struct {
	CardKey
	Markdown     string `json:"markdown"`
	Title        string `json:"title"`       // root card title when the markdown has no single top heading
	SplitLevel   int    `json:"split_level"` // 1 to 6; 0 means 6
	Replace      bool   `json:"replace"`     // swap a tree that already has cards
	FromDocument bool   `json:"from_document"`
}

// CardKey names one card tree of a spec: one tree per kind, and per topic for research.
type CardKey struct {
	Kind  DocKind `json:"kind"`
	Topic string  `json:"topic,omitempty"`
}

// Card is one node of a card tree; Parent 0 is the root.
type Card struct {
	ID        int       `json:"id"`
	Spec      string    `json:"spec"`
	Kind      DocKind   `json:"kind"`
	Topic     string    `json:"topic,omitempty"`
	Parent    int       `json:"parent"`
	Position  int       `json:"position"` // 0-based among siblings
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// CardInput adds one card to a tree.
type CardInput struct {
	Kind     DocKind `json:"kind"`
	Topic    string  `json:"topic"`
	Parent   int     `json:"parent"`
	Position int     `json:"position"`
	Title    string  `json:"title"`
	Body     string  `json:"body"`
}

// CardPatch changes the non-nil fields of a card.
type CardPatch struct {
	Title *string `json:"title"`
	Body  *string `json:"body"`
}

// CardNode is one node of a subtree added in a single call.
type CardNode struct {
	Title    string     `json:"title"`
	Body     string     `json:"body"`
	Children []CardNode `json:"children"`
}

// OutlineNode is a card with its children in position order.
type OutlineNode struct {
	Card
	Children []OutlineNode `json:"children"`
}

// WalkCards visits the tree depth first with the heading level of each card:
// depth plus one, capped at h6.
func WalkCards(nodes []OutlineNode, visit func(level int, n OutlineNode)) {
	var walk func([]OutlineNode, int)
	walk = func(ns []OutlineNode, depth int) {
		for _, n := range ns {
			visit(min(depth+1, 6), n)
			walk(n.Children, depth+1)
		}
	}
	walk(nodes, 0)
}

// Approval is one approval decision on a spec.
type Approval struct {
	ID       int64           `json:"id"`
	Spec     string          `json:"spec"`
	Verdict  Verdict         `json:"verdict"`
	Note     string          `json:"note"`
	By       string          `json:"by"`
	At       time.Time       `json:"at"`
	Versions map[DocKind]int `json:"versions"` // latest version of each kind at approval time
}

// ApprovalInput records a decision.
type ApprovalInput struct {
	Verdict Verdict `json:"verdict"`
	Note    string  `json:"note"`
}

// Task is one task or blocker of a spec.
type Task struct {
	ID          TaskID     `json:"id"`
	Spec        string     `json:"spec"`
	Title       string     `json:"title"`
	Body        string     `json:"body"`
	Kind        TaskKind   `json:"kind"`
	Status      TaskStatus `json:"status"`
	Assignee    string     `json:"assignee"`
	Labels      []string   `json:"labels"`
	ExternalRef string     `json:"external_ref,omitempty"` // id or URL in the source system of an import
	Blocked     bool       `json:"blocked"`                // derived on read
	PartOf      *Ref       `json:"part_of,omitempty"`      // parent task, derived on read
	DependsOn   []Ref      `json:"depends_on,omitempty"`   // depends_on targets, derived on read
	BlockedBy   []Ref      `json:"blocked_by,omitempty"`   // targets not yet done, derived on read
	CreatedBy   string     `json:"created_by"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// Ref returns the reference of the task.
func (t Task) Ref() Ref { return Ref{Type: NodeTask, ID: int64(t.ID)} }

// TaskInput creates a task. Kind "" means task; PartOf 0 means no parent.
type TaskInput struct {
	Spec     string   `json:"spec"`
	Title    string   `json:"title"`
	Body     string   `json:"body"`
	Kind     TaskKind `json:"kind"`
	Assignee string   `json:"assignee"`
	PartOf   TaskID   `json:"part_of"`
	Labels   []string `json:"labels,omitempty"`
	// ExternalRef makes the create idempotent: the task already holding it
	// (in the same spec) is returned unchanged.
	ExternalRef string `json:"external_ref,omitempty"`
	// Status is the initial status of an imported task (default todo); it
	// is recorded as an imported task_status event, not walked step by step.
	Status TaskStatus `json:"status,omitempty"`
}

// TaskNode is one task of a nested tree created in one call.
type TaskNode struct {
	Key         string     `json:"key,omitempty"` // local name other nodes' depends_on may use
	Title       string     `json:"title"`
	Body        string     `json:"body,omitempty"`
	Kind        TaskKind   `json:"kind,omitempty"`
	Assignee    string     `json:"assignee,omitempty"`
	Labels      []string   `json:"labels,omitempty"`
	ExternalRef string     `json:"external_ref,omitempty"`
	Status      TaskStatus `json:"status,omitempty"`
	DependsOn   []string   `json:"depends_on,omitempty"` // keys of this call, T-<id> or S-<id>
	Children    []TaskNode `json:"children,omitempty"`
}

// TaskPatch updates a task; nil fields are unchanged.
type TaskPatch struct {
	Title    *string     `json:"title,omitempty"`
	Body     *string     `json:"body,omitempty"`
	Assignee *string     `json:"assignee,omitempty"`
	Labels   *[]string   `json:"labels,omitempty"`
	Status   *TaskStatus `json:"status,omitempty"`
}

// TaskFilter narrows ListTasks; zero values mean any.
type TaskFilter struct {
	Spec     string     `json:"spec"`
	Status   TaskStatus `json:"status"`
	Assignee string     `json:"assignee"`
	Blocked  *bool      `json:"blocked"`
	Label    string     `json:"label"`
}

// Edge links two nodes.
type Edge struct {
	From     Ref      `json:"from"`
	Relation Relation `json:"relation"`
	To       Ref      `json:"to"`
}

// Node is a graph node with its rollup.
type Node struct {
	Ref     Ref      `json:"ref"`
	Title   string   `json:"title"`
	Status  string   `json:"status"`
	Kind    TaskKind `json:"kind,omitempty"`
	Blocked bool     `json:"blocked"`
	Done    int      `json:"done"`
	Total   int      `json:"total"` // leaves under the node (a leaf counts itself)
	// External marks a node of another spec, present because an edge of
	// this spec touches it.
	External bool `json:"external,omitempty"`
}

// Graph is the node and edge set of one spec.
type Graph struct {
	Spec    string `json:"spec"`
	Nodes   []Node `json:"nodes"`
	Edges   []Edge `json:"edges"`
	Mermaid string `json:"mermaid"`
}

// Progress is a rollup of leaf tasks.
type Progress struct {
	Done     int                `json:"done"`
	Total    int                `json:"total"` // excludes dropped leaves
	Percent  int                `json:"percent"`
	ByStatus map[TaskStatus]int `json:"by_status"` // over all tasks counted
	Blocked  []Ref              `json:"blocked"`
}

// EventKind names a history event.
type EventKind string

// Event kinds.
const (
	EvSpecCreated EventKind = "spec_created"
	EvSpecUpdated EventKind = "spec_updated"
	EvSpecStatus  EventKind = "spec_status"
	EvDocPut      EventKind = "doc_put"
	EvCardChanged EventKind = "card_changed"
	EvApproval    EventKind = "approval"
	EvTaskCreated EventKind = "task_created"
	EvTaskUpdated EventKind = "task_updated"
	EvTaskStatus  EventKind = "task_status"
	EvEdgeAdded   EventKind = "edge_added"
	EvEdgeRemoved EventKind = "edge_removed"
	EvComment     EventKind = "comment_added"
	EvDecision    EventKind = "decision"
)

// Event is one history entry.
type Event struct {
	Seq    int64             `json:"seq"`
	Spec   string            `json:"spec"`
	Entity Ref               `json:"entity"`
	Kind   EventKind         `json:"kind"`
	Actor  string            `json:"actor"`
	At     time.Time         `json:"at"`
	Detail map[string]string `json:"detail"` // from/to for status, kind/version for doc_put, relation/to for edges
}

// HistoryFilter narrows History. Limit 0 means 100, the maximum is 1000.
type HistoryFilter struct {
	Spec  string `json:"spec"`
	Task  TaskID `json:"task"`
	After int64  `json:"after"`
	Limit int    `json:"limit"`
}

// Ref names a spec (S-<n>) or a task (T-<n>).
type Ref struct {
	Type NodeType
	ID   int64
}

// String renders "S-12" or "T-34".
func (r Ref) String() string {
	p := "T"
	if r.Type == NodeSpec {
		p = "S"
	}
	return p + "-" + strconv.FormatInt(r.ID, 10)
}

// ParseRef parses "S-<n>" or "T-<n>" with n > 0.
func ParseRef(s string) (Ref, error) {
	if len(s) < 3 || s[1] != '-' || (s[0] != 'S' && s[0] != 'T') {
		return Ref{}, invalid("bad reference %q", s)
	}
	n, err := strconv.ParseInt(s[2:], 10, 64)
	if err != nil || n <= 0 || s[2] == '+' {
		return Ref{}, invalid("bad reference %q", s)
	}
	t := NodeTask
	if s[0] == 'S' {
		t = NodeSpec
	}
	return Ref{Type: t, ID: n}, nil
}

// MarshalText makes the JSON form the string.
func (r Ref) MarshalText() ([]byte, error) { return []byte(r.String()), nil }

// UnmarshalText parses the string form.
func (r *Ref) UnmarshalText(b []byte) error {
	v, err := ParseRef(string(b))
	if err != nil {
		return err
	}
	*r = v
	return nil
}

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}
