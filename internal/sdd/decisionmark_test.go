package sdd_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/szymonrychu/any-sdd/internal/sdd"
)

func TestSplitDecisions(t *testing.T) {
	tests := []struct {
		name string
		body string
		want []sdd.BodyPart
	}{
		{"no marker is one text part", "Plain text.\n\nMore.", []sdd.BodyPart{{Text: "Plain text.\n\nMore."}}},
		{"empty body has no parts", "", nil},
		{"marker alone on a line", "Before.\n\n[[decision:12]]\n\nAfter.", []sdd.BodyPart{
			{Text: "Before.\n\n"}, {Decision: 12}, {Text: "\nAfter."}}},
		{"marker as the whole body", "[[decision:7]]", []sdd.BodyPart{{Decision: 7}}},
		{"surrounding spaces are allowed", "  [[decision:3]]  \nx", []sdd.BodyPart{{Decision: 3}, {Text: "x"}}},
		{"marker with other text stays text", "See [[decision:12]] here.", []sdd.BodyPart{{Text: "See [[decision:12]] here."}}},
		{"marker in fenced code stays text", "```\n[[decision:12]]\n```", []sdd.BodyPart{{Text: "```\n[[decision:12]]\n```"}}},
		{"marker after a closed fence counts", "```\nx\n```\n[[decision:4]]", []sdd.BodyPart{{Text: "```\nx\n```\n"}, {Decision: 4}}},
		{"several markers", "[[decision:1]]\nmid\n[[decision:2]]", []sdd.BodyPart{{Decision: 1}, {Text: "mid\n"}, {Decision: 2}}},
		{"non numeric id stays text", "[[decision:x]]", []sdd.BodyPart{{Text: "[[decision:x]]"}}},
		{"zero id stays text", "[[decision:0]]", []sdd.BodyPart{{Text: "[[decision:0]]"}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := sdd.SplitDecisions(tc.body); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("SplitDecisions(%q) = %#v, want %#v", tc.body, got, tc.want)
			}
		})
	}
}

func TestDecisionMarker(t *testing.T) {
	if got := sdd.DecisionMarker(16); got != "[[decision:16]]" {
		t.Errorf("DecisionMarker = %q", got)
	}
}

func TestDecideInputValidate(t *testing.T) {
	one := 1
	neg := -1
	tests := []struct {
		name string
		in   sdd.DecideInput
		ok   bool
	}{
		{"choose", sdd.DecideInput{Chosen: &one, Note: "n"}, true},
		{"replace", sdd.DecideInput{ReplacedBy: 5}, true},
		{"withdraw", sdd.DecideInput{Withdraw: true}, true},
		{"nothing", sdd.DecideInput{Note: "only a note"}, false},
		{"choose and replace", sdd.DecideInput{Chosen: &one, ReplacedBy: 5}, false},
		{"choose and withdraw", sdd.DecideInput{Chosen: &one, Withdraw: true}, false},
		{"replace and withdraw", sdd.DecideInput{ReplacedBy: 5, Withdraw: true}, false},
		{"negative choice", sdd.DecideInput{Chosen: &neg}, false},
		{"negative replacement", sdd.DecideInput{ReplacedBy: -3}, false},
		{"long note", sdd.DecideInput{Chosen: &one, Note: string(make([]rune, 2001))}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.in.Validate()
			if (err == nil) != tc.ok {
				t.Errorf("Validate() = %v, want ok=%v", err, tc.ok)
			}
			if err != nil && !errors.Is(err, sdd.ErrInvalid) {
				t.Errorf("error %v is not ErrInvalid", err)
			}
		})
	}
}

func TestDecisionOpenIsFalseOnceRetired(t *testing.T) {
	tests := []struct {
		name string
		d    sdd.Decision
		open bool
	}{
		{"fresh", sdd.Decision{Chosen: -1}, true},
		{"chosen", sdd.Decision{Chosen: 0}, false},
		{"replaced", sdd.Decision{Chosen: -1, ReplacedBy: 4}, false},
		{"withdrawn", sdd.Decision{Chosen: -1, Withdrawn: true}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.d.Open(); got != tc.open {
				t.Errorf("Open() = %v, want %v", got, tc.open)
			}
		})
	}
}

func TestResolveDecisionFollowsReplacements(t *testing.T) {
	by := map[int64]sdd.Decision{
		11: {ID: 11, Chosen: -1, ReplacedBy: 15},
		12: {ID: 12, Chosen: -1, ReplacedBy: 15},
		15: {ID: 15, Chosen: -1, ReplacedBy: 18},
		18: {ID: 18, Chosen: -1},
		20: {ID: 20, Chosen: -1, Withdrawn: true},
		40: {ID: 40, Chosen: -1, ReplacedBy: 42},
		41: {ID: 41, Chosen: -1, ReplacedBy: 42},
		42: {ID: 42, Chosen: -1},
		30: {ID: 30, Chosen: -1, ReplacedBy: 31},
		31: {ID: 31, Chosen: -1, ReplacedBy: 30}, // a loop the engine refuses; resolution must still end
	}
	tests := []struct {
		name         string
		id           int64
		want         int64
		wantReplaces []int64
		ok           bool
	}{
		{"current stays", 18, 18, []int64{15}, true},
		{"old marker shows the newest", 11, 18, []int64{15}, true},
		{"one replaces two", 40, 42, []int64{40, 41}, true},
		{"withdrawn is shown as it is", 20, 20, nil, true},
		{"unknown", 99, 0, nil, false},
		{"loop ends", 30, 0, nil, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d, replaces, ok := sdd.ResolveDecision(by, tc.id)
			if ok != tc.ok || (ok && d.ID != tc.want) || !reflect.DeepEqual(replaces, tc.wantReplaces) {
				t.Errorf("ResolveDecision(%d) = %d %v %v, want %d %v %v", tc.id, d.ID, replaces, ok, tc.want, tc.wantReplaces, tc.ok)
			}
		})
	}
}

func TestOpenFence(t *testing.T) {
	tests := []struct{ name, body, want string }{
		{"none", "text", ""},
		{"closed", "```\nx\n```", ""},
		{"open backticks", "a\n```go\nx", "```"},
		{"open longer tildes", "~~~~\nx", "~~~~"},
		{"inner shorter fence does not close", "````\n```\nx", "````"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := sdd.OpenFence(tc.body); got != tc.want {
				t.Errorf("OpenFence(%q) = %q, want %q", tc.body, got, tc.want)
			}
		})
	}
}
