// Package mcpserver exposes skills.Service as MCP tools on the official go-sdk,
// over stdio and stateless streamable HTTP. Every call runs through the
// Service with the caller's principal; this package never decides authorization.
package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/version"
)

// DefaultMaxBody bounds one HTTP request body when Options.MaxBody is zero.
const DefaultMaxBody = 8 << 20

// Options tune the server.
type Options struct {
	// Instructions is sent to every client in the initialize result; empty sends none.
	Instructions string
	// MaxBody bounds one HTTP request body (DefaultMaxBody when zero).
	MaxBody int64
}

// PrincipalFunc returns the principal of a tool call: fixed for stdio, the
// authenticated request's for HTTP.
type PrincipalFunc func(ctx context.Context) (skills.Principal, error)

// Fixed always returns p.
func Fixed(p skills.Principal) PrincipalFunc {
	return func(context.Context) (skills.Principal, error) { return p, nil }
}

// Tool inputs; embedded skills types flatten into the tool's JSON object.
type (
	specIn struct {
		Spec string `json:"spec" jsonschema:"spec name or S-<id>"`
	}
	// specCreateIn mirrors skills.SpecInput with labels optional in the schema.
	specCreateIn struct {
		Name        string   `json:"name"`
		Title       string   `json:"title"`
		Labels      []string `json:"labels,omitempty"`
		ExternalRef string   `json:"external_ref,omitempty" jsonschema:"id or URL of the spec in the system it is imported from; a spec already holding it is returned instead of a new one"`
	}

	specPatchIn struct {
		specIn
		skills.SpecPatch
	}
	specListIn struct {
		Status      skills.SpecStatus `json:"status,omitempty"`
		Label       string         `json:"label,omitempty"`
		ExternalRef string         `json:"external_ref,omitempty"`
	}
	docPutIn struct {
		specIn
		Kind       skills.DocKind `json:"kind" jsonschema:"plan, research (with topic), impl_plan, retro, or any custom kind name (lowercase, 2 to 40 of a-z 0-9 - _, e.g. adr, runbook)"`
		Body       string      `json:"body"`
		Note       string      `json:"note,omitempty"`
		Topic      string      `json:"topic,omitempty" jsonschema:"research only"`
		ImplPlan   *implPlanIn `json:"impl_plan,omitempty" jsonschema:"impl_plan only, required there"`
		SplitLevel int         `json:"split_level,omitempty" jsonschema:"deepest heading level that becomes a card, 1 to 6 (default 6); deeper headings stay in the body"`
	}
	implPlanIn struct {
		Goal         string   `json:"goal"`
		Architecture string   `json:"architecture"`
		TechStack    string   `json:"tech_stack"`
		Constraints  []string `json:"constraints,omitempty"`
		ReviewFocus  []string `json:"review_focus,omitempty"`
	}
	docGetIn struct {
		specIn
		Kind    skills.DocKind `json:"kind" jsonschema:"plan, research (with topic), impl_plan, retro, or any custom kind name (lowercase, 2 to 40 of a-z 0-9 - _, e.g. adr, runbook)"`
		Version int         `json:"version,omitempty" jsonschema:"0 or absent for the latest"`
		Topic   string      `json:"topic,omitempty" jsonschema:"research only: the latest version of this topic (spec_get lists the topics)"`
	}
	approveIn struct {
		specIn
		Verdict skills.Verdict `json:"verdict" jsonschema:"approve or reject"`
		Note    string      `json:"note,omitempty"`
	}
	taskListIn struct {
		Spec     string         `json:"spec,omitempty"`
		Status   skills.TaskStatus `json:"status,omitempty"`
		Assignee string         `json:"assignee,omitempty"`
		Blocked  *bool          `json:"blocked,omitempty"`
		Label    string         `json:"label,omitempty"`
		Brief    bool           `json:"brief,omitempty" jsonschema:"omit task bodies; read one with task_get"`
	}
	taskTreeIn struct {
		specIn
		PartOf string         `json:"part_of,omitempty"`
		Nodes  []skills.TaskNode `json:"nodes"`
	}
	outlineImportIn struct {
		cardKeyIn
		Markdown     string `json:"markdown,omitempty" jsonschema:"the markdown to import; leave empty with from_document"`
		Title        string `json:"title,omitempty" jsonschema:"root card title when the markdown has no single top-level heading (default: the spec title for plan, the topic for research, else the kind)"`
		SplitLevel   int    `json:"split_level,omitempty" jsonschema:"deepest heading level that starts a card, 1 to 6 (default 6); deeper headings stay in the body"`
		Replace      bool   `json:"replace,omitempty" jsonschema:"delete the existing tree first; without it a tree that has cards is a conflict"`
		FromDocument bool   `json:"from_document,omitempty" jsonschema:"import the latest published version of this kind (and topic) instead of markdown, e.g. a document stored before doc_put built cards"`
	}
	outlineImportOut struct {
		Root  int `json:"root" jsonschema:"id of the root card"`
		Cards int `json:"cards" jsonschema:"number of cards added"`
	}
	taskCreateIn struct {
		specIn
		Title    string       `json:"title"`
		Body     string       `json:"body,omitempty"`
		Kind     skills.TaskKind `json:"kind,omitempty" jsonschema:"task (default) or blocker"`
		Assignee string       `json:"assignee,omitempty"`
		PartOf   string       `json:"part_of,omitempty" jsonschema:"parent task, T-<id>"`
		Labels   []string     `json:"labels,omitempty"`
		// ExternalRef and Status serve imports.
		ExternalRef string         `json:"external_ref,omitempty" jsonschema:"id or URL of the task in the system it is imported from; a task already holding it is returned instead of a new one"`
		Status      skills.TaskStatus `json:"status,omitempty" jsonschema:"initial status of an imported task (default todo), set directly and recorded as imported"`
	}
	taskIn struct {
		Task string `json:"task" jsonschema:"T-<id>"`
	}
	taskPatchIn struct {
		taskIn
		skills.TaskPatch
	}
	edgeIn struct {
		From     string       `json:"from" jsonschema:"S-<id> or T-<id>"`
		Relation skills.Relation `json:"relation" jsonschema:"part_of (task to task) or depends_on"`
		To       string       `json:"to" jsonschema:"S-<id> or T-<id>"`
	}
	historyIn struct {
		Spec  string `json:"spec,omitempty"`
		Task  string `json:"task,omitempty" jsonschema:"T-<id>"`
		After int64  `json:"after,omitempty" jsonschema:"only events with a higher seq"`
		Limit int    `json:"limit,omitempty" jsonschema:"1 to 1000 (default 100)"`
	}
	// cardKeyIn names one card tree of a spec.
	cardKeyIn struct {
		specIn
		Kind  skills.DocKind `json:"kind" jsonschema:"plan, research (with topic), impl_plan, retro, or any custom kind name (lowercase, 2 to 40 of a-z 0-9 - _, e.g. adr, runbook)"`
		Topic string      `json:"topic,omitempty" jsonschema:"research only"`
	}
	cardAddIn struct {
		cardKeyIn
		Parent   int    `json:"parent,omitempty" jsonschema:"parent card id, 0 for the root"`
		Position int    `json:"position,omitempty" jsonschema:"0-based among siblings"`
		Title    string `json:"title"`
		Body     string `json:"body,omitempty"`
	}
	cardIn struct {
		specIn
		Card int `json:"card" jsonschema:"card id"`
	}
	cardUpdateIn struct {
		cardIn
		Title *string `json:"title,omitempty" jsonschema:"new title, omit to keep"`
		Body  *string `json:"body,omitempty" jsonschema:"new body, omit to keep"`
	}
	cardMoveIn struct {
		cardIn
		Parent   int `json:"parent,omitempty" jsonschema:"new parent card id, 0 for the root"`
		Position int `json:"position,omitempty" jsonschema:"0-based among the new siblings"`
	}
	cardSplitIn struct {
		cardIn
		At    int    `json:"at" jsonschema:"rune (character) offset in the body where the tail starts"`
		Title string `json:"title" jsonschema:"title of the new card holding the tail"`
	}
	cardExplodeIn struct {
		cardIn
		SplitLevel int `json:"split_level,omitempty" jsonschema:"deepest heading level that starts a card, 1 to 6 (default 6); deeper headings stay in the body"`
	}
	cardTreeAddIn struct {
		cardKeyIn
		Parent   int            `json:"parent,omitempty" jsonschema:"parent card id, 0 for the root"`
		Position int            `json:"position,omitempty" jsonschema:"0-based among siblings"`
		Nodes    []skills.CardNode `json:"nodes"`
	}
	outlinePublishIn struct {
		cardKeyIn
		ImplPlan *implPlanIn `json:"impl_plan,omitempty" jsonschema:"impl_plan only, reuses the latest header when absent"`
		Note     string      `json:"note,omitempty"`
	}
	targetIn struct {
		Target string `json:"target" jsonschema:"spec name, S-<id> or task T-<id>"`
	}
	commentAddIn struct {
		targetIn
		Body string `json:"body"`
	}
	decisionAddIn struct {
		targetIn
		Question    string   `json:"question"`
		Options     []string `json:"options" jsonschema:"2 to 10 options"`
		Recommended *int     `json:"recommended,omitempty" jsonschema:"index of the recommended option, absent for none"`
		Chosen      *int     `json:"chosen,omitempty" jsonschema:"index of the chosen option when the decision is already taken (an import); absent leaves it open"`
		Note        string   `json:"note,omitempty"`
		Card        int      `json:"card,omitempty" jsonschema:"card id of the same spec; the decision marker is appended to that card's body, so the decision shows there"`
		Replaces    int64    `json:"replaces,omitempty" jsonschema:"id of an older decision of the same spec that this one replaces; the old one no longer counts as open"`
	}
	decideIn struct {
		Decision   int64  `json:"decision" jsonschema:"decision id"`
		Chosen     *int   `json:"chosen,omitempty" jsonschema:"index of the chosen option; give exactly one of chosen, replaced_by and withdraw"`
		Note       string `json:"note,omitempty" jsonschema:"replaces the stored note when not empty"`
		ReplacedBy int64  `json:"replaced_by,omitempty" jsonschema:"id of a newer decision of the same spec that replaces this one; it then no longer counts as open"`
		Withdraw   bool   `json:"withdraw,omitempty" jsonschema:"retire this decision without an answer"`
	}
	decisionListIn struct {
		specIn
		Open *bool `json:"open,omitempty" jsonschema:"true for open decisions only, false for decided only"`
	}
	// listOut wraps a list: structured tool output must be an object.
	listOut[T any] struct {
		Items []T `json:"items"`
	}
	none struct{}
)

