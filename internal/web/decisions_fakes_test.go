package web_test

import (
	"context"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// The pages that show decisions list them; these fakes have none.

func (*fakeService) ListDecisions(context.Context, skills.Principal, skills.DecisionFilter) ([]skills.Decision, error) {
	return nil, nil
}

func (*editService) ListDecisions(context.Context, skills.Principal, skills.DecisionFilter) ([]skills.Decision, error) {
	return nil, nil
}

func (*docService) ListDecisions(context.Context, skills.Principal, skills.DecisionFilter) ([]skills.Decision, error) {
	return nil, nil
}
