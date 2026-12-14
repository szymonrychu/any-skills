package skills

import (
	"errors"
	"strings"
	"testing"
)

func TestSpecTransition(t *testing.T) {
	allowed := map[[2]SpecStatus]bool{
		{SpecDraft, SpecReview}:        true,
		{SpecReview, SpecDraft}:        true,
		{SpecApproved, SpecInProgress}: true,
		{SpecInProgress, SpecDone}:     true,
		{SpecDone, SpecInProgress}:     true,
	}
	for _, from := range specStatuses {
		allowed[[2]SpecStatus{from, SpecArchived}] = from != SpecArchived
	}
	for _, from := range specStatuses {
		for _, to := range specStatuses {
			err := SpecTransition(from, to)
			if allowed[[2]SpecStatus{from, to}] {
				if err != nil {
					t.Errorf("%s -> %s: unexpected %v", from, to, err)
				}
			} else if !errors.Is(err, ErrConflict) {
				t.Errorf("%s -> %s: want ErrConflict, got %v", from, to, err)
			}
		}
	}
	if err := SpecTransition(SpecReview, SpecApproved); !errors.Is(err, ErrConflict) || !strings.Contains(err.Error(), "use approve") {
		t.Errorf("review->approved: %v", err)
	}
	if err := SpecTransition("bogus", SpecDraft); !errors.Is(err, ErrInvalid) {
		t.Errorf("unknown from: %v", err)
	}
	if err := SpecTransition(SpecDraft, "bogus"); !errors.Is(err, ErrInvalid) {
		t.Errorf("unknown to: %v", err)
	}
}

func TestTaskTransition(t *testing.T) {
	allowed := map[[2]TaskStatus]bool{
		{TaskTodo, TaskInProgress}:    true,
		{TaskTodo, TaskDropped}:       true,
		{TaskInProgress, TaskReview}:  true,
		{TaskInProgress, TaskTodo}:    true,
		{TaskInProgress, TaskDropped}: true,
		{TaskReview, TaskDone}:        true,
		{TaskReview, TaskInProgress}:  true,
		{TaskDone, TaskTodo}:          true,
		{TaskDropped, TaskTodo}:       true,
	}
	for _, from := range taskStatuses {
		for _, to := range taskStatuses {
			err := TaskTransition(from, to)
			if allowed[[2]TaskStatus{from, to}] {
				if err != nil {
					t.Errorf("%s -> %s: unexpected %v", from, to, err)
				}
			} else if !errors.Is(err, ErrConflict) {
				t.Errorf("%s -> %s: want ErrConflict, got %v", from, to, err)
			}
		}
	}
	if err := TaskTransition("bogus", TaskTodo); !errors.Is(err, ErrInvalid) {
		t.Errorf("unknown status: %v", err)
	}
}

