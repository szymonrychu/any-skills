package client_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/szymonrychu/any-sdd/internal/api"
	"github.com/szymonrychu/any-sdd/internal/client"
	"github.com/szymonrychu/any-sdd/internal/config"
	"github.com/szymonrychu/any-sdd/internal/login"
	"github.com/szymonrychu/any-sdd/internal/sdd"
)

// fake records each call as "Method args" and returns err.
type fake struct {
	sdd.Service // card methods are not exercised here
	calls       []string
	err         error
}

func (f *fake) rec(name string, args ...any) error {
	f.calls = append(f.calls, name+" "+fmt.Sprint(args...))
	return f.err
}

func (f *fake) Whoami(_ context.Context, p sdd.Principal) (sdd.Principal, error) {
	return p, f.rec("Whoami")
}
func (f *fake) CreateSpec(_ context.Context, _ sdd.Principal, in sdd.SpecInput) (sdd.Spec, error) {
	return sdd.Spec{Name: in.Name}, f.rec("CreateSpec", in.Name, "/", in.Title, "/", in.Labels)
}
func (f *fake) ListSpecs(_ context.Context, _ sdd.Principal, fl sdd.SpecFilter) ([]sdd.Spec, error) {
	return []sdd.Spec{{Name: "listed"}}, f.rec("ListSpecs", fl.Status, "/", fl.Label)
}
func (f *fake) GetSpec(_ context.Context, _ sdd.Principal, s string) (sdd.SpecView, error) {
	return sdd.SpecView{Spec: sdd.Spec{Name: s}}, f.rec("GetSpec", s)
}
func (f *fake) UpdateSpec(_ context.Context, _ sdd.Principal, s string, pa sdd.SpecPatch) (sdd.Spec, error) {
	return sdd.Spec{Name: s}, f.rec("UpdateSpec", s, "/", *pa.Status)
}
func (f *fake) PutDoc(_ context.Context, _ sdd.Principal, s string, in sdd.DocInput) (sdd.Document, error) {
	return sdd.Document{Body: in.Body}, f.rec("PutDoc", s, "/", in.Kind, "/", in.Body)
}
func (f *fake) GetDoc(_ context.Context, _ sdd.Principal, s string, k sdd.DocKind, v int) (sdd.Document, error) {
	return sdd.Document{Body: "doc"}, f.rec("GetDoc", s, "/", k, "/", v)
}
func (f *fake) ListDocs(_ context.Context, _ sdd.Principal, s string, k sdd.DocKind) ([]sdd.DocMeta, error) {
	return []sdd.DocMeta{{Version: 7}}, f.rec("ListDocs", s, "/", k)
}
func (f *fake) Approve(_ context.Context, _ sdd.Principal, s string, in sdd.ApprovalInput) (sdd.Approval, error) {
	return sdd.Approval{Note: in.Note}, f.rec("Approve", s, "/", in.Verdict, "/", in.Note)
}
func (f *fake) ListApprovals(_ context.Context, _ sdd.Principal, s string) ([]sdd.Approval, error) {
	return []sdd.Approval{{ID: 9}}, f.rec("ListApprovals", s)
}
func (f *fake) CreateTask(_ context.Context, _ sdd.Principal, in sdd.TaskInput) (sdd.Task, error) {
	return sdd.Task{Title: in.Title}, f.rec("CreateTask", in.Spec, "/", in.Title, "/", in.PartOf)
}
func (f *fake) GetTask(_ context.Context, _ sdd.Principal, id sdd.TaskID) (sdd.Task, error) {
	return sdd.Task{ID: id}, f.rec("GetTask", id)
}
func (f *fake) UpdateTask(_ context.Context, _ sdd.Principal, id sdd.TaskID, pa sdd.TaskPatch) (sdd.Task, error) {
	return sdd.Task{ID: id}, f.rec("UpdateTask", id, "/", *pa.Status)
}
func (f *fake) ListTasks(_ context.Context, _ sdd.Principal, fl sdd.TaskFilter) ([]sdd.Task, error) {
	blocked := "any"
	if fl.Blocked != nil {
		blocked = fmt.Sprint(*fl.Blocked)
	}
	return []sdd.Task{{ID: 5}}, f.rec("ListTasks", fl.Spec, "/", fl.Status, "/", fl.Assignee, "/", blocked)
}
func (f *fake) AddEdge(_ context.Context, _ sdd.Principal, e sdd.Edge) (sdd.Edge, error) {
	return e, f.rec("AddEdge", e.From, e.Relation, e.To)
}
func (f *fake) RemoveEdge(_ context.Context, _ sdd.Principal, e sdd.Edge) error {
	return f.rec("RemoveEdge", e.From, e.Relation, e.To)
}
func (f *fake) Graph(_ context.Context, _ sdd.Principal, s string) (sdd.Graph, error) {
	return sdd.Graph{Spec: s}, f.rec("Graph", s)
}
func (f *fake) History(_ context.Context, _ sdd.Principal, fl sdd.HistoryFilter) ([]sdd.Event, error) {
	return []sdd.Event{{Seq: 3, Entity: sdd.Ref{Type: sdd.NodeSpec, ID: 1}}}, f.rec("History", fl.Spec, "/", fl.Task, "/", fl.After, "/", fl.Limit)
}

