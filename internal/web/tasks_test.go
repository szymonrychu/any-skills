package web_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/web"
)

type taskService struct {
	fakeService
	filter  skills.TaskFilter
	created skills.TaskInput
	patch   skills.TaskPatch
	edge    skills.Edge
	removed bool
	err     error
}

func (f *taskService) ListTasks(_ context.Context, _ skills.Principal, flt skills.TaskFilter) ([]skills.Task, error) {
	f.filter = flt
	return []skills.Task{{ID: 7, Spec: "alpha", Title: "Do <i>it</i>", Status: skills.TaskTodo, Assignee: "ann", Blocked: true}}, nil
}

func (f *taskService) CreateTask(_ context.Context, _ skills.Principal, in skills.TaskInput) (skills.Task, error) {
	f.created = in
	return skills.Task{ID: 8}, f.err
}

func (f *taskService) GetTask(_ context.Context, _ skills.Principal, id skills.TaskID) (skills.Task, error) {
	return skills.Task{ID: id, Spec: "alpha", Title: "Do it", Kind: skills.KindTask, Status: skills.TaskInProgress}, nil
}

func (f *taskService) UpdateTask(_ context.Context, _ skills.Principal, id skills.TaskID, p skills.TaskPatch) (skills.Task, error) {
	f.patch = p
	return skills.Task{ID: id}, f.err
}

func (f *taskService) Graph(context.Context, skills.Principal, string) (skills.Graph, error) {
	t7, t9 := skills.Ref{Type: skills.NodeTask, ID: 7}, skills.Ref{Type: skills.NodeTask, ID: 9}
	return skills.Graph{
		Nodes: []skills.Node{{Ref: t7, Title: "Do it"}, {Ref: t9, Title: "Other", Status: "todo"}},
		Edges: []skills.Edge{{From: t7, Relation: skills.RelDependsOn, To: t9}, {From: t9, Relation: skills.RelPartOf, To: t7}},
	}, nil
}

func (f *taskService) AddEdge(_ context.Context, _ skills.Principal, e skills.Edge) (skills.Edge, error) {
	f.edge = e
	return e, f.err
}

func (f *taskService) RemoveEdge(_ context.Context, _ skills.Principal, e skills.Edge) error {
	f.edge, f.removed = e, true
	return nil
}