func TestValidateInputs(t *testing.T) {
	long := func(n int) string { return strings.Repeat("a", n) }
	items := func(n int) []string { return make([]string, n) }
	fill := func(n int) []string {
		s := make([]string, n)
		for i := range s {
			s[i] = "x"
		}
		return s
	}
	make500 := func(n int) []CardNode {
		root := CardNode{Title: "r"}
		for i := 1; i < n; i++ {
			root.Children = append(root.Children, CardNode{Title: "c"})
		}
		return []CardNode{root}
	}
	ok := &ImplPlan{Goal: "g"}
	n1, n2 := Ref{NodeTask, 1}, Ref{NodeTask, 2}
	s1 := Ref{NodeSpec, 1}
	tests := []struct {
		name string
		err  error
		ok   bool
	}{
		{"spec ok", SpecInput{Name: "a-b1", Title: "t", Labels: []string{"x"}}.Validate(), true},
		{"spec name upper", SpecInput{Name: "A", Title: "t"}.Validate(), false},
		{"spec name leading dash", SpecInput{Name: "-a", Title: "t"}.Validate(), false},
		{"spec name 81", SpecInput{Name: long(81), Title: "t"}.Validate(), false},
		{"spec name 80", SpecInput{Name: long(80), Title: "t"}.Validate(), true},
		{"spec title empty", SpecInput{Name: "a"}.Validate(), false},
		{"spec title 201", SpecInput{Name: "a", Title: long(201)}.Validate(), false},
		{"spec 21 labels", SpecInput{Name: "a", Title: "t", Labels: fill(21)}.Validate(), false},
		{"spec empty label", SpecInput{Name: "a", Title: "t", Labels: items(1)}.Validate(), false},
		{"spec label 51", SpecInput{Name: "a", Title: "t", Labels: []string{long(51)}}.Validate(), false},
		{"doc plan ok", DocInput{Kind: DocPlan, Body: "b"}.Validate(), true},
		{"doc unknown kind", DocInput{Kind: "spec"}.Validate(), false},
		{"doc body too big", DocInput{Kind: DocPlan, Body: long(MaxBody + 1)}.Validate(), false},
		{"doc note 501", DocInput{Kind: DocPlan, Note: long(501)}.Validate(), false},
		{"doc research topic", DocInput{Kind: DocResearch, Topic: "t"}.Validate(), true},
		{"doc topic on plan", DocInput{Kind: DocPlan, Topic: "t"}.Validate(), false},
		{"doc topic 201", DocInput{Kind: DocResearch, Topic: long(201)}.Validate(), false},
		{"impl_plan missing", DocInput{Kind: DocImplPlan}.Validate(), false},
		{"impl_plan ok", DocInput{Kind: DocImplPlan, ImplPlan: ok}.Validate(), true},
		{"impl_plan on plan", DocInput{Kind: DocPlan, ImplPlan: ok}.Validate(), false},
		{"impl_plan goal empty", DocInput{Kind: DocImplPlan, ImplPlan: &ImplPlan{}}.Validate(), false},
		{"impl_plan goal 501", DocInput{Kind: DocImplPlan, ImplPlan: &ImplPlan{Goal: long(501)}}.Validate(), false},
		{"impl_plan arch 4001", DocInput{Kind: DocImplPlan, ImplPlan: &ImplPlan{Goal: "g", Architecture: long(4001)}}.Validate(), false},
		{"impl_plan stack 501", DocInput{Kind: DocImplPlan, ImplPlan: &ImplPlan{Goal: "g", TechStack: long(501)}}.Validate(), false},
		{"impl_plan 51 constraints", DocInput{Kind: DocImplPlan, ImplPlan: &ImplPlan{Goal: "g", Constraints: fill(51)}}.Validate(), false},
		{"impl_plan empty focus item", DocInput{Kind: DocImplPlan, ImplPlan: &ImplPlan{Goal: "g", ReviewFocus: items(1)}}.Validate(), false},
		{"impl_plan 50 items", DocInput{Kind: DocImplPlan, ImplPlan: &ImplPlan{Goal: "g", Constraints: fill(50), ReviewFocus: fill(50)}}.Validate(), true},
		{"card ok", CardInput{Kind: DocPlan, Title: "t"}.Validate(), true},
		{"card research topic", CardInput{Kind: DocResearch, Topic: "x", Title: "t"}.Validate(), true},
		{"card unknown kind", CardInput{Kind: "spec", Title: "t"}.Validate(), false},
		{"card topic on plan", CardInput{Kind: DocPlan, Topic: "x", Title: "t"}.Validate(), false},
		{"card topic 201", CardInput{Kind: DocResearch, Topic: long(201), Title: "t"}.Validate(), false},
		{"card title empty", CardInput{Kind: DocPlan}.Validate(), false},
		{"card title 200", CardInput{Kind: DocPlan, Title: long(200)}.Validate(), true},
		{"card title 201", CardInput{Kind: DocPlan, Title: long(201)}.Validate(), false},
		{"card title with newline", CardInput{Kind: DocPlan, Title: "a\nb"}.Validate(), false},
		{"card title with carriage return", CardPatch{Title: new("a\rb")}.Validate(), false},
		{"card body too big", CardInput{Kind: DocPlan, Title: "t", Body: long(MaxBody + 1)}.Validate(), false},
		{"card negative position", CardInput{Kind: DocPlan, Title: "t", Position: -1}.Validate(), false},
		{"card patch empty", CardPatch{}.Validate(), false},
		{"card patch title empty", CardPatch{Title: new(string)}.Validate(), false},
		{"card patch body", CardPatch{Body: new(string)}.Validate(), true},
		{"card tree ok", ValidateCardTree([]CardNode{{Title: "a", Children: []CardNode{{Title: "b"}}}}), true},
		{"card tree empty", ValidateCardTree(nil), false},
		{"card tree bad title", ValidateCardTree([]CardNode{{Title: "a", Children: []CardNode{{}}}}), false},
		{"card tree 500", ValidateCardTree(make500(500)), true},
		{"card tree 501", ValidateCardTree(make500(501)), false},
		{"task ok default kind", TaskInput{Title: "t"}.Validate(), true},
		{"task blocker", TaskInput{Title: "t", Kind: KindBlocker}.Validate(), true},
		{"task unknown kind", TaskInput{Title: "t", Kind: "epic"}.Validate(), false},
		{"task title empty", TaskInput{}.Validate(), false},
		{"task title 201", TaskInput{Title: long(201)}.Validate(), false},
		{"task body too big", TaskInput{Title: "t", Body: long(MaxBody + 1)}.Validate(), false},
		{"edge depends_on spec to task", Edge{s1, RelDependsOn, n1}.Validate(), true},
		{"edge part_of task task", Edge{n1, RelPartOf, n2}.Validate(), true},
		{"edge part_of spec", Edge{n1, RelPartOf, s1}.Validate(), false},
		{"edge unknown relation", Edge{n1, "blocks", n2}.Validate(), false},
		{"edge self", Edge{n1, RelDependsOn, n1}.Validate(), false},
		{"edge bad ref", Edge{Ref{}, RelDependsOn, n1}.Validate(), false},
	}
	for _, tc := range tests {
		if tc.ok && tc.err != nil {
			t.Errorf("%s: unexpected %v", tc.name, tc.err)
		}
		if !tc.ok && !errors.Is(tc.err, ErrInvalid) {
			t.Errorf("%s: want ErrInvalid, got %v", tc.name, tc.err)
		}
	}
}

func TestValidDocKind(t *testing.T) {
	for k, ok := range map[DocKind]bool{
		"plan": true, "impl_plan": true, "adr": true, "run-book_2": true,
		"": false, "a": false, "Adr": false, "2adr": false, "adr/x": false, "index": false, "tasks": false,
		"impl-plan": false, "research-x": false, DocKind(strings.Repeat("a", 41)): false,
	} {
		if err := ValidDocKind(k); (err == nil) != ok {
			t.Errorf("ValidDocKind(%q) = %v, want ok %v", k, err, ok)
		}
	}
}
