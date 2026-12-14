package engine_test

import (
	"database/sql"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/skills"
)

func taskStatus(s skills.TaskStatus) skills.TaskPatch { return skills.TaskPatch{Status: &s} }

// newTask creates a task in spec, creating the spec when missing.
func newTask(t *testing.T, e *engine.Engine, spec, title string, partOf skills.TaskID) skills.Task {
	t.Helper()
	if _, err := e.GetSpec(t.Context(), writer, spec); err != nil {
		must(e.CreateSpec(t.Context(), writer, skills.SpecInput{Name: spec, Title: "T"}))
	}
	return must(e.CreateTask(t.Context(), writer, skills.TaskInput{Spec: spec, Title: title, PartOf: partOf}))
}

// moveTask walks a task through the given statuses.
func moveTask(t *testing.T, e *engine.Engine, id skills.TaskID, to ...skills.TaskStatus) {
	t.Helper()
	for _, s := range to {
		must(e.UpdateTask(t.Context(), writer, id, taskStatus(s)))
	}
}

func dependsOn(from, to skills.Ref) skills.Edge {
	return skills.Edge{From: from, Relation: skills.RelDependsOn, To: to}
}

func TestTaskStatusFlowAndConflict(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	task := newTask(t, e, "s", "t", 0)
	if task.Status != skills.TaskTodo || task.Kind != skills.KindTask {
		t.Fatalf("new task = %+v", task)
	}
	_, err := e.UpdateTask(ctx, writer, task.ID, taskStatus(skills.TaskDone))
	wantErr(t, err, skills.ErrConflict)
	moveTask(t, e, task.ID, skills.TaskInProgress)
	_, err = e.UpdateTask(ctx, writer, task.ID, taskStatus(skills.TaskInProgress))
	wantErr(t, err, skills.ErrConflict)
	moveTask(t, e, task.ID, skills.TaskReview, skills.TaskDone)
	title := "renamed"
	got := must(e.UpdateTask(ctx, writer, task.ID, skills.TaskPatch{Title: &title}))
	if got.Status != skills.TaskDone || got.Title != title {
		t.Fatalf("task = %+v", got)
	}
	_, err = e.UpdateTask(ctx, who(tenantA, "r"), task.ID, skills.TaskPatch{Title: &title})
	wantErr(t, err, skills.ErrForbidden)
	if spec := must(e.GetSpec(ctx, writer, "s")).Spec; spec.Status != skills.SpecDraft {
		t.Fatalf("draft spec moved to %s", spec.Status)
	}
}

func TestFirstTaskStartMovesApprovedSpecInProgress(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	inReview(t, e, "s")
	must(e.Approve(ctx, approver, "s", skills.ApprovalInput{Verdict: skills.VerdictApprove}))
	a, b := newTask(t, e, "s", "a", 0), newTask(t, e, "s", "b", 0)
	moveTask(t, e, a.ID, skills.TaskInProgress)
	moveTask(t, e, b.ID, skills.TaskInProgress)
	if s := must(e.GetSpec(ctx, writer, "s")).Spec; s.Status != skills.SpecInProgress {
		t.Fatalf("spec status = %s", s.Status)
	}
	evs := must(e.History(ctx, writer, skills.HistoryFilter{Spec: "s"}))
	var moves []string
	for _, ev := range evs {
		if ev.Kind == skills.EvSpecStatus && ev.Detail["from"] == string(skills.SpecApproved) {
			moves = append(moves, ev.Actor+" "+ev.Detail["to"])
		}
	}
	if !slices.Equal(moves, []string{writer.Subject + " in_progress"}) {
		t.Fatalf("approved moves = %q", moves)
	}
}

func TestPartOfMustStayInSpec(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	a, b := newTask(t, e, "s1", "a", 0), newTask(t, e, "s2", "b", 0)
	_, err := e.CreateTask(ctx, writer, skills.TaskInput{Spec: "s2", Title: "c", PartOf: a.ID})
	wantErr(t, err, skills.ErrInvalid)
	_, err = e.CreateTask(ctx, writer, skills.TaskInput{Spec: "s1", Title: "c", PartOf: 99})
	wantErr(t, err, skills.ErrInvalid)
	_, err = e.AddEdge(ctx, writer, skills.Edge{From: b.Ref(), Relation: skills.RelPartOf, To: a.Ref()})
	wantErr(t, err, skills.ErrInvalid)
	_, err = e.AddEdge(ctx, writer, dependsOn(b.Ref(), skills.Ref{Type: skills.NodeTask, ID: 99}))
	wantErr(t, err, skills.ErrNotFound)
	child := newTask(t, e, "s1", "child", a.ID)
	g := must(e.Graph(ctx, writer, "s1"))
	want := skills.Edge{From: child.Ref(), Relation: skills.RelPartOf, To: a.Ref()}
	if !slices.Contains(g.Edges, want) {
		t.Fatalf("graph edges = %+v", g.Edges)
	}
}