// cardTreeAddSchema is written by hand: the SDK cannot infer a schema for the
// recursive skills.CardNode.
var cardTreeAddSchema = map[string]any{
	"type":                 "object",
	"additionalProperties": false,
	"properties": map[string]any{
		"spec":     map[string]any{"type": "string", "description": "spec name or S-<id>"},
		"kind":     map[string]any{"type": "string", "enum": []string{"plan", "research", "impl_plan", "retro"}},
		"topic":    map[string]any{"type": "string", "description": "research only"},
		"parent":   map[string]any{"type": "integer", "description": "parent card id, 0 for the root"},
		"position": map[string]any{"type": "integer", "description": "0-based among siblings"},
		"nodes":    map[string]any{"type": "array", "description": "subtree, at most 500 nodes", "items": map[string]any{"$ref": "#/$defs/node"}},
	},
	"required": []string{"spec", "kind", "nodes"},
	"$defs": map[string]any{
		"node": map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"properties": map[string]any{
				"title":    map[string]any{"type": "string"},
				"body":     map[string]any{"type": "string"},
				"children": map[string]any{"type": "array", "items": map[string]any{"$ref": "#/$defs/node"}},
			},
			"required": []string{"title"},
		},
	},
}

// taskTreeSchema is written by hand for the recursive skills.TaskNode.
var taskTreeSchema = map[string]any{
	"type":                 "object",
	"additionalProperties": false,
	"properties": map[string]any{
		"spec":    map[string]any{"type": "string", "description": "spec name or S-<id>"},
		"part_of": map[string]any{"type": "string", "description": "existing parent task T-<id> for the top-level nodes; absent for none"},
		"nodes":   map[string]any{"type": "array", "description": "tasks, at most 200 in all", "items": map[string]any{"$ref": "#/$defs/node"}},
	},
	"required": []string{"spec", "nodes"},
	"$defs": map[string]any{
		"node": map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"properties": map[string]any{
				"key":          map[string]any{"type": "string", "description": "local name that depends_on of other nodes in this call may use"},
				"title":        map[string]any{"type": "string"},
				"body":         map[string]any{"type": "string"},
				"kind":         map[string]any{"type": "string", "enum": []string{"task", "blocker"}},
				"assignee":     map[string]any{"type": "string"},
				"labels":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"external_ref": map[string]any{"type": "string", "description": "id or URL in the source system; an existing task holding it is reused (its edges too)"},
				"status":       map[string]any{"type": "string", "enum": []string{"todo", "in_progress", "review", "done", "dropped"}, "description": "initial status of an imported task (default todo)"},
				"depends_on":   map[string]any{"type": "array", "description": "keys of this call, T-<id> or S-<id>", "items": map[string]any{"type": "string"}},
				"children":     map[string]any{"type": "array", "description": "subtasks, part_of this node", "items": map[string]any{"$ref": "#/$defs/node"}},
			},
			"required": []string{"title"},
		},
	},
}

