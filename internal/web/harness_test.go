package web_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/szymonrychu/any-skills/internal/api"
	"github.com/szymonrychu/any-skills/internal/config"
	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
	"github.com/szymonrychu/any-skills/internal/web"
)

// site is the web UI on the real engine and a SQLite file, with five callers:
// w (writer), r (reader), adm (admin), x (no role) of tenant a, and wb (writer)
// of tenant b.
type site struct {
	hist  atomic.Int32 // History calls the UI made
	t     *testing.T
	e     *engine.Engine
	st    *store.Store
	base  string
	views string
}

const tenantA, tenantB skills.TenantID = "a", "b"

func newSite(t *testing.T) *site { return newSiteWith(t) }

// newSiteWith is newSite with engine options, such as a fake GitHub.
func newSiteWith(t *testing.T, opts ...engine.Option) *site {
	t.Helper()
	cfg := config.Default()
	cfg.Database = config.Database{Driver: "sqlite", URL: "file:" + filepath.Join(t.TempDir(), "skills.db")}
	cfg.Access = config.Access{Readers: []string{"r"}, Writers: []string{"w"}, Admins: []string{"adm"}}
	e, err := engine.New(t.Context(), &cfg, "", opts...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.Close() })
	st, err := store.Open(t.Context(), cfg.DatabaseFor(""))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	s := &site{t: t, e: e, st: st}
	auth := func(r *http.Request) (skills.Principal, error) {
		p, ok := s.principal(r.Header.Get("X-Test-As"))
		if !ok {
			return skills.Principal{}, skills.ErrUnauthenticated
		}
		return p, nil
	}
	svc := &countingService{Service: e, n: &s.hist}
	ui := web.New(web.Options{Service: svc, Auth: auth})
	srv := api.New(api.Options{Service: e, Auth: auth, UI: ui})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	s.base = ts.URL
	vs := httptest.NewServer(web.NewViews(web.Options{Service: svc, Auth: auth}, srv.Fail))
	t.Cleanup(vs.Close)
	s.views = vs.URL
	return s
}

// countingService counts the History calls.
type countingService struct {
	skills.Service
	n *atomic.Int32
}

func (c *countingService) History(ctx context.Context, p skills.Principal, f skills.HistoryFilter) ([]skills.Event, error) {
	c.n.Add(1)
	return c.Service.History(ctx, p, f)
}

func (s *site) principal(who string) (skills.Principal, bool) {
	var p skills.Principal
	switch who {
	case "w":
		p = skills.Principal{Subject: "wanda", Name: "wanda", TenantID: tenantA, Groups: []string{"w"}}
	case "r":
		p = skills.Principal{Subject: "rita", Name: "rita", TenantID: tenantA, Groups: []string{"r"}}
	case "adm":
		p = skills.Principal{Subject: "root", Name: "root", TenantID: tenantA, Groups: []string{"adm"}}
	case "x":
		p = skills.Principal{Subject: "xavier", Name: "xavier", TenantID: tenantA, Groups: []string{"nobody"}}
	case "wb":
		p = skills.Principal{Subject: "wbert", Name: "wbert", TenantID: tenantB, Groups: []string{"w"}}
	case "agent":
		p = skills.Principal{Subject: "svc", Name: "agents", Agent: "implementor", TenantID: tenantA, Groups: []string{"w"}}
	default:
		return p, false
	}
	return s.e.Resolve(p), true
}

func (s *site) who(who string) skills.Principal {
	p, _ := s.principal(who)
	return p
}

// mk creates a skill as writer w of tenant a, or as the principal given.
func (s *site) mk(who, name, category, markdown string) skills.Draft {
	s.t.Helper()
	s.category(who, category)
	d, err := s.e.CreateSkill(s.t.Context(), s.who(who), skills.SkillInput{Name: name, Description: "About " + name, Category: category, Markdown: markdown})
	if err != nil {
		s.t.Fatal(err)
	}
	return d
}

// category makes the category if it does not exist.
func (s *site) category(who, name string) {
	s.t.Helper()
	if _, err := s.e.CreateCategory(s.t.Context(), s.who(who), name); err != nil && !errors.Is(err, skills.ErrExists) {
		s.t.Fatal(err)
	}
}