// serve runs the real api over f and returns a client for it.
func serve(t *testing.T, f *fake, auth api.Authenticator) *client.Service {
	t.Helper()
	if auth == nil {
		auth = api.Local(sdd.Principal{Subject: "remote-me"})
	}
	ts := httptest.NewServer(api.New(api.Options{Service: f, Auth: auth}).Handler())
	t.Cleanup(ts.Close)
	c, err := client.New(ts.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestEveryMethodRoundTrips(t *testing.T) {
	ctx, none := context.Background(), sdd.Principal{}
	status, task, blocked := sdd.SpecReview, sdd.TaskDone, true
	e := sdd.Edge{From: sdd.Ref{Type: sdd.NodeTask, ID: 1}, Relation: sdd.RelDependsOn, To: sdd.Ref{Type: sdd.NodeTask, ID: 2}}
	for _, tc := range []struct {
		name string
		call func(c *client.Service) (string, error) // returns a marker of the result
		want string                                  // recorded service call
		res  string                                  // expected result marker
	}{
		{"Whoami", func(c *client.Service) (string, error) {
			p, err := c.Whoami(ctx, none)
			return p.Subject, err
		}, "Whoami ", "remote-me"},
		{"CreateSpec", func(c *client.Service) (string, error) {
			v, err := c.CreateSpec(ctx, none, sdd.SpecInput{Name: "a b", Title: "A", Labels: []string{"x"}})
			return v.Name, err
		}, "CreateSpec a b/A/[x]", "a b"},
		{"ListSpecs", func(c *client.Service) (string, error) {
			v, err := c.ListSpecs(ctx, none, sdd.SpecFilter{Status: sdd.SpecDraft, Label: "x"})
			return v[0].Name, err
		}, "ListSpecs draft/x", "listed"},
		{"GetSpec", func(c *client.Service) (string, error) {
			v, err := c.GetSpec(ctx, none, "S-1")
			return v.Spec.Name, err
		}, "GetSpec S-1", "S-1"},
		{"UpdateSpec", func(c *client.Service) (string, error) {
			v, err := c.UpdateSpec(ctx, none, "a", sdd.SpecPatch{Status: &status})
			return v.Name, err
		}, "UpdateSpec a/review", "a"},
		{"PutDoc", func(c *client.Service) (string, error) {
			v, err := c.PutDoc(ctx, none, "a", sdd.DocInput{Kind: sdd.DocRetro, Body: "b"})
			return v.Body, err
		}, "PutDoc a/retro/b", "b"},
		{"GetDoc", func(c *client.Service) (string, error) {
			v, err := c.GetDoc(ctx, none, "a", sdd.DocPlan, 3)
			return v.Body, err
		}, "GetDoc a/plan/3", "doc"},
		{"GetDocLatest", func(c *client.Service) (string, error) {
			v, err := c.GetDoc(ctx, none, "a", sdd.DocPlan, 0)
			return v.Body, err
		}, "GetDoc a/plan/0", "doc"},
		{"ListDocs", func(c *client.Service) (string, error) {
			v, err := c.ListDocs(ctx, none, "a", sdd.DocPlan)
			return fmt.Sprint(v[0].Version), err
		}, "ListDocs a/plan", "7"},
		{"Approve", func(c *client.Service) (string, error) {
			v, err := c.Approve(ctx, none, "a", sdd.ApprovalInput{Verdict: sdd.VerdictApprove, Note: "ok"})
			return v.Note, err
		}, "Approve a/approve/ok", "ok"},
		{"ListApprovals", func(c *client.Service) (string, error) {
			v, err := c.ListApprovals(ctx, none, "a")
			return fmt.Sprint(v[0].ID), err
		}, "ListApprovals a", "9"},
		{"CreateTask", func(c *client.Service) (string, error) {
			v, err := c.CreateTask(ctx, none, sdd.TaskInput{Spec: "a", Title: "t", PartOf: 4})
			return v.Title, err
		}, "CreateTask a/t/4", "t"},
		{"GetTask", func(c *client.Service) (string, error) {
			v, err := c.GetTask(ctx, none, 34)
			return fmt.Sprint(v.ID), err
		}, "GetTask 34", "34"},
		{"UpdateTask", func(c *client.Service) (string, error) {
			v, err := c.UpdateTask(ctx, none, 34, sdd.TaskPatch{Status: &task})
			return fmt.Sprint(v.ID), err
		}, "UpdateTask 34/done", "34"},
		{"ListTasks", func(c *client.Service) (string, error) {
			v, err := c.ListTasks(ctx, none, sdd.TaskFilter{Spec: "a", Status: sdd.TaskTodo, Assignee: "bob", Blocked: &blocked})
			return fmt.Sprint(v[0].ID), err
		}, "ListTasks a/todo/bob/true", "5"},
		{"ListTasksUnfiltered", func(c *client.Service) (string, error) {
			v, err := c.ListTasks(ctx, none, sdd.TaskFilter{})
			return fmt.Sprint(v[0].ID), err
		}, "ListTasks ///any", "5"},
		{"AddEdge", func(c *client.Service) (string, error) {
			v, err := c.AddEdge(ctx, none, e)
			return v.To.String(), err
		}, "AddEdge T-1depends_onT-2", "T-2"},
		{"RemoveEdge", func(c *client.Service) (string, error) {
			return "", c.RemoveEdge(ctx, none, e)
		}, "RemoveEdge T-1depends_onT-2", ""},
		{"Graph", func(c *client.Service) (string, error) {
			v, err := c.Graph(ctx, none, "a")
			return v.Spec, err
		}, "Graph a", "a"},
		{"History", func(c *client.Service) (string, error) {
			v, err := c.History(ctx, none, sdd.HistoryFilter{Spec: "a", Task: 2, After: 5, Limit: 10})
			return fmt.Sprint(v[0].Seq), err
		}, "History a/2/5/10", "3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fake{}
			res, err := tc.call(serve(t, f, nil))
			if err != nil {
				t.Fatal(err)
			}
			if len(f.calls) != 1 || f.calls[0] != tc.want || res != tc.res {
				t.Fatalf("calls %q result %q, want %q and %q", f.calls, res, tc.want, tc.res)
			}
		})
	}
}

func TestSentinelsSurviveTheHop(t *testing.T) {
	tests := []struct {
		status int
		body   string
		want   error
	}{
		{http.StatusUnauthorized, "unauthenticated", sdd.ErrUnauthenticated},
		{http.StatusForbidden, "forbidden", sdd.ErrForbidden},
		{http.StatusNotFound, "not found", sdd.ErrNotFound},
		{http.StatusConflict, "already exists", sdd.ErrExists},
		{http.StatusConflict, "conflict", sdd.ErrConflict},
		{http.StatusBadRequest, "bad input", sdd.ErrInvalid},
		{http.StatusNotImplemented, "not implemented", sdd.ErrNotImplemented},
	}
	for _, tc := range tests {
		t.Run(tc.want.Error(), func(t *testing.T) {
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = fmt.Fprintf(w, `{"error":%q}`, tc.body)
			}))
			t.Cleanup(ts.Close)
			c, err := client.New(ts.URL, "")
			if err != nil {
				t.Fatal(err)
			}
			_, err = c.GetSpec(context.Background(), sdd.Principal{}, "a")
			if !errors.Is(err, tc.want) {
				t.Fatalf("err %v is not %v", err, tc.want)
			}
			if tc.want == sdd.ErrExists && errors.Is(err, sdd.ErrConflict) {
				t.Fatalf("409 already exists must not be ErrConflict: %v", err)
			}
			if tc.want == sdd.ErrConflict && errors.Is(err, sdd.ErrExists) {
				t.Fatalf("409 conflict must not be ErrExists: %v", err)
			}
		})
	}
	f := &fake{err: errors.New("boom")}
	_, err := serve(t, f, nil).GetSpec(context.Background(), sdd.Principal{}, "a")
	if err == nil || !strings.Contains(err.Error(), "500") || strings.Contains(err.Error(), "boom") {
		t.Fatalf("unexpected err %v", err)
	}
}