type tools struct {
	svc       skills.Service
	principal PrincipalFunc
	log       *slog.Logger
}

// New builds the MCP server with the tools over svc. principal resolves the
// caller of each call; log gets only error categories, never tool arguments.
func New(svc skills.Service, principal PrincipalFunc, log *slog.Logger, opts Options) *mcp.Server {
	if log == nil {
		log = slog.Default()
	}
	s := mcp.NewServer(&mcp.Implementation{Name: "any-skills", Version: version.Version}, &mcp.ServerOptions{Logger: log, Instructions: opts.Instructions})
	t := tools{svc: svc, principal: principal, log: log}
	rw := func(name, desc string) *mcp.Tool { return &mcp.Tool{Name: name, Description: desc} }
	ro := func(name, desc string) *mcp.Tool {
		return &mcp.Tool{Name: name, Description: desc, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}
	}
	add(s, t, rw("spec_create", "Create a spec (status draft)."), func(ctx context.Context, p skills.Principal, in specCreateIn) (skills.Spec, error) {
		return svc.CreateSpec(ctx, p, skills.SpecInput(in))
	})
	add(s, t, ro("spec_list", "List specs, optionally by status or label."), func(ctx context.Context, p skills.Principal, in specListIn) (listOut[skills.Spec], error) {
		v, err := svc.ListSpecs(ctx, p, skills.SpecFilter(in))
		return list(v), err
	})
	add(s, t, ro("spec_get", "Get a spec with its latest documents, progress, blockers and approval."), func(ctx context.Context, p skills.Principal, in specIn) (skills.SpecView, error) {
		return svc.GetSpec(ctx, p, in.Spec)
	})
	add(s, t, rw("spec_update", "Change a spec's title, labels or status. Manual transitions: draft->review|archived, review->draft|archived, approved->in_progress|archived, in_progress->done|archived, done->in_progress|archived. review->approved only via approve; the first started task moves approved to in_progress."), func(ctx context.Context, p skills.Principal, in specPatchIn) (skills.Spec, error) {
		return svc.UpdateSpec(ctx, p, in.Spec, in.SpecPatch)
	})
	add(s, t, rw("doc_put", "Store a new version of a spec document of any kind: plan, research (topic), impl_plan (impl_plan header required), retro or a custom kind. The body is split at its headings into the kind's card tree, replacing the tree, and the stored version is that tree compiled; edit it afterwards with the card tools and outline_publish."), func(ctx context.Context, p skills.Principal, in docPutIn) (skills.Document, error) {
		di := skills.DocInput{Kind: in.Kind, Topic: in.Topic, Body: in.Body, Note: in.Note, SplitLevel: in.SplitLevel}
		if ip := in.ImplPlan; ip != nil {
			di.ImplPlan = &skills.ImplPlan{Goal: ip.Goal, Architecture: ip.Architecture, TechStack: ip.TechStack, Constraints: ip.Constraints, ReviewFocus: ip.ReviewFocus}
		}
		return svc.PutDoc(ctx, p, in.Spec, di)
	})
	add(s, t, ro("doc_get", "Get one document version (the latest when version is 0). For research with several topics, pass topic."), func(ctx context.Context, p skills.Principal, in docGetIn) (skills.Document, error) {
		if in.Topic == "" {
			return svc.GetDoc(ctx, p, in.Spec, in.Kind, in.Version)
		}
		if in.Kind != skills.DocResearch || in.Version != 0 {
			return skills.Document{}, fmt.Errorf("%w: topic is only for the latest research document", skills.ErrInvalid)
		}
		metas, err := svc.ListDocs(ctx, p, in.Spec, in.Kind)
		if err != nil {
			return skills.Document{}, err
		}
		for _, m := range metas {
			if m.Topic == in.Topic {
				return svc.GetDoc(ctx, p, in.Spec, in.Kind, m.Version)
			}
		}
		return skills.Document{}, skills.NotFound("research topic %q in spec %s", in.Topic, in.Spec)
	})
	add(s, t, rw("approve", "Approve or reject a spec in review (needs the approvers group)."), func(ctx context.Context, p skills.Principal, in approveIn) (skills.Approval, error) {
		return svc.Approve(ctx, p, in.Spec, skills.ApprovalInput{Verdict: in.Verdict, Note: in.Note})
	})
	add(s, t, rw("task_create", "Create a task or blocker in a spec."), func(ctx context.Context, p skills.Principal, in taskCreateIn) (skills.Task, error) {
		ti := skills.TaskInput{Spec: in.Spec, Title: in.Title, Body: in.Body, Kind: in.Kind, Assignee: in.Assignee,
			Labels: in.Labels, ExternalRef: in.ExternalRef, Status: in.Status}
		if in.PartOf != "" {
			id, err := taskID(in.PartOf)
			if err != nil {
				return skills.Task{}, err
			}
			ti.PartOf = id
		}
		return svc.CreateTask(ctx, p, ti)
	})
	add(s, t, ro("task_get", "Get a task with its derived blocked flag."), func(ctx context.Context, p skills.Principal, in taskIn) (skills.Task, error) {
		id, err := taskID(in.Task)
		if err != nil {
			return skills.Task{}, err
		}
		return svc.GetTask(ctx, p, id)
	})
	add(s, t, rw("task_update", "Change a task's title, body, assignee or status, one step at a time: todo->in_progress|dropped, in_progress->review|todo|dropped, review->done|in_progress, dropped->todo. Read the status first; an illegal move is a conflict naming the allowed next statuses."), func(ctx context.Context, p skills.Principal, in taskPatchIn) (skills.Task, error) {
		id, err := taskID(in.Task)
		if err != nil {
			return skills.Task{}, err
		}
		return svc.UpdateTask(ctx, p, id, in.TaskPatch)
	})
	add(s, t, ro("task_list", "List tasks by spec, status, assignee or blocked, with part_of, depends_on and blocked_by. brief omits bodies."), func(ctx context.Context, p skills.Principal, in taskListIn) (listOut[skills.Task], error) {
		v, err := svc.ListTasks(ctx, p, skills.TaskFilter{Spec: in.Spec, Status: in.Status, Assignee: in.Assignee, Blocked: in.Blocked, Label: in.Label})
		if in.Brief {
			for i := range v {
				v[i].Body = ""
			}
		}
		return list(v), err
	})
	treeCreate := rw("task_tree_create", "Create nested tasks in one call, all or nothing: children are part_of their parent, depends_on names a key of this call or an existing T-<id> / S-<id>. Use it to cut an impl_plan into tasks.")
	treeCreate.InputSchema = taskTreeSchema
	add(s, t, treeCreate, func(ctx context.Context, p skills.Principal, in taskTreeIn) (listOut[skills.Task], error) {
		var parent skills.TaskID
		if in.PartOf != "" {
			id, err := taskID(in.PartOf)
			if err != nil {
				return listOut[skills.Task]{}, err
			}
			parent = id
		}
		v, err := svc.CreateTaskTree(ctx, p, in.Spec, parent, in.Nodes)
		return list(v), err
	})
	add(s, t, rw("edge_add", "Add a part_of or depends_on edge; cycles are refused."), func(ctx context.Context, p skills.Principal, in edgeIn) (skills.Edge, error) {
		e, err := edge(in)
		if err != nil {
			return e, err
		}
		return svc.AddEdge(ctx, p, e)
	})
	add(s, t, rw("edge_remove", "Remove an edge."), func(ctx context.Context, p skills.Principal, in edgeIn) (none, error) {
		e, err := edge(in)
		if err != nil {
			return none{}, err
		}
		return none{}, svc.RemoveEdge(ctx, p, e)
	})
	add(s, t, ro("graph", "Show a spec's nodes, edges, progress rollup and a Mermaid diagram."), func(ctx context.Context, p skills.Principal, in specIn) (skills.Graph, error) {
		return svc.Graph(ctx, p, in.Spec)
	})
	add(s, t, ro("history", "List events of a spec or task in ascending seq."), func(ctx context.Context, p skills.Principal, in historyIn) (listOut[skills.Event], error) {
		f := skills.HistoryFilter{Spec: in.Spec, After: in.After, Limit: in.Limit}
		if in.Task != "" {
			id, err := taskID(in.Task)
			if err != nil {
				return listOut[skills.Event]{}, err
			}
			f.Task = id
		}
		v, err := svc.History(ctx, p, f)
		return list(v), err
	})
	add(s, t, rw("card_add", "Add a card to a spec's card tree (one root per tree)."), func(ctx context.Context, p skills.Principal, in cardAddIn) (skills.Card, error) {
		return svc.AddCard(ctx, p, in.Spec, skills.CardInput{Kind: in.Kind, Topic: in.Topic, Parent: in.Parent, Position: in.Position, Title: in.Title, Body: in.Body})
	})
	add(s, t, rw("card_update", "Change a card's title or body."), func(ctx context.Context, p skills.Principal, in cardUpdateIn) (skills.Card, error) {
		return svc.UpdateCard(ctx, p, in.Spec, in.Card, skills.CardPatch{Title: in.Title, Body: in.Body})
	})
	add(s, t, rw("card_move", "Move a card with its branch to a parent and position."), func(ctx context.Context, p skills.Principal, in cardMoveIn) (skills.Card, error) {
		return svc.MoveCard(ctx, p, in.Spec, in.Card, in.Parent, in.Position)
	})
	add(s, t, rw("card_delete", "Delete a card and its branch."), func(ctx context.Context, p skills.Principal, in cardIn) (none, error) {
		return none{}, svc.DeleteCard(ctx, p, in.Spec, in.Card)
	})
	add(s, t, rw("card_split", "Split a card's body at a rune (character) offset; the tail becomes a new card."), func(ctx context.Context, p skills.Principal, in cardSplitIn) (skills.Card, error) {
		return svc.SplitCard(ctx, p, in.Spec, in.Card, in.At, in.Title)
	})
	add(s, t, rw("card_join", "Join a card into its previous sibling."), func(ctx context.Context, p skills.Principal, in cardIn) (skills.Card, error) {
		return svc.JoinCard(ctx, p, in.Spec, in.Card)
	})
	add(s, t, rw("card_explode", "Split a card whose body is a whole markdown document into child cards at its headings, nested by level. The card keeps its title and the text before the first heading. Returns the new cards."), func(ctx context.Context, p skills.Principal, in cardExplodeIn) (listOut[skills.Card], error) {
		v, err := svc.ExplodeCard(ctx, p, in.Spec, in.Card, in.SplitLevel)
		return list(v), err
	})
	treeAdd := rw("card_tree_add", "Add a nested subtree of cards (at most 500 nodes) in one call, all or nothing. Returns the added cards in depth-first order.")
	treeAdd.InputSchema = cardTreeAddSchema
	add(s, t, treeAdd, func(ctx context.Context, p skills.Principal, in cardTreeAddIn) (listOut[skills.Card], error) {
		v, err := svc.AddCardTree(ctx, p, in.Spec, skills.CardKey{Kind: in.Kind, Topic: in.Topic}, in.Parent, in.Position, in.Nodes)
		return list(v), err
	})
	add(s, t, rw("outline_import", "Build a card tree from markdown, or from the latest published version with from_document: each heading becomes a card (title = heading, body = text up to the next heading), nested by level. Any kind works, custom kinds too. Use it to bring an existing document in instead of pasting it into one card. Then outline_get to check, outline_publish to compile."), func(ctx context.Context, p skills.Principal, in outlineImportIn) (outlineImportOut, error) {
		cards, err := svc.ImportOutline(ctx, p, in.Spec, skills.OutlineImport{CardKey: skills.CardKey{Kind: in.Kind, Topic: in.Topic},
			Markdown: in.Markdown, Title: in.Title, SplitLevel: in.SplitLevel, Replace: in.Replace, FromDocument: in.FromDocument})
		if err != nil {
			return outlineImportOut{}, err
		}
		return outlineImportOut{Root: cards[0].ID, Cards: len(cards)}, nil
	})
	add(s, t, rw("comment_add", "Append a comment to a spec or task (append-only; never paste comments into a body)."), func(ctx context.Context, p skills.Principal, in commentAddIn) (skills.Comment, error) {
		return svc.AddComment(ctx, p, in.Target, in.Body)
	})
	add(s, t, ro("comment_list", "List the comments on a spec or task, oldest first."), func(ctx context.Context, p skills.Principal, in targetIn) (listOut[skills.Comment], error) {
		v, err := svc.ListComments(ctx, p, in.Target)
		return list(v), err
	})
	add(s, t, rw("decision_add", "Record a decision on a spec or task: a question with options and a recommended one. It stays open until decision_decide, unless chosen is given (an imported decision). Give card to place it in a card of the same spec: it appends the line [[decision:<id>]] to the card body, and pages and RAG show the question and answer there. Do not copy rendered decisions into documents."), func(ctx context.Context, p skills.Principal, in decisionAddIn) (skills.Decision, error) {
		di := skills.DecisionInput{Question: in.Question, Options: in.Options, Recommended: -1, Chosen: -1, Note: in.Note, Card: in.Card, Replaces: in.Replaces}
		if in.Recommended != nil {
			di.Recommended = *in.Recommended
		}
		if in.Chosen != nil {
			di.Chosen = *in.Chosen
		}
		return svc.AddDecision(ctx, p, in.Target, di)
	})
	add(s, t, rw("decision_decide", "Choose an option of a decision (again to change it), or retire it with replaced_by (a newer decision of the same spec) or withdraw; give exactly one. A replaced or withdrawn decision cannot be answered. Update the plan if the choice differs from what it assumed."), func(ctx context.Context, p skills.Principal, in decideIn) (skills.Decision, error) {
		return svc.Decide(ctx, p, in.Decision, skills.DecideInput{Chosen: in.Chosen, Note: in.Note, ReplacedBy: in.ReplacedBy, Withdraw: in.Withdraw})
	})
	add(s, t, ro("decision_list", "List the decisions of a spec and its tasks, optionally only open or only decided."), func(ctx context.Context, p skills.Principal, in decisionListIn) (listOut[skills.Decision], error) {
		v, err := svc.ListDecisions(ctx, p, skills.DecisionFilter{Spec: in.Spec, Open: in.Open})
		return list(v), err
	})
	// Out is any: the SDK cannot infer a schema for the recursive OutlineNode.
	add(s, t, ro("outline_get", "Get a card tree as nested cards in position order."), func(ctx context.Context, p skills.Principal, in cardKeyIn) (any, error) {
		v, err := svc.Outline(ctx, p, in.Spec, skills.CardKey{Kind: in.Kind, Topic: in.Topic})
		return list(v), err
	})
	add(s, t, rw("outline_publish", "Compile a card tree into the next version of its document."), func(ctx context.Context, p skills.Principal, in outlinePublishIn) (skills.Document, error) {
		var hdr *skills.ImplPlan
		if ip := in.ImplPlan; ip != nil {
			hdr = &skills.ImplPlan{Goal: ip.Goal, Architecture: ip.Architecture, TechStack: ip.TechStack, Constraints: ip.Constraints, ReviewFocus: ip.ReviewFocus}
		}
		return svc.PublishOutline(ctx, p, in.Spec, skills.CardKey{Kind: in.Kind, Topic: in.Topic}, hdr, in.Note)
	})
	return s
}

