package skills

import "context"

// Service is the one seam: the CLI, HTTP API and MCP server all call it.
// A spec argument is a spec name or "S-<id>".
type Service interface {
	Whoami(ctx context.Context, p Principal) (Principal, error)
	CreateSpec(ctx context.Context, p Principal, in SpecInput) (Spec, error)
	ListSpecs(ctx context.Context, p Principal, f SpecFilter) ([]Spec, error)
	GetSpec(ctx context.Context, p Principal, spec string) (SpecView, error)
	UpdateSpec(ctx context.Context, p Principal, spec string, patch SpecPatch) (Spec, error)
	PutDoc(ctx context.Context, p Principal, spec string, in DocInput) (Document, error)
	// GetDoc with version 0 returns the latest.
	GetDoc(ctx context.Context, p Principal, spec string, kind DocKind, version int) (Document, error)
	// ListDocs returns newest first.
	ListDocs(ctx context.Context, p Principal, spec string, kind DocKind) ([]DocMeta, error)
	Approve(ctx context.Context, p Principal, spec string, in ApprovalInput) (Approval, error)
	// ListApprovals returns newest first.
	ListApprovals(ctx context.Context, p Principal, spec string) ([]Approval, error)
	CreateTask(ctx context.Context, p Principal, in TaskInput) (Task, error)
	// CreateTaskTree adds nested tasks under partOf (0 for none), all or
	// nothing, and returns them depth first.
	CreateTaskTree(ctx context.Context, p Principal, spec string, partOf TaskID, nodes []TaskNode) ([]Task, error)
	GetTask(ctx context.Context, p Principal, id TaskID) (Task, error)
	UpdateTask(ctx context.Context, p Principal, id TaskID, patch TaskPatch) (Task, error)
	ListTasks(ctx context.Context, p Principal, f TaskFilter) ([]Task, error)
	AddEdge(ctx context.Context, p Principal, e Edge) (Edge, error)
	RemoveEdge(ctx context.Context, p Principal, e Edge) error
	Graph(ctx context.Context, p Principal, spec string) (Graph, error)
	AddCard(ctx context.Context, p Principal, spec string, in CardInput) (Card, error)
	UpdateCard(ctx context.Context, p Principal, spec string, id int, patch CardPatch) (Card, error)
	MoveCard(ctx context.Context, p Principal, spec string, id, parent, position int) (Card, error)
	// DeleteCard deletes the card and its subtree.
	DeleteCard(ctx context.Context, p Principal, spec string, id int) error
	// SplitCard cuts the body at rune offset at; the tail becomes the new
	// next sibling, which is returned.
	SplitCard(ctx context.Context, p Principal, spec string, id, at int, title string) (Card, error)
	// ExplodeCard turns the headings in the card's body (up to splitLevel, 0
	// for all) into child cards and returns them depth first.
	ExplodeCard(ctx context.Context, p Principal, spec string, id, splitLevel int) ([]Card, error)
	// JoinCard merges the card into its previous sibling, which is returned.
	JoinCard(ctx context.Context, p Principal, spec string, id int) (Card, error)
	// AddCardTree adds nodes depth first under parent and returns the new cards.
	AddCardTree(ctx context.Context, p Principal, spec string, key CardKey, parent, position int, nodes []CardNode) ([]Card, error)
	// ImportOutline builds the tree of in.CardKey from markdown or its latest
	// document and returns the new cards depth first.
	ImportOutline(ctx context.Context, p Principal, spec string, in OutlineImport) ([]Card, error)
	// Outline returns the tree of key (empty when it has no cards).
	Outline(ctx context.Context, p Principal, spec string, key CardKey) ([]OutlineNode, error)
	// PublishOutline compiles the tree of key into the next document version.
	PublishOutline(ctx context.Context, p Principal, spec string, key CardKey, header *ImplPlan, note string) (Document, error)
	// AddComment appends a comment to target: a spec (name or S-<id>) or a task (T-<id>).
	AddComment(ctx context.Context, p Principal, target string, body string) (Comment, error)
	// ListComments returns the comments of target, oldest first; a spec's
	// list holds only the comments on the spec itself.
	ListComments(ctx context.Context, p Principal, target string) ([]Comment, error)
	// AddDecision records a decision on target (spec or task).
	AddDecision(ctx context.Context, p Principal, target string, in DecisionInput) (Decision, error)
	// Decide chooses an option of decision id (again to change it), marks it
	// replaced by another decision of its spec, or withdraws it.
	Decide(ctx context.Context, p Principal, id int64, in DecideInput) (Decision, error)
	// ListDecisions returns the decisions of a spec and its tasks, oldest first.
	ListDecisions(ctx context.Context, p Principal, f DecisionFilter) ([]Decision, error)
	// History returns events in ascending seq.
	History(ctx context.Context, p Principal, f HistoryFilter) ([]Event, error)
}