// postTask sends a form with a matching CSRF cookie and field unless csrf is empty.
func postTask(t *testing.T, base, path, csrf string, form url.Values) (*http.Response, string) {
	t.Helper()
	if csrf != "" {
		form.Set("csrf", csrf)
	}
	req, _ := http.NewRequest(http.MethodPost, base+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if csrf != "" {
		req.AddCookie(&http.Cookie{Name: "anyskills_csrf", Value: "tok"})
	}
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func TestTaskListFilters(t *testing.T) {
	f := &taskService{}
	base := start(t, f, local())
	_, body := get(t, base+"/tasks?spec=alpha&status=todo&assignee=ann&blocked=yes")
	if f.filter.Spec != "alpha" || f.filter.Status != skills.TaskTodo || f.filter.Assignee != "ann" || f.filter.Blocked == nil || !*f.filter.Blocked {
		t.Errorf("filter %+v", f.filter)
	}
	wantAll(t, body, `<a href="/tasks/7">T-7</a>`, "Do &lt;i&gt;it&lt;/i&gt;", "blocked")
	get(t, base+"/tasks?blocked=no")
	if f.filter.Blocked == nil || *f.filter.Blocked {
		t.Errorf("blocked=no gave %v", f.filter.Blocked)
	}
	get(t, base+"/tasks")
	if f.filter.Blocked != nil {
		t.Errorf("no blocked param gave %v", *f.filter.Blocked)
	}
}

func TestCreateTaskWithPartOf(t *testing.T) {
	f := &taskService{}
	base := start(t, f, local())
	_, form := get(t, base+"/tasks/new?spec=alpha")
	wantAll(t, form, `value="alpha"`, `name="csrf"`)
	resp, _ := postTask(t, base, "/tasks", "tok", url.Values{"spec": {"alpha"}, "title": {"x"}, "part_of": {"T-5"}, "kind": {"blocker"}})
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/tasks/8" {
		t.Fatalf("create = %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	if f.created.PartOf != 5 || f.created.Spec != "alpha" || f.created.Kind != skills.KindBlocker {
		t.Errorf("input %+v", f.created)
	}
	if resp, _ := postTask(t, base, "/tasks", "tok", url.Values{"spec": {"alpha"}, "title": {"x"}, "part_of": {"nope"}}); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("bad part_of = %d, want 400", resp.StatusCode)
	}
}

func TestEditTaskUpdatesFields(t *testing.T) {
	f := &taskService{}
	base := start(t, f, local())
	if _, body := get(t, base+"/tasks/7/edit"); !strings.Contains(body, `action="/tasks/7"`) {
		t.Errorf("edit form:\n%s", body)
	}
	postTask(t, base, "/tasks/7", "tok", url.Values{"title": {"new"}, "body": {"b"}, "assignee": {"bob"}})
	if f.patch.Title == nil || *f.patch.Title != "new" || *f.patch.Assignee != "bob" || f.patch.Status != nil {
		t.Errorf("patch %+v", f.patch)
	}
}

func TestTaskStatusButtonsOnlyAllowedTargets(t *testing.T) {
	f := &taskService{}
	base := start(t, f, local())
	_, body := get(t, base+"/tasks/7")
	for _, to := range []skills.TaskStatus{skills.TaskTodo, skills.TaskInProgress, skills.TaskReview, skills.TaskDone, skills.TaskDropped} {
		has := strings.Contains(body, `name="status" value="`+string(to)+`"`)
		if want := skills.TaskTransition(skills.TaskInProgress, to) == nil; has != want {
			t.Errorf("button %s present=%v, want %v", to, has, want)
		}
	}
	postTask(t, base, "/tasks/7/status", "tok", url.Values{"status": {"review"}})
	if f.patch.Status == nil || *f.patch.Status != skills.TaskReview {
		t.Errorf("patch %+v", f.patch)
	}
	f.err = skills.ErrConflict
	if resp, body := postTask(t, base, "/tasks/7/status", "tok", url.Values{"status": {"todo"}}); resp.StatusCode != http.StatusConflict || !strings.Contains(body, "conflict") {
		t.Errorf("refused move = %d %q", resp.StatusCode, body)
	}
}

func TestEdgeAddAndRemove(t *testing.T) {
	f := &taskService{}
	base := start(t, f, local())
	_, body := get(t, base+"/tasks/7")
	wantAll(t, body, `action="/edges/delete"`, `value="T-9"`, `href="/tasks/9"`, `action="/edges"`)
	form := url.Values{"from": {"T-7"}, "relation": {"depends_on"}, "to": {"T-9"}, "back": {"/tasks/7"}}
	resp, _ := postTask(t, base, "/edges", "tok", form)
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/tasks/7" || f.edge.To.ID != 9 || f.removed {
		t.Fatalf("add = %d %q %+v", resp.StatusCode, resp.Header.Get("Location"), f.edge)
	}
	form.Set("back", "//evil.example")
	resp, _ = postTask(t, base, "/edges/delete", "tok", form)
	if !f.removed || resp.Header.Get("Location") != "/specs" {
		t.Errorf("remove = removed %v, location %q (off-site back must fall back)", f.removed, resp.Header.Get("Location"))
	}
	if resp, _ := postTask(t, base, "/edges", "tok", url.Values{"from": {"x"}, "relation": {"depends_on"}, "to": {"T-9"}}); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("bad ref = %d, want 400", resp.StatusCode)
	}
}

func TestTaskPostsWithoutCSRFRejected(t *testing.T) {
	f := &taskService{}
	base := start(t, f, local())
	for _, path := range []string{"/tasks", "/tasks/7", "/tasks/7/status", "/edges", "/edges/delete"} {
		form := url.Values{"from": {"T-7"}, "to": {"T-9"}, "status": {"done"}, "title": {"x"}}
		if resp, _ := postTask(t, base, path, "", form); resp.StatusCode != http.StatusForbidden {
			t.Errorf("POST %s without token = %d, want 403", path, resp.StatusCode)
		}
		form.Set("csrf", "other")
		req, _ := http.NewRequest(http.MethodPost, base+path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(&http.Cookie{Name: "anyskills_csrf", Value: "tok"})
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("POST %s with wrong token = %d, want 403", path, resp.StatusCode)
		}
	}
	if f.created.Title != "" || f.patch.Status != nil || f.edge.Relation != "" {
		t.Errorf("service called despite CSRF rejection")
	}
}

func TestBackOnlyAllowsLocalPaths(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"/\\evil", "/specs"}, {"/\t/evil.example.com", "/specs"}, {"/%2f/x", "/specs"}, {"http://x", "/specs"},
		{"//x", "/specs"}, {"", "/specs"}, {"/tasks/3", "/tasks/3"}, {"/a\x7f", "/specs"},
	} {
		r := httptest.NewRequest(http.MethodPost, "/edges", strings.NewReader(url.Values{"back": {tc.in}}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if got := web.Back(r, "/specs"); got != tc.want {
			t.Errorf("back(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