// add registers f as a tool; it resolves the principal and turns a service
// error into a tool error with a fixed public message (store errors wrap ids
// and SQL text that must not reach the client).
func add[In, Out any](s *mcp.Server, t tools, tool *mcp.Tool, f func(context.Context, skills.Principal, In) (Out, error)) {
	if tool.InputSchema == nil {
		tool.InputSchema = schemaFor[In](inputTypes)
	}
	if tool.OutputSchema == nil && reflect.TypeFor[Out]() != reflect.TypeFor[any]() {
		tool.OutputSchema = schemaFor[Out](outputTypes)
	}
	mcp.AddTool(s, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		var out Out
		p, err := t.principal(ctx)
		if err == nil {
			out, err = f(ctx, p, in)
		}
		if err != nil {
			return nil, out, t.public(tool.Name, err)
		}
		return nil, out, nil
	})
}

func (t tools) public(tool string, err error) error {
	for _, m := range []struct {
		target error
		msg    string
		detail bool // the sentinel's own wrapped detail is safe: it comes from the domain rules
	}{
		{skills.ErrUnauthenticated, "unauthenticated", false},
		{skills.ErrForbidden, "forbidden", false},
		{skills.ErrNotFound, "not found", false},
		{skills.ErrExists, "already exists", false},
		{skills.ErrInvalid, "invalid input", true},
		{skills.ErrConflict, "conflict", true},
		{skills.ErrNotImplemented, "not implemented", false},
	} {
		if errors.Is(err, m.target) {
			t.log.Info("tool call rejected", "tool", tool, "reason", m.msg)
			if m.detail {
				return err
			}
			if se := (*skills.SubjectError)(nil); errors.As(err, &se) {
				return errors.New(m.msg + ": " + se.Subject)
			}
			return errors.New(m.msg)
		}
	}
	t.log.Error("tool call failed", "tool", tool, "error", err)
	return errors.New("internal error")
}

