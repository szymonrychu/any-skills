package web_test

import (
	"context"

	"github.com/szymonrychu/any-sdd/internal/sdd"
)

// The pages that show decisions list them; these fakes have none.

func (*fakeService) ListDecisions(context.Context, sdd.Principal, sdd.DecisionFilter) ([]sdd.Decision, error) {
	return nil, nil
}

func (*editService) ListDecisions(context.Context, sdd.Principal, sdd.DecisionFilter) ([]sdd.Decision, error) {
	return nil, nil
}

func (*docService) ListDecisions(context.Context, sdd.Principal, sdd.DecisionFilter) ([]sdd.Decision, error) {
	return nil, nil
}
