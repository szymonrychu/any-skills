package api_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/szymonrychu/any-skills/internal/api"
	"github.com/szymonrychu/any-skills/internal/skills"
)

// fake records the last call as "Method arg ..." and returns err.
type fake struct {
	skills.Service // card methods are not exercised here
	calls       []string
	err         error
}

func (f *fake) rec(name string, args ...any) error {
	f.calls = append(f.calls, strings.TrimSpace(name+" "+fmt.Sprint(args...)))
	return f.err
}

func (f *fake) Whoami(_ context.Context, p skills.Principal) (skills.Principal, error) {
	return p, f.rec("Whoami")
}
func (f *fake) CreateSpec(_ context.Context, _ skills.Principal, in skills.SpecInput) (skills.Spec, error) {
	return skills.Spec{Name: in.Name}, f.rec("CreateSpec", in.Name, in.Title)
}
func (f *fake) ListSpecs(_ context.Context, _ skills.Principal, fl skills.SpecFilter) ([]skills.Spec, error) {
	return nil, f.rec("ListSpecs", fl.Status, "/", fl.Label)
}
func (f *fake) GetSpec(_ context.Context, _ skills.Principal, s string) (skills.SpecView, error) {
	return skills.SpecView{}, f.rec("GetSpec", s)
}
func (f *fake) UpdateSpec(_ context.Context, _ skills.Principal, s string, pa skills.SpecPatch) (skills.Spec, error) {
	return skills.Spec{}, f.rec("UpdateSpec", s, "/", *pa.Status)
}
func (f *fake) PutDoc(_ context.Context, _ skills.Principal, s string, in skills.DocInput) (skills.Document, error) {
	return skills.Document{}, f.rec("PutDoc", s, "/", in.Kind, "/", in.Body)
}
func (f *fake) GetDoc(_ context.Context, _ skills.Principal, s string, k skills.DocKind, v int) (skills.Document, error) {
	return skills.Document{}, f.rec("GetDoc", s, "/", k, "/", v)
}
func (f *fake) ListDocs(_ context.Context, _ skills.Principal, s string, k skills.DocKind) ([]skills.DocMeta, error) {
	return nil, f.rec("ListDocs", s, "/", k)
}
func (f *fake) Approve(_ context.Context, _ skills.Principal, s string, in skills.ApprovalInput) (skills.Approval, error) {
	return skills.Approval{}, f.rec("Approve", s, "/", in.Verdict)
}
func (f *fake) ListApprovals(_ context.Context, _ skills.Principal, s string) ([]skills.Approval, error) {
	return nil, f.rec("ListApprovals", s)
}
func (f *fake) CreateTask(_ context.Context, _ skills.Principal, in skills.TaskInput) (skills.Task, error) {
	return skills.Task{}, f.rec("CreateTask", in.Spec, "/", in.Title)
}
func (f *fake) GetTask(_ context.Context, _ skills.Principal, id skills.TaskID) (skills.Task, error) {
	return skills.Task{}, f.rec("GetTask", id)
}
func (f *fake) UpdateTask(_ context.Context, _ skills.Principal, id skills.TaskID, pa skills.TaskPatch) (skills.Task, error) {
	return skills.Task{}, f.rec("UpdateTask", id, "/", *pa.Status)
}
func (f *fake) ListTasks(_ context.Context, _ skills.Principal, fl skills.TaskFilter) ([]skills.Task, error) {
	blocked := "any"
	if fl.Blocked != nil {
		blocked = fmt.Sprint(*fl.Blocked)
	}
	return nil, f.rec("ListTasks", fl.Spec, "/", fl.Status, "/", fl.Assignee, "/", blocked)
}
func (f *fake) AddEdge(_ context.Context, _ skills.Principal, e skills.Edge) (skills.Edge, error) {
	return e, f.rec("AddEdge", e.From, e.Relation, e.To)
}
func (f *fake) RemoveEdge(_ context.Context, _ skills.Principal, e skills.Edge) error {
	return f.rec("RemoveEdge", e.From, e.Relation, e.To)
}
func (f *fake) Graph(_ context.Context, _ skills.Principal, s string) (skills.Graph, error) {
	return skills.Graph{}, f.rec("Graph", s)
}
func (f *fake) History(_ context.Context, _ skills.Principal, fl skills.HistoryFilter) ([]skills.Event, error) {
	return nil, f.rec("History", fl.Spec, "/", fl.Task, "/", fl.After, "/", fl.Limit)
}

