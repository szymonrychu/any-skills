package api_test

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/skills/skillstest"
)

func TestClosureRoute(t *testing.T) {
	var asked []string
	f := &skillstest.Fake{ClosureFunc: func(_ context.Context, _ skills.Principal, names []string) (skills.Closure, error) {
		asked = names
		if names[0] == "b" {
			return skills.Closure{}, &skills.UnpublishedDependencyError{Names: []string{"c"}}
		}
		return skills.Closure{Skills: []skills.ClosureSkill{
			{Name: "b", Category: "git", Version: 2, Artifact: "reg/b@sha256:b", ArtifactPath: "b", RequiredBy: []string{"a"}, Tools: []string{"any-agents/t1"}},
			{Name: "a", Category: "git", Version: 1, Requested: true, RequiredBy: []string{}},
		}}, nil
	}}
	ts := fakeServer(t, f)

	code, body := request(t, "GET", ts.URL+"/api/v1/closure?skill=a&skill=x", "", "", nil)
	if code != 200 || !reflect.DeepEqual(asked, []string{"a", "x"}) {
		t.Fatalf("closure = %d %s, asked %v", code, body, asked)
	}
	if !strings.HasPrefix(body, `{"skills":[{"name":"b","category":"git","version":2,"artifact":"reg/b@sha256:b","artifact_path":"b","requested":false,"required_by":["a"],"tools":["any-agents/t1"]},{"name":"a"`) {
		t.Errorf("body = %s", body)
	}

	code, body = request(t, "GET", ts.URL+"/api/v1/closure?skill=b", "", "", nil)
	if code != 422 || !strings.Contains(body, "c") || !strings.Contains(body, `"names":["c"]`) {
		t.Errorf("unpublished = %d %s", code, body)
	}

	if code, body = request(t, "GET", ts.URL+"/api/v1/closure", "", "", nil); code != 400 {
		t.Errorf("no skill = %d %s", code, body)
	}
}