// publish stores the draft as published version v, by who, the way Task 10's
// publish will (the engine has no publish yet): the version row, the mentions
// and the skill row.
func (s *site) publish(who, name string, v int, manual bool, mentions ...string) {
	s.t.Helper()
	p := s.who(who)
	err := s.st.Tx(s.t.Context(), func(tx *store.Tx) error {
		sk, err := tx.SkillByName(s.t.Context(), p.TenantID, name)
		if err != nil {
			return err
		}
		sk.ManualOnly = manual
		if err := tx.InsertVersion(s.t.Context(), p.TenantID, store.Version{Skill: sk.ID, Version: v, Name: sk.Name, Category: sk.Category,
			Description: sk.Description, Trigger: sk.Trigger, Header: sk.Header, Body: "# " + name + "\n", ManualOnly: manual,
			Actor: p.Subject, ActorName: p.Name, Agent: p.Agent}, nil); err != nil {
			return err
		}
		var ids []skills.SkillID
		for _, m := range mentions {
			t, err := tx.SkillByName(s.t.Context(), p.TenantID, m)
			if err != nil {
				return err
			}
			ids = append(ids, t.ID)
		}
		if err := tx.SetPublishedMentions(s.t.Context(), p.TenantID, sk.ID, ids); err != nil {
			return err
		}
		sk.PublishedVersion, sk.Changed = v, false
		return tx.UpdateSkillRow(s.t.Context(), p.TenantID, sk)
	})
	if err != nil {
		s.t.Fatal(err)
	}
}

// user is a browser session of one caller.
type user struct {
	s    *site
	who  string
	hc   *http.Client
	csrf string
}

func (s *site) as(who string) *user {
	jar, _ := cookiejar.New(nil)
	u := &user{s: s, who: who, hc: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	return u
}

func (u *user) do(req *http.Request) (*http.Response, string) {
	u.s.t.Helper()
	req.Header.Set("X-Test-As", u.who)
	resp, err := u.hc.Do(req)
	if err != nil {
		u.s.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func (u *user) get(path string) (*http.Response, string) {
	u.s.t.Helper()
	req, _ := http.NewRequest(http.MethodGet, u.s.base+path, nil)
	resp, body := u.do(req)
	for _, c := range u.hc.Jar.Cookies(req.URL) {
		if c.Name == "anyskills_csrf" {
			u.csrf = c.Value
		}
	}
	return resp, body
}

func (u *user) getView(path string) (*http.Response, string) {
	u.s.t.Helper()
	req, _ := http.NewRequest(http.MethodGet, u.s.views+path, nil)
	return u.do(req)
}

// token makes sure the session holds a CSRF cookie.
func (u *user) token() string {
	u.s.t.Helper()
	if u.csrf == "" {
		u.get("/")
	}
	return u.csrf
}

func (u *user) post(path string, v url.Values) (*http.Response, string) {
	u.s.t.Helper()
	v.Set("csrf", u.token())
	req, _ := http.NewRequest(http.MethodPost, u.s.base+path, strings.NewReader(v.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return u.do(req)
}

// postFile posts a multipart form with the fields and one file.
func (u *user) postFile(path string, fields map[string]string, file, content string) (*http.Response, string) {
	u.s.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("csrf", u.token())
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	if file != "" {
		fw, _ := mw.CreateFormFile("file", file)
		_, _ = fw.Write([]byte(content))
	}
	_ = mw.Close()
	req, _ := http.NewRequest(http.MethodPost, u.s.base+path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return u.do(req)
}

func wantStatus(t *testing.T, resp *http.Response, body string, want int) {
	t.Helper()
	if resp.StatusCode != want {
		t.Fatalf("status %d, want %d:\n%s", resp.StatusCode, want, mainOf(body))
	}
}

func lacks(t *testing.T, body string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if strings.Contains(body, p) {
			t.Errorf("page has %q:\n%s", p, mainOf(body))
		}
	}
}

// postRaw posts a body with the given content type and the CSRF cookie, and the
// token as a header-less form value only when asked.
func (u *user) postRaw(path, contentType, body string) (*http.Response, string) {
	u.s.t.Helper()
	u.token()
	req, _ := http.NewRequest(http.MethodPost, u.s.base+path, strings.NewReader(body))
	req.Header.Set("Content-Type", contentType)
	return u.do(req)
}

// recorder is a minimal http.ResponseWriter for a handler without a server.
type recorder struct {
	code int
	h    http.Header
	body strings.Builder
}

func newRecorder() *recorder { return &recorder{code: 200, h: http.Header{}} }

func (r *recorder) Header() http.Header         { return r.h }
func (r *recorder) WriteHeader(c int)           { r.code = c }
func (r *recorder) Write(b []byte) (int, error) { return r.body.Write(b) }