// enum is a string schema limited to vals.
func enum[T ~string](vals ...T) *jsonschema.Schema {
	e := make([]any, len(vals))
	for i, v := range vals {
		e[i] = string(v)
	}
	return &jsonschema.Schema{Type: "string", Enum: e}
}

// nullableObject is the schema of a Go map, which encodes as null when nil.
func nullableObject(values string) *jsonschema.Schema {
	return &jsonschema.Schema{Types: []string{"null", "object"}, AdditionalProperties: &jsonschema.Schema{Type: values}}
}

// inputTypes lists the allowed values of every enumerated argument, so a
// client sees them in the schema instead of learning them from errors.
var inputTypes = map[reflect.Type]*jsonschema.Schema{
	reflect.TypeFor[skills.SpecStatus](): enum(skills.SpecDraft, skills.SpecReview, skills.SpecApproved, skills.SpecInProgress, skills.SpecDone, skills.SpecArchived),
	reflect.TypeFor[skills.TaskStatus](): enum(skills.TaskTodo, skills.TaskInProgress, skills.TaskReview, skills.TaskDone, skills.TaskDropped),
	reflect.TypeFor[skills.DocKind]():    {Type: "string", Pattern: skills.CustomKindPattern, Description: "plan, research, impl_plan, retro or a custom kind name"},
	reflect.TypeFor[skills.TaskKind]():   enum(skills.KindTask, skills.KindBlocker),
	reflect.TypeFor[skills.Relation]():   enum(skills.RelPartOf, skills.RelDependsOn),
	reflect.TypeFor[skills.Verdict]():    enum(skills.VerdictApprove, skills.VerdictReject),
}

