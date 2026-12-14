package skills

import (
	"reflect"
	"slices"
	"testing"
)

func tk(id int64) Ref { return Ref{NodeTask, id} }
func sp(id int64) Ref { return Ref{NodeSpec, id} }

func TestBlockedByIgnoresSatisfied(t *testing.T) {
	edges := []Edge{
		{tk(1), RelDependsOn, tk(2)}, // todo: blocks
		{tk(1), RelDependsOn, tk(3)}, // done
		{tk(1), RelDependsOn, tk(4)}, // dropped
		{tk(1), RelDependsOn, sp(5)}, // archived
		{tk(1), RelDependsOn, sp(6)}, // done
		{tk(1), RelDependsOn, sp(7)}, // in_progress: blocks
		{tk(8), RelPartOf, tk(2)},    // part_of never blocks
		{tk(9), RelDependsOn, tk(3)}, // fully satisfied
	}
	status := map[Ref]string{tk(2): "todo", tk(3): "done", tk(4): "dropped", sp(5): "archived", sp(6): "done", sp(7): "in_progress", tk(8): "todo"}
	got := BlockedBy(edges, status)
	want := map[Ref][]Ref{tk(1): {tk(2), sp(7)}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v want %v", got, want)
	}
}

func TestRollupCountsLeavesExcludingDropped(t *testing.T) {
	mk := func(id TaskID, s TaskStatus) Task { return Task{ID: id, Status: s} }
	// 1 -> (2 -> (4 done, 5 todo, 6 dropped), 3 done); 7 standalone todo
	tasks := []Task{mk(1, TaskTodo), mk(2, TaskInProgress), mk(3, TaskDone), mk(4, TaskDone), mk(5, TaskTodo), mk(6, TaskDropped), mk(7, TaskTodo)}
	edges := []Edge{
		{tk(2), RelPartOf, tk(1)}, {tk(3), RelPartOf, tk(1)},
		{tk(4), RelPartOf, tk(2)}, {tk(5), RelPartOf, tk(2)}, {tk(6), RelPartOf, tk(2)},
		{tk(5), RelDependsOn, tk(7)}, // ignored for structure
	}
	blocked := map[Ref][]Ref{tk(5): {tk(7)}}
	spec, per := Rollup(tasks, edges, blocked)
	if spec.Done != 2 || spec.Total != 4 || spec.Percent != 50 {
		t.Errorf("spec %+v", spec)
	}
	if spec.ByStatus[TaskDone] != 2 || spec.ByStatus[TaskTodo] != 3 || spec.ByStatus[TaskDropped] != 1 {
		t.Errorf("by status %v", spec.ByStatus)
	}
	if !reflect.DeepEqual(spec.Blocked, []Ref{tk(5)}) {
		t.Errorf("blocked %v", spec.Blocked)
	}
	if p := per[1]; p.Done != 2 || p.Total != 3 || p.Percent != 66 {
		t.Errorf("task 1 %+v", p)
	}
	if p := per[2]; p.Done != 1 || p.Total != 2 || p.Percent != 50 {
		t.Errorf("task 2 %+v", p)
	}
	if p := per[3]; p.Done != 1 || p.Total != 1 || p.Percent != 100 {
		t.Errorf("leaf counts itself: %+v", p)
	}
	if p := per[6]; p.Total != 0 || p.Percent != 0 {
		t.Errorf("dropped leaf: %+v", p)
	}
	if empty, _ := Rollup(nil, nil, nil); empty.Total != 0 || empty.Percent != 0 {
		t.Errorf("empty %+v", empty)
	}
}

func TestHasCycleDetectsIndirectCycle(t *testing.T) {
	edges := []Edge{{tk(1), RelDependsOn, tk(2)}, {tk(2), RelDependsOn, tk(3)}, {tk(5), RelPartOf, tk(4)}}
	tests := []struct {
		name string
		e    Edge
		want bool
	}{
		{"indirect closes", Edge{tk(3), RelDependsOn, tk(1)}, true},
		{"direct closes", Edge{tk(2), RelDependsOn, tk(1)}, true},
		{"self", Edge{tk(3), RelDependsOn, tk(3)}, true},
		{"forward is fine", Edge{tk(1), RelDependsOn, tk(3)}, false},
		{"other relation ignored", Edge{tk(3), RelPartOf, tk(1)}, false},
		{"part_of cycle", Edge{tk(4), RelPartOf, tk(5)}, true},
		{"depends_on not confused by part_of", Edge{tk(4), RelDependsOn, tk(5)}, false},
	}
	for _, tc := range tests {
		if got := HasCycle(edges, tc.e); got != tc.want {
			t.Errorf("%s: got %v", tc.name, got)
		}
	}
}

func TestMermaidEscapesLabels(t *testing.T) {
	g := Graph{
		Nodes: []Node{
			{Ref: sp(12), Title: `Say "hi"`, Status: "in_progress"},
			{Ref: tk(34), Title: "line\none", Status: "todo"},
			{Ref: tk(35), Title: "child", Status: "done"},
		},
		Edges: []Edge{{tk(34), RelPartOf, sp(12)}, {tk(35), RelDependsOn, tk(34)}},
	}
	want := "flowchart TD\n" +
		"  S12[\"S-12 Say #quot;hi#quot; [in_progress]\"]\n" +
		"  T34[\"T-34 line one [todo]\"]\n" +
		"  T35[\"T-35 child [done]\"]\n" +
		"  T34 -->|part_of| S12\n" +
		"  T35 -->|depends_on| T34\n" +
		"  S12 --- T35\n"
	if got := Mermaid(g); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestContainsLinksTheSpecToTopLevelTasks(t *testing.T) {
	g := Graph{
		Nodes: []Node{
			{Ref: sp(1)}, {Ref: tk(2)}, {Ref: tk(3)}, {Ref: tk(4), External: true}, {Ref: sp(9), External: true},
		},
		Edges: []Edge{{tk(3), RelPartOf, tk(2)}, {tk(2), RelDependsOn, tk(4)}},
	}
	want := []Edge{{sp(1), RelContains, tk(2)}}
	if got := Contains(g); !slices.Equal(got, want) {
		t.Errorf("Contains = %+v, want %+v", got, want)
	}
}