func (f *fake) DeleteCard(_ context.Context, _ skills.Principal, s string, id int) error {
	return f.rec("DeleteCard", s+"/", id)
}

var local = skills.Principal{Subject: "me", Admin: true}

func newServer(t *testing.T, f *fake, mod func(*api.Options)) *httptest.Server {
	t.Helper()
	o := api.Options{Service: f, Auth: api.Local(local)}
	if mod != nil {
		mod(&o)
	}
	ts := httptest.NewServer(api.New(o).Handler())
	t.Cleanup(ts.Close)
	return ts
}

func do(t *testing.T, method, url, body string) (int, string, http.Header) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b), resp.Header
}

func TestRoutesCallService(t *testing.T) {
	for _, tc := range []struct {
		method, path, body string
		code               int
		call               string
	}{
		{"GET", "/api/v1/whoami", "", 200, "Whoami"},
		{"GET", "/api/v1/specs?status=draft&label=x", "", 200, "ListSpecs draft/x"},
		{"POST", "/api/v1/specs", `{"name":"a","title":"A"}`, 201, "CreateSpec aA"},
		{"GET", "/api/v1/specs/S-1", "", 200, "GetSpec S-1"},
		{"PATCH", "/api/v1/specs/a", `{"status":"review"}`, 200, "UpdateSpec a/review"},
		{"GET", "/api/v1/specs/a/docs/plan?version=3", "", 200, "GetDoc a/plan/3"},
		{"GET", "/api/v1/specs/a/docs/plan", "", 200, "GetDoc a/plan/0"},
		{"GET", "/api/v1/specs/a/docs/plan/versions", "", 200, "ListDocs a/plan"},
		{"POST", "/api/v1/specs/a/docs/retro", `{"body":"b"}`, 201, "PutDoc a/retro/b"},
		{"GET", "/api/v1/specs/a/approvals", "", 200, "ListApprovals a"},
		{"POST", "/api/v1/specs/a/approvals", `{"verdict":"approve"}`, 201, "Approve a/approve"},
		{"GET", "/api/v1/specs/a/graph", "", 200, "Graph a"},
		{"GET", "/api/v1/tasks?spec=a&status=todo&assignee=bob&blocked=true", "", 200, "ListTasks a/todo/bob/true"},
		{"GET", "/api/v1/tasks", "", 200, "ListTasks ///any"},
		{"POST", "/api/v1/tasks", `{"spec":"a","title":"t"}`, 201, "CreateTask a/t"},
		{"GET", "/api/v1/tasks/T-34", "", 200, "GetTask 34"},
		{"PATCH", "/api/v1/tasks/34", `{"status":"done"}`, 200, "UpdateTask 34/done"},
		{"POST", "/api/v1/edges", `{"from":"T-1","relation":"depends_on","to":"T-2"}`, 201, "AddEdge T-1depends_onT-2"},
		{"DELETE", "/api/v1/edges?from=T-1&relation=depends_on&to=T-2", "", 204, "RemoveEdge T-1depends_onT-2"},
		{"GET", "/api/v1/history?spec=a&task=T-3&after=5&limit=7", "", 200, "History a/3/5/7"},
	} {
		f := &fake{}
		ts := newServer(t, f, nil)
		code, body, _ := do(t, tc.method, ts.URL+tc.path, tc.body)
		if code != tc.code || len(f.calls) != 1 || f.calls[0] != tc.call {
			t.Errorf("%s %s = %d %s calls %q, want %d %q", tc.method, tc.path, code, body, f.calls, tc.code, tc.call)
		}
	}
}

func TestEmptyListBodyIsJSONEmptyArray(t *testing.T) {
	ts := newServer(t, &fake{}, nil)
	if _, body, _ := do(t, "GET", ts.URL+"/api/v1/tasks", ""); strings.TrimSpace(body) != "[]" {
		t.Errorf("body = %q, want []", body)
	}
}