func TestTenantHeaderSent(t *testing.T) {
	var got []string
	c := serve(t, &fake{}, func(r *http.Request) (sdd.Principal, error) {
		got = append(got, r.Header.Get(sdd.TenantHeader))
		return sdd.Principal{}, nil
	})
	ctx := context.Background()
	if _, err := c.Whoami(ctx, sdd.Principal{}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.WithTenant("acme").Whoami(ctx, sdd.Principal{}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "" || got[1] != "acme" {
		t.Fatalf("headers %q", got)
	}
}

func TestBearerTokenSent(t *testing.T) {
	var got string
	ts := httptest.NewServer(api.New(api.Options{Service: &fake{}, Auth: func(r *http.Request) (sdd.Principal, error) {
		got = r.Header.Get("Authorization")
		return sdd.Principal{}, nil
	}}).Handler())
	defer ts.Close()
	c, err := client.New(ts.URL, "tok")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Whoami(context.Background(), sdd.Principal{}); err != nil || got != "Bearer tok" {
		t.Fatalf("err %v header %q", err, got)
	}
}

func TestRefusesPlainHTTPNonLoopback(t *testing.T) {
	for _, tc := range []struct {
		url, token string
		ok         bool
	}{
		{"http://sdd.example", "tok", false},
		{"http://sdd.example", "", true},
		{"https://sdd.example", "tok", true},
		{"http://127.0.0.1:8080", "tok", true},
		{"http://localhost:8080", "tok", true},
		{"ftp://sdd.example", "", false},
		{"https://u:p@sdd.example", "", false},
	} {
		_, err := client.New(tc.url, tc.token)
		if (err == nil) != tc.ok || (err != nil && !errors.Is(err, config.ErrInvalid)) {
			t.Errorf("%s token=%q: err %v, want ok=%v", tc.url, tc.token, err, tc.ok)
		}
	}
}

func TestRedirectsAreRefused(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	}))
	defer ts.Close()
	c, err := client.New(ts.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Whoami(context.Background(), sdd.Principal{}); err == nil || !strings.Contains(err.Error(), "redirect") {
		t.Fatalf("err %v", err)
	}
}

func TestOpenPrefersEnvTokenOverCache(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cache, err := login.DefaultCache()
	if err != nil {
		t.Fatal(err)
	}
	var got string
	ts := httptest.NewServer(api.New(api.Options{Service: &fake{}, Auth: func(r *http.Request) (sdd.Principal, error) {
		got = r.Header.Get("Authorization")
		return sdd.Principal{}, nil
	}}).Handler())
	defer ts.Close()
	if err := cache.Save(ts.URL, login.Entry{AccessToken: "cached"}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ env, want string }{{"env", "Bearer env"}, {"", "Bearer cached"}} {
		cfg := &config.Config{Remote: config.Remote{URL: ts.URL, Token: c.env}}
		svc, _, err := client.Open(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Whoami(context.Background(), sdd.Principal{}); err != nil || got != c.want {
			t.Fatalf("err %v header %q want %q", err, got, c.want)
		}
	}
}