func TestDependsOnCycleRefused(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	a, b, c := newTask(t, e, "s", "a", 0), newTask(t, e, "s", "b", 0), newTask(t, e, "s", "c", 0)
	must(e.AddEdge(ctx, writer, dependsOn(a.Ref(), b.Ref())))
	must(e.AddEdge(ctx, writer, dependsOn(b.Ref(), c.Ref())))
	_, err := e.AddEdge(ctx, writer, dependsOn(c.Ref(), a.Ref()))
	wantErr(t, err, skills.ErrConflict)
}

func TestDuplicateEdgeExists(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	a, b := newTask(t, e, "s", "a", 0), newTask(t, e, "s", "b", 0)
	edge := dependsOn(a.Ref(), b.Ref())
	must(e.AddEdge(ctx, writer, edge))
	_, err := e.AddEdge(ctx, writer, edge)
	wantErr(t, err, skills.ErrExists)
	must(edge, e.RemoveEdge(ctx, writer, edge))
	wantErr(t, e.RemoveEdge(ctx, writer, edge), skills.ErrNotFound)
}

func TestBlockedDerivedAndClearedWhenDependencyDone(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	a := newTask(t, e, "s", "a", 0)
	blocker := must(e.CreateTask(ctx, writer, skills.TaskInput{Spec: "s", Title: "blocker", Kind: skills.KindBlocker}))
	o := must(e.CreateSpec(ctx, writer, skills.SpecInput{Name: "o", Title: "other"}))
	s := must(e.GetSpec(ctx, writer, "s")).Spec
	must(e.AddEdge(ctx, writer, dependsOn(a.Ref(), blocker.Ref())))
	must(e.AddEdge(ctx, writer, dependsOn(s.Ref(), o.Ref())))

	yes := true
	if got := must(e.GetTask(ctx, writer, a.ID)); !got.Blocked {
		t.Fatal("task not blocked by an open blocker")
	}
	if ts := must(e.ListTasks(ctx, writer, skills.TaskFilter{Spec: "s", Blocked: &yes})); len(ts) != 1 || ts[0].ID != a.ID {
		t.Fatalf("blocked tasks = %+v", ts)
	}
	if v := must(e.GetSpec(ctx, writer, "s")); !slices.Equal(v.BlockedBy, []skills.Ref{o.Ref()}) || !slices.Equal(v.Progress.Blocked, []skills.Ref{a.Ref()}) {
		t.Fatalf("spec blocked by %v, progress blocked %v", v.BlockedBy, v.Progress.Blocked)
	}

	moveTask(t, e, blocker.ID, skills.TaskInProgress, skills.TaskReview, skills.TaskDone)
	must(e.UpdateSpec(ctx, writer, "o", status(skills.SpecArchived)))
	if got := must(e.GetTask(ctx, writer, a.ID)); got.Blocked {
		t.Fatal("task still blocked by a done blocker")
	}
	if ts := must(e.ListTasks(ctx, writer, skills.TaskFilter{Blocked: &yes})); len(ts) != 0 {
		t.Fatalf("blocked tasks = %+v", ts)
	}
	if v := must(e.GetSpec(ctx, writer, "s")); len(v.BlockedBy) != 0 {
		t.Fatalf("spec still blocked by %v", v.BlockedBy)
	}
}