func TestBadInputIs400WithoutCallingService(t *testing.T) {
	for _, tc := range []struct{ method, path, body string }{
		{"GET", "/api/v1/tasks/x", ""},
		{"GET", "/api/v1/tasks?blocked=maybe", ""},
		{"GET", "/api/v1/history?limit=-1", ""},
		{"DELETE", "/api/v1/edges?from=T-1&relation=depends_on", ""},
		{"POST", "/api/v1/specs", `{"nope":1}`},
	} {
		f := &fake{}
		code, body, _ := do(t, tc.method, newServer(t, f, nil).URL+tc.path, tc.body)
		if code != 400 || len(f.calls) != 0 {
			t.Errorf("%s %s = %d %s calls %q, want 400 and no call", tc.method, tc.path, code, body, f.calls)
		}
	}
}

func TestErrorStatusMapping(t *testing.T) {
	for _, tc := range []struct {
		err  error
		code int
	}{
		{skills.ErrNotFound, 404},
		{skills.ErrExists, 409},
		{fmt.Errorf("%w: cycle", skills.ErrConflict), 409},
		{fmt.Errorf("%w: bad", skills.ErrInvalid), 400},
		{skills.ErrForbidden, 403},
		{&skills.Unauthenticated{Reason: "expired"}, 401},
		{skills.ErrNotImplemented, 501},
		{errors.New("pq: secret SQL text"), 500},
	} {
		f := &fake{err: tc.err}
		code, body, _ := do(t, "GET", newServer(t, f, nil).URL+"/api/v1/whoami", "")
		if code != tc.code || strings.Contains(body, "secret") || !strings.Contains(body, `"error"`) {
			t.Errorf("%v = %d %s, want %d with fixed message", tc.err, code, body, tc.code)
		}
	}
}

func TestInvalidInputBodyCarriesMessage(t *testing.T) {
	f := &fake{err: fmt.Errorf("%w: title is required", skills.ErrInvalid)}
	code, body, _ := do(t, "GET", newServer(t, f, nil).URL+"/api/v1/whoami", "")
	if code != 400 || !strings.Contains(body, "title is required") {
		t.Errorf("= %d %s, want 400 naming the message", code, body)
	}
}

func TestUnauthenticatedGets401WithResourceMetadataAndScope(t *testing.T) {
	deny := func(*http.Request) (skills.Principal, error) { return skills.Principal{}, skills.ErrUnauthenticated }
	ts := newServer(t, &fake{}, func(o *api.Options) {
		o.Auth = deny
		o.Resource = api.NewProtectedResource("https://skills.example/", "https://idp.example")
		o.MCP = http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("MCP reached without auth") })
	})
	const scope = `scope="openid profile offline_access"`
	for path, want := range map[string]string{
		"/api/v1/specs": `Bearer resource_metadata="https://skills.example/.well-known/oauth-protected-resource", ` + scope,
		"/mcp":          `Bearer resource_metadata="https://skills.example/.well-known/oauth-protected-resource/mcp", ` + scope,
	} {
		code, _, h := do(t, "GET", ts.URL+path, "")
		if code != 401 || h.Get("WWW-Authenticate") != want {
			t.Errorf("%s = %d %q, want 401 %q", path, code, h.Get("WWW-Authenticate"), want)
		}
	}
	code, body, _ := do(t, "GET", ts.URL+"/.well-known/oauth-protected-resource", "")
	if code != 200 || !strings.Contains(body, `"authorization_servers":["https://idp.example"]`) ||
		!strings.Contains(body, `"scopes_supported":["openid","profile","offline_access"]`) {
		t.Errorf("metadata = %d %s", code, body)
	}
}

func TestMCPHasItsOwnPathSuffixedResourceMetadata(t *testing.T) {
	deny := func(*http.Request) (skills.Principal, error) { return skills.Principal{}, skills.ErrUnauthenticated }
	ts := newServer(t, &fake{}, func(o *api.Options) {
		o.Auth = deny
		o.Resource = api.NewProtectedResource("https://skills.example/", "https://idp.example")
		o.MCP = http.NotFoundHandler()
	})
	code, body, _ := do(t, "GET", ts.URL+"/.well-known/oauth-protected-resource/mcp", "")
	want := `{"resource":"https://skills.example/mcp","authorization_servers":["https://idp.example"],"bearer_methods_supported":["header"],"scopes_supported":["openid","profile","offline_access"]}`
	if code != 200 || strings.TrimSpace(body) != want {
		t.Errorf("mcp metadata = %d %s, want %s", code, body, want)
	}
}

