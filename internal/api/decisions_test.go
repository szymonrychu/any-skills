package api_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/szymonrychu/any-sdd/internal/api"
	"github.com/szymonrychu/any-sdd/internal/sdd"
)

// decisionSvc records the input of AddDecision.
type decisionSvc struct {
	sdd.Service
	got      sdd.DecisionInput
	decideID int64
	decide   sdd.DecideInput
}

func (d *decisionSvc) AddDecision(_ context.Context, _ sdd.Principal, _ string, in sdd.DecisionInput) (sdd.Decision, error) {
	d.got = in
	return sdd.Decision{ID: 1}, nil
}

func TestDecisionAddPassesCard(t *testing.T) {
	svc := &decisionSvc{}
	ts := newServer(t, &fake{}, func(o *api.Options) { o.Service = svc })
	body := `{"target":"s","question":"Which?","options":["a","b"],"card":42}`
	if code, out, _ := do(t, http.MethodPost, ts.URL+"/api/v1/decisions", body); code != http.StatusCreated {
		t.Fatalf("status %d: %s", code, out)
	}
	if svc.got.Card != 42 || svc.got.Recommended != -1 || svc.got.Chosen != -1 {
		t.Errorf("input = %+v, want card 42 with defaults", svc.got)
	}
}

func (d *decisionSvc) Decide(_ context.Context, _ sdd.Principal, id int64, in sdd.DecideInput) (sdd.Decision, error) {
	d.decideID, d.decide = id, in
	return sdd.Decision{ID: id}, in.Validate()
}

func TestDecisionDecideTakesChosenReplacedByOrWithdraw(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		code       int
		check      func(sdd.DecideInput) bool
	}{
		{"chosen", `{"chosen":0,"note":"n"}`, http.StatusOK, func(in sdd.DecideInput) bool { return in.Chosen != nil && *in.Chosen == 0 && in.Note == "n" }},
		{"replaced_by", `{"replaced_by":9}`, http.StatusOK, func(in sdd.DecideInput) bool { return in.Chosen == nil && in.ReplacedBy == 9 }},
		{"withdraw", `{"withdraw":true}`, http.StatusOK, func(in sdd.DecideInput) bool { return in.Chosen == nil && in.Withdraw }},
		{"no choice is refused, not option 0", `{"note":"x"}`, http.StatusBadRequest, func(in sdd.DecideInput) bool { return in.Chosen == nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := &decisionSvc{}
			ts := newServer(t, &fake{}, func(o *api.Options) { o.Service = svc })
			code, out, _ := do(t, http.MethodPost, ts.URL+"/api/v1/decisions/4/decide", tc.body)
			if code != tc.code || svc.decideID != 4 || !tc.check(svc.decide) {
				t.Errorf("status %d (want %d), id %d, input %+v: %s", code, tc.code, svc.decideID, svc.decide, out)
			}
		})
	}
}

func TestDecisionAddPassesReplaces(t *testing.T) {
	svc := &decisionSvc{}
	ts := newServer(t, &fake{}, func(o *api.Options) { o.Service = svc })
	body := `{"target":"s","question":"Which?","options":["a","b"],"replaces":11}`
	if code, out, _ := do(t, http.MethodPost, ts.URL+"/api/v1/decisions", body); code != http.StatusCreated {
		t.Fatalf("status %d: %s", code, out)
	}
	if svc.got.Replaces != 11 {
		t.Errorf("input = %+v, want replaces 11", svc.got)
	}
}