func TestGraphIncludesExternalDependency(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	parent := newTask(t, e, "s", "parent", 0)
	done := newTask(t, e, "s", "done", parent.ID)
	open := newTask(t, e, "s", "open", parent.ID)
	ext := newTask(t, e, "o", "external", 0)
	moveTask(t, e, done.ID, skills.TaskInProgress, skills.TaskReview, skills.TaskDone)
	must(e.AddEdge(ctx, writer, dependsOn(open.Ref(), ext.Ref())))

	g := must(e.Graph(ctx, writer, "s"))
	nodes := map[skills.Ref]skills.Node{}
	for _, n := range g.Nodes {
		nodes[n.Ref] = n
	}
	s := must(e.GetSpec(ctx, writer, "s"))
	checks := []struct {
		ref         skills.Ref
		done, total int
		blocked     bool
	}{{s.Spec.Ref(), 1, 2, false}, {parent.Ref(), 1, 2, false}, {open.Ref(), 0, 1, true}, {done.Ref(), 1, 1, false}}
	for _, c := range checks {
		if n := nodes[c.ref]; n.Done != c.done || n.Total != c.total || n.Blocked != c.blocked {
			t.Errorf("node %s = %+v", c.ref, n)
		}
	}
	if x := nodes[ext.Ref()]; x.Title != "external" || x.Status != string(skills.TaskTodo) || !x.External || nodes[open.Ref()].External || len(g.Nodes) != 5 {
		t.Fatalf("external node %+v among %d nodes", x, len(g.Nodes))
	}
	if !slices.Contains(g.Edges, dependsOn(open.Ref(), ext.Ref())) || !strings.Contains(g.Mermaid, "external") {
		t.Fatalf("edges %+v mermaid %s", g.Edges, g.Mermaid)
	}
	if p := s.Progress; p.Done != 1 || p.Total != 2 || p.Percent != 50 {
		t.Fatalf("progress = %+v", p)
	}
}

func TestHistoryFiltersBySpecAndTask(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	a := newTask(t, e, "s", "a", 0)
	b := newTask(t, e, "s", "b", 0)
	newTask(t, e, "o", "c", 0)
	moveTask(t, e, a.ID, skills.TaskInProgress)

	kinds := func(f skills.HistoryFilter) []string {
		var out []string
		for _, ev := range must(e.History(ctx, who(tenantA, "r"), f)) {
			out = append(out, ev.Spec+" "+string(ev.Kind))
		}
		return out
	}
	if got := kinds(skills.HistoryFilter{Spec: "s"}); !slices.Equal(got, []string{"s spec_created", "s task_created", "s task_created", "s task_status"}) {
		t.Fatalf("spec history = %q", got)
	}
	if got := kinds(skills.HistoryFilter{Task: a.ID}); !slices.Equal(got, []string{"s task_created", "s task_status"}) {
		t.Fatalf("task history = %q", got)
	}
	if got := kinds(skills.HistoryFilter{Task: b.ID, Limit: 1}); len(got) != 1 {
		t.Fatalf("limited history = %q", got)
	}
	_, err := e.History(ctx, who(tenantA, "x"), skills.HistoryFilter{})
	wantErr(t, err, skills.ErrForbidden)
}

func TestPendingEventsHonoursSettleWindow(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	newTask(t, e, "s", "a", 0)
	if evs := must(e.PendingEvents(ctx, tenantA, 0, 10)); len(evs) != 0 {
		t.Fatalf("fresh events not held back: %+v", evs)
	}
	engine.SetNow(e, func() time.Time { return time.Now().Add(11 * time.Second) })
	evs := must(e.PendingEvents(ctx, tenantA, 0, 10))
	if len(evs) != 2 || evs[0].Kind != skills.EvSpecCreated {
		t.Fatalf("settled events = %+v", evs)
	}
	if evs := must(e.PendingEvents(ctx, tenantA, evs[0].Seq, 10)); len(evs) != 1 {
		t.Fatalf("events after first = %+v", evs)
	}
	if seq := must(e.RAGCursor(ctx, tenantA)); seq != 0 {
		t.Fatalf("unset cursor = %d", seq)
	}
	must(evs, e.SetRAGCursor(ctx, tenantA, evs[1].Seq))
	if seq := must(e.RAGCursor(ctx, tenantA)); seq != evs[1].Seq {
		t.Fatalf("cursor = %d", seq)
	}
}

func TestEdgeAcrossTenantsNotFound(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	b := who("b", "w")
	must(e.CreateSpec(ctx, b, skills.SpecInput{Name: "s", Title: "T"}))
	other := must(e.CreateTask(ctx, b, skills.TaskInput{Spec: "s", Title: "theirs"}))
	mine := newTask(t, e, "s", "mine", 0)
	for _, rel := range []skills.Relation{skills.RelDependsOn, skills.RelPartOf} {
		for _, edge := range []skills.Edge{
			{From: mine.Ref(), Relation: rel, To: other.Ref()},
			{From: other.Ref(), Relation: rel, To: mine.Ref()},
		} {
			_, err := e.AddEdge(ctx, writer, edge)
			wantErr(t, err, skills.ErrNotFound)
		}
	}
}