// outputTypes matches the JSON the domain types really encode to: a Ref is
// its "S-<id>" or "T-<id>" text and a nil map is null.
var outputTypes = map[reflect.Type]*jsonschema.Schema{
	reflect.TypeFor[skills.Ref]():                {Type: "string", Pattern: `^[ST]-[0-9]+$`},
	reflect.TypeFor[map[string]string]():      nullableObject("string"),
	reflect.TypeFor[map[skills.TaskStatus]int](): nullableObject("integer"),
	reflect.TypeFor[map[skills.DocKind]int]():    nullableObject("integer"),
}

// schemaFor infers the schema of T with the given type overrides; the types
// are fixed at build time, so a failure is a programming error.
func schemaFor[T any](types map[reflect.Type]*jsonschema.Schema) *jsonschema.Schema {
	s, err := jsonschema.For[T](&jsonschema.ForOptions{TypeSchemas: types})
	if err != nil {
		panic(fmt.Sprintf("schema for %s: %v", reflect.TypeFor[T](), err))
	}
	return s
}

// list wraps v, a nil slice becoming an empty array.
func list[T any](v []T) listOut[T] { return listOut[T]{append([]T{}, v...)} }

func taskID(s string) (skills.TaskID, error) {
	r, err := skills.ParseRef(s)
	if err == nil && r.Type != skills.NodeTask {
		err = fmt.Errorf("%w: want a task reference T-<id>", skills.ErrInvalid)
	}
	return skills.TaskID(r.ID), err
}

func edge(in edgeIn) (skills.Edge, error) {
	from, err := skills.ParseRef(in.From)
	if err != nil {
		return skills.Edge{}, err
	}
	to, err := skills.ParseRef(in.To)
	return skills.Edge{From: from, Relation: in.Relation, To: to}, err
}

// Handler serves the tools over stateless streamable HTTP: no session state,
// so any replica answers any request. The caller authenticates the request
// before it reaches the handler.
func Handler(svc skills.Service, principal PrincipalFunc, log *slog.Logger, opts Options) http.Handler {
	s := New(svc, principal, log, opts)
	maxBody := opts.MaxBody
	if maxBody <= 0 {
		maxBody = DefaultMaxBody
	}
	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s },
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, Logger: log, MaxRequestBodyBytes: maxBody})
}