func TestMCPAndUIMounts(t *testing.T) {
	ts := newServer(t, &fake{}, func(o *api.Options) {
		o.MCP = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, ok := api.PrincipalFrom(r.Context())
			_, _ = fmt.Fprint(w, "mcp ", ok, " ", p.Subject)
		})
		o.UI = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, "ui") })
	})
	if _, body, _ := do(t, "GET", ts.URL+"/mcp", ""); body != "mcp true me" {
		t.Errorf("/mcp = %q", body)
	}
	if _, body, _ := do(t, "GET", ts.URL+"/anything", ""); body != "ui" {
		t.Errorf("/anything = %q", body)
	}
}

func TestBodyOverLimitIs413(t *testing.T) {
	f := &fake{}
	big := `{"name":"` + strings.Repeat("x", api.MaxBody) + `"}`
	code, _, _ := do(t, "POST", newServer(t, f, nil).URL+"/api/v1/specs", big)
	if code != 413 || len(f.calls) != 0 {
		t.Errorf("code = %d calls %q, want 413 and no call", code, f.calls)
	}
}

func TestReadyzReportsReadyFunc(t *testing.T) {
	var err error
	ts := newServer(t, &fake{}, func(o *api.Options) { o.Ready = func(context.Context) error { return err } })
	if code, _, _ := do(t, "GET", ts.URL+"/readyz", ""); code != 200 {
		t.Errorf("ready = %d, want 200", code)
	}
	err = errors.New("db down")
	if code, body, _ := do(t, "GET", ts.URL+"/readyz", ""); code != 503 || strings.Contains(body, "db down") {
		t.Errorf("not ready = %d %s, want 503 without detail", code, body)
	}
	if code, _, _ := do(t, "GET", ts.URL+"/healthz", ""); code != 200 {
		t.Errorf("healthz = %d, want 200", code)
	}
}

func TestServeShutsDownOnCancelAndFailsReadiness(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- api.New(api.Options{Auth: api.Local(local)}).Serve(ctx, ln) }()
	if code, _, _ := do(t, "GET", "http://"+ln.Addr().String()+"/healthz", ""); code != 200 {
		t.Fatalf("healthz = %d", code)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Serve = %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not return")
	}
}

func TestCheckBindRefusesOpenListenWithoutAuth(t *testing.T) {
	for _, tc := range []struct {
		listen   string
		auth     bool
		insecure bool
		ok       bool
	}{
		{"127.0.0.1:7878", false, false, true},
		{"[::1]:7878", false, false, true},
		{"[::]:7878", false, false, false},
		{"localhost:7878", false, false, true},
		{"0.0.0.0:7878", false, false, false},
		{":7878", false, false, false},
		{"192.0.2.10:7878", false, false, false},
		{"example.com:7878", false, false, false},
		{"0.0.0.0:7878", true, false, true},
		{"0.0.0.0:7878", false, true, true},
	} {
		if err := api.CheckBind(tc.listen, tc.auth, tc.insecure); (err == nil) != tc.ok {
			t.Errorf("CheckBind(%q, auth=%v, insecure=%v) = %v, want ok=%v", tc.listen, tc.auth, tc.insecure, err, tc.ok)
		}
	}
}

func TestCardIDIsNumericAndDeleteIs204(t *testing.T) {
	f := &fake{}
	ts := newServer(t, f, nil)
	if code, _, _ := do(t, "DELETE", ts.URL+"/api/v1/specs/a/cards/x", ""); code != 400 || len(f.calls) != 0 {
		t.Errorf("non-numeric id = %d calls %q, want 400 and none", code, f.calls)
	}
	if code, _, _ := do(t, "DELETE", ts.URL+"/api/v1/specs/a/cards/7", ""); code != 204 || len(f.calls) != 1 || f.calls[0] != "DeleteCard a/7" {
		t.Errorf("delete = %d calls %q, want 204 and DeleteCard a/7", code, f.calls)
	}
}