func TestRemoveEdgeValidatesAndFindsEdge(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	a := newTask(t, e, "s", "a", 0)
	wantErr(t, e.RemoveEdge(ctx, writer, skills.Edge{From: a.Ref(), Relation: "bogus", To: a.Ref()}), skills.ErrInvalid)
	b := newTask(t, e, "s", "b", 0)
	wantErr(t, e.RemoveEdge(ctx, writer, dependsOn(a.Ref(), b.Ref())), skills.ErrNotFound)
}

func TestStaleObservedStatusConflicts(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	observed := newTask(t, e, "s", "a", 0)
	if err := engine.SetStatusFrom(ctx, e, writer, observed, skills.TaskInProgress); err != nil {
		t.Fatal(err)
	}
	wantErr(t, engine.SetStatusFrom(ctx, e, writer, observed, skills.TaskInProgress), skills.ErrConflict)
	if got := must(e.GetTask(ctx, writer, observed.ID)); got.Status != skills.TaskInProgress {
		t.Fatalf("status = %s", got.Status)
	}
}

// execSQL runs q on the engine's SQLite file outside the engine.
func execSQL(t *testing.T, path, q string) {
	t.Helper()
	db := must(sql.Open("sqlite", "file:"+path))
	defer func() { _ = db.Close() }()
	must(db.ExecContext(t.Context(), q))
}

func TestPendingEventsStopsAtFirstUnsettledEvent(t *testing.T) {
	e, path := newEngine(t)
	ctx := t.Context()
	newTask(t, e, "s", "a", 0)
	// the lower seq looks fresh while the higher one is settled (Postgres at is the tx start)
	execSQL(t, path, `UPDATE events SET at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now', '+1 hour') WHERE seq = (SELECT min(seq) FROM events)`)
	engine.SetNow(e, func() time.Time { return time.Now().Add(11 * time.Second) })
	if evs := must(e.PendingEvents(ctx, tenantA, 0, 10)); len(evs) != 0 {
		t.Fatalf("events past an unsettled lower seq: %+v", evs)
	}
}

func TestHistoryLimitDefaultsAndCaps(t *testing.T) {
	e, path := newEngine(t)
	newTask(t, e, "s", "a", 0)
	execSQL(t, path, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 1100)
		INSERT INTO events (tenant_id, spec_id, entity_type, entity_id, kind, actor)
		SELECT tenant_id, spec_id, entity_type, entity_id, kind, actor FROM n, (SELECT * FROM events LIMIT 1)`)
	for _, c := range []struct{ limit, want int }{{0, 100}, {5000, 1000}, {7, 7}} {
		if got := must(e.History(t.Context(), writer, skills.HistoryFilter{Limit: c.limit})); len(got) != c.want {
			t.Errorf("limit %d: %d events, want %d", c.limit, len(got), c.want)
		}
	}
}

func TestArchivedSpecRefusesTaskAndEdgeWrites(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	a, b := newTask(t, e, "s", "a", 0), newTask(t, e, "s", "b", 0)
	linked := dependsOn(a.Ref(), b.Ref())
	must(e.AddEdge(ctx, writer, linked))
	must(e.UpdateSpec(ctx, writer, "s", status(skills.SpecArchived)))
	title := "renamed"
	for name, op := range map[string]func() error{
		"update task": func() error { _, err := e.UpdateTask(ctx, writer, a.ID, skills.TaskPatch{Title: &title}); return err },
		"add edge": func() error {
			_, err := e.AddEdge(ctx, writer, skills.Edge{From: b.Ref(), Relation: skills.RelPartOf, To: a.Ref()})
			return err
		},
		"remove edge": func() error { return e.RemoveEdge(ctx, writer, linked) },
	} {
		if err := op(); !errors.Is(err, skills.ErrConflict) {
			t.Errorf("%s: err = %v, want ErrConflict", name, err)
		}
	}
}

// manyTasks adds n tasks to spec "s" outside the engine, plus a depends_on
// edge from the first task to the last, and returns those two.
func manyTasks(t *testing.T, e *engine.Engine, path string, n int) (first, last skills.Ref) {
	t.Helper()
	newTask(t, e, "s", "seed", 0)
	execSQL(t, path, `WITH RECURSIVE n(i) AS (SELECT 2 UNION ALL SELECT i + 1 FROM n WHERE i < `+strconv.Itoa(n)+`)
		INSERT INTO tasks (tenant_id, spec_id, title, created_by) SELECT tenant_id, spec_id, 't' || i, 'x' FROM n, (SELECT * FROM tasks LIMIT 1);
		INSERT INTO edges (tenant_id, from_type, from_id, relation, to_type, to_id, created_by)
		SELECT tenant_id, 'task', (SELECT min(id) FROM tasks), 'depends_on', 'task', (SELECT max(id) FROM tasks), 'x' FROM tasks LIMIT 1`)
	return skills.Ref{Type: skills.NodeTask, ID: 1}, skills.Ref{Type: skills.NodeTask, ID: int64(n)}
}

const beyondBindLimit = 40000 // tasks, past SQLite's 32766 bound parameters per statement

func TestListTasksBeyondBindLimit(t *testing.T) {
	e, path := newEngine(t)
	first, _ := manyTasks(t, e, path, beyondBindLimit)
	ts := must(e.ListTasks(t.Context(), writer, skills.TaskFilter{}))
	if len(ts) != beyondBindLimit || ts[0].Ref() != first || !ts[0].Blocked || ts[1].Blocked {
		t.Fatalf("%d tasks, first %+v", len(ts), ts[0])
	}
}

func TestGraphBeyondBindLimitListsEachEdgeOnce(t *testing.T) {
	e, path := newEngine(t)
	first, last := manyTasks(t, e, path, beyondBindLimit)
	g := must(e.Graph(t.Context(), writer, "s"))
	if !slices.Equal(g.Edges, []skills.Edge{dependsOn(first, last)}) {
		t.Fatalf("edges %+v", g.Edges)
	}
}

func TestListSpecsCarriesEachSpecProgress(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	parent := newTask(t, e, "a", "parent", 0)
	done := newTask(t, e, "a", "done", parent.ID)
	newTask(t, e, "a", "open", parent.ID)
	moveTask(t, e, done.ID, skills.TaskInProgress, skills.TaskReview, skills.TaskDone)
	newTask(t, e, "b", "only", 0)
	must(e.CreateSpec(ctx, writer, skills.SpecInput{Name: "c", Title: "T"}))
	for _, s := range must(e.ListSpecs(ctx, writer, skills.SpecFilter{})) {
		want := must(e.GetSpec(ctx, writer, s.Name)).Progress
		if s.Progress == nil || !reflect.DeepEqual(*s.Progress, want) {
			t.Errorf("spec %s progress %+v, want %+v", s.Name, s.Progress, want)
		}
	}
}

func TestListSpecsMarksBlockedSpecs(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	a := must(e.CreateSpec(ctx, writer, skills.SpecInput{Name: "a", Title: "T"}))
	b := must(e.CreateSpec(ctx, writer, skills.SpecInput{Name: "b", Title: "T"}))
	must(e.AddEdge(ctx, writer, dependsOn(a.Ref(), b.Ref())))
	got := map[string]bool{}
	for _, s := range must(e.ListSpecs(ctx, writer, skills.SpecFilter{})) {
		got[s.Name] = s.Blocked
	}
	if !got["a"] || got["b"] {
		t.Errorf("blocked = %v, want only a", got)
	}
}

func TestCreateTaskTreeLinksPartOfAndDependsOn(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	ext := newTask(t, e, "s", "external", 0)
	nodes := []skills.TaskNode{
		{Key: "p1", Title: "Phase 1", Children: []skills.TaskNode{
			{Key: "a", Title: "1a"},
			{Title: "1b", DependsOn: []string{"a", ext.Ref().String()}},
		}},
		{Title: "Phase 2", DependsOn: []string{"p1"}},
	}
	got := must(e.CreateTaskTree(ctx, writer, "s", 0, nodes))
	if len(got) != 4 {
		t.Fatalf("tasks = %+v", got)
	}
	p1, a, b, p2 := got[0], got[1], got[2], got[3]
	if p1.PartOf != nil || a.PartOf == nil || *a.PartOf != p1.Ref() || *b.PartOf != p1.Ref() {
		t.Errorf("part_of: p1 %v a %v b %v", p1.PartOf, a.PartOf, b.PartOf)
	}
	if len(b.DependsOn) != 2 || !slices.Contains(b.DependsOn, a.Ref()) || !slices.Contains(b.DependsOn, ext.Ref()) || !b.Blocked || len(b.BlockedBy) != 2 {
		t.Errorf("1b = %+v", b)
	}
	if !slices.Equal(p2.DependsOn, []skills.Ref{p1.Ref()}) {
		t.Errorf("phase 2 = %+v", p2)
	}
	if read := must(e.GetTask(ctx, writer, b.ID)); !reflect.DeepEqual(read.DependsOn, b.DependsOn) || *read.PartOf != p1.Ref() {
		t.Errorf("task_get = %+v", read)
	}
}

func TestCreateTaskTreeIsAllOrNothing(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	newTask(t, e, "s", "seed", 0)
	for name, nodes := range map[string][]skills.TaskNode{
		"unknown key":   {{Title: "a", DependsOn: []string{"nope"}}},
		"missing task":  {{Title: "a", DependsOn: []string{"T-999"}}},
		"cycle":         {{Key: "a", Title: "a", DependsOn: []string{"b"}}, {Key: "b", Title: "b", DependsOn: []string{"a"}}},
		"duplicate key": {{Key: "a", Title: "a"}, {Key: "a", Title: "b"}},
	} {
		if _, err := e.CreateTaskTree(ctx, writer, "s", 0, nodes); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if ts := must(e.ListTasks(ctx, writer, skills.TaskFilter{Spec: "s"})); len(ts) != 1 {
		t.Errorf("tasks after failed trees = %d, want 1", len(ts))
	}
}

func TestImportIsIdempotentByExternalRef(t *testing.T) {
	e, _ := newEngine(t)
	ctx := t.Context()
	in := skills.SpecInput{Name: "s", Title: "S", ExternalRef: "lab:S-362"}
	first := must(e.CreateSpec(ctx, writer, in))
	again := must(e.CreateSpec(ctx, writer, skills.SpecInput{Name: "other", Title: "O", ExternalRef: "lab:S-362"}))
	if again.ID != first.ID || again.ExternalRef != "lab:S-362" {
		t.Errorf("second create = %+v, want spec %d", again, first.ID)
	}
	tree := []skills.TaskNode{
		{Key: "p", Title: "Phase", ExternalRef: "lab:T-1", Labels: []string{"k8s"}, Status: skills.TaskInProgress, Children: []skills.TaskNode{
			{Title: "Step", ExternalRef: "lab:T-2", Status: skills.TaskDone},
		}},
		{Title: "Later", ExternalRef: "lab:T-3", DependsOn: []string{"p"}},
	}
	one := must(e.CreateTaskTree(ctx, writer, "s", 0, tree))
	two := must(e.CreateTaskTree(ctx, writer, "s", 0, tree))
	if len(two) != 3 || two[0].ID != one[0].ID || two[2].ID != one[2].ID {
		t.Fatalf("re-run = %+v, want the same tasks", two)
	}
	if n := len(must(e.ListTasks(ctx, writer, skills.TaskFilter{Spec: "s"}))); n != 3 {
		t.Errorf("tasks = %d, want 3", n)
	}
	if one[0].Status != skills.TaskInProgress || one[1].Status != skills.TaskDone || !slices.Equal(one[0].Labels, []string{"k8s"}) {
		t.Errorf("imported = %+v", one[:2])
	}
	hist := must(e.History(ctx, writer, skills.HistoryFilter{Task: one[1].ID}))
	if len(hist) < 2 || hist[1].Kind != skills.EvTaskStatus || hist[1].Detail["imported"] != "true" || hist[1].Detail["to"] != "done" {
		t.Errorf("history = %+v", hist)
	}
	if got := must(e.ListTasks(ctx, writer, skills.TaskFilter{Label: "k8s"})); len(got) != 1 || got[0].ID != one[0].ID {
		t.Errorf("label filter = %+v", got)
	}
	newTask(t, e, "s2", "x", 0)
	_, err := e.CreateTask(ctx, writer, skills.TaskInput{Spec: "s2", Title: "y", ExternalRef: "lab:T-1"})
	wantErr(t, err, skills.ErrConflict)
}

func TestTaskLabelsUpdate(t *testing.T) {
	e, _ := newEngine(t)
	task := newTask(t, e, "s", "t", 0)
	labels := []string{"a", "b"}
	got := must(e.UpdateTask(t.Context(), writer, task.ID, skills.TaskPatch{Labels: &labels}))
	if !slices.Equal(got.Labels, labels) {
		t.Errorf("labels = %v", got.Labels)
	}
	bad := []string{""}
	_, err := e.UpdateTask(t.Context(), writer, task.ID, skills.TaskPatch{Labels: &bad})
	wantErr(t, err, skills.ErrInvalid)
}
