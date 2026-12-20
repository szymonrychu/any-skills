package mcpserver

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/skills/skillstest"
)

var (
	readerTools = []string{"category_list", "skill_list", "skill_search", "skill_get", "file_get", "graph", "skill_closure", "tool_list", "history"}
	writerTools = []string{
		"category_list", "skill_list", "skill_search", "skill_get", "file_get", "graph", "skill_closure", "tool_list", "history",
		"skill_create", "skill_update", "skill_delete", "skill_put",
		"card_add", "card_tree_add", "card_update", "card_move", "card_split", "card_join", "card_explode", "card_delete",
		"outline_get", "outline_import", "outline_publish", "file_put", "file_delete",
		"category_create", "category_update", "category_delete", "tool_rename", "repo_scan", "repo_import",
	}
)

func withRoles(svc *skillstest.Fake, roles ...skills.Role) *skillstest.Fake {
	svc.RolesFunc = func(context.Context, skills.Principal) ([]skills.Role, error) { return roles, nil }
	return svc
}

func toolNames(t *testing.T, cs *mcp.ClientSession) []string {
	t.Helper()
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tl := range res.Tools {
		names = append(names, tl.Name)
	}
	slices.Sort(names)
	return names
}

func TestToolsPerRole(t *testing.T) {
	for _, c := range []struct {
		name  string
		roles []skills.Role
		want  []string
	}{
		{"reader", []skills.Role{skills.RoleRead}, readerTools},
		{"writer", []skills.Role{skills.RoleRead, skills.RoleWrite}, writerTools},
		{"admin", []skills.Role{skills.RoleRead, skills.RoleWrite, skills.RoleAdmin}, writerTools},
	} {
		t.Run(c.name, func(t *testing.T) {
			cs := connectTo(t, withRoles(writerSvc(), c.roles...), Fixed(skills.Principal{Subject: "a"}), Options{})
			got, want := toolNames(t, cs), slices.Sorted(slices.Values(c.want))
			if !slices.Equal(got, want) {
				t.Errorf("tools = %v, want %v", got, want)
			}
			for _, n := range got {
				for _, bad := range []string{"undelete", "restore", "purge"} {
					if strings.Contains(n, bad) {
						t.Errorf("tool %s must not exist", n)
					}
				}
			}
		})
	}
}

func TestReaderIsRefused(t *testing.T) {
	const text = "this login may read skills, not change them"
	svc := withRoles(&skillstest.Fake{}, skills.RoleRead)
	svc.SkillsFunc = func(context.Context, skills.Principal, skills.SkillFilter) ([]skills.SkillSummary, error) {
		return nil, nil
	}
	// The engine refuses an editing call of a reader with this text; the Fake answers as it does.
	svc.UpdateCardFunc = func(context.Context, skills.Principal, skills.CardID, skills.CardPatch) (skills.Card, error) {
		return skills.Card{}, skills.Refused(skills.ErrForbidden, text)
	}
	srv := New(context.Background(), svc, Fixed(skills.Principal{Subject: "r"}), quiet, Options{})
	res := callTool(t, srv, "card_update", map[string]any{"card": 41, "rev": 1, "body": "x"})
	if !res.IsError || res.Content[0].(*mcp.TextContent).Text != text {
		t.Errorf("result = %+v", res)
	}
}

func TestAlwaysLoad(t *testing.T) {
	cs := connect(t, Fixed(skills.Principal{}), Options{})
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tl := range res.Tools {
		v, has := tl.Meta["anthropic/alwaysLoad"]
		want := tl.Name == "skill_get" || tl.Name == "skill_list"
		if has != want || (has && v != true) {
			t.Errorf("%s: _meta = %v, want alwaysLoad %v", tl.Name, tl.Meta, want)
		}
	}
}

// headerPrincipal reads the caller of a test request from its headers, as the
// authenticated API does from the token.
type ctxKey struct{}

func withCaller(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := skills.Principal{Subject: r.Header.Get("X-Test-Subject"), TenantID: skills.TenantID(r.Header.Get("X-Test-Tenant"))}
		h.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, p)))
	})
}

type headerTransport struct{ tenant string }

func (h headerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("X-Test-Tenant", h.tenant)
	r.Header.Set("X-Test-Subject", "u-"+h.tenant)
	return http.DefaultTransport.RoundTrip(r)
}

func TestInstructionsPerTenant(t *testing.T) {
	var mu sync.Mutex
	published := map[skills.TenantID][]skills.SkillSummary{
		"t1": {{Name: "alpha-skill", Category: "git", Trigger: "before alpha", Version: 1}},
		"t2": {{Name: "beta-skill", Category: "ops", Trigger: "before beta", Version: 1}},
	}
	svc := withRoles(&skillstest.Fake{}, skills.RoleRead)
	svc.SkillsFunc = func(_ context.Context, p skills.Principal, _ skills.SkillFilter) ([]skills.SkillSummary, error) {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(published[p.TenantID]), nil
	}
	h := withCaller(Handler(svc, func(ctx context.Context) (skills.Principal, error) {
		return ctx.Value(ctxKey{}).(skills.Principal), nil
	}, quiet, Options{}))
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	instructions := func(tenant string) string {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cs, err := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "1"}, nil).Connect(ctx,
			&mcp.StreamableClientTransport{Endpoint: ts.URL, HTTPClient: &http.Client{Transport: headerTransport{tenant}}, DisableStandaloneSSE: true}, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = cs.Close() }()
		return cs.InitializeResult().Instructions
	}
	one, two := instructions("t1"), instructions("t2")
	if !strings.Contains(one, "alpha-skill") || strings.Contains(one, "beta-skill") {
		t.Errorf("t1 sees %q", one)
	}
	if !strings.Contains(two, "beta-skill") || strings.Contains(two, "alpha-skill") {
		t.Errorf("t2 sees %q", two)
	}
	mu.Lock()
	published["t1"] = append(published["t1"], skills.SkillSummary{Name: "gamma-skill", Category: "git", Trigger: "before gamma", Version: 1})
	mu.Unlock()
	if got := instructions("t1"); !strings.Contains(got, "gamma-skill") {
		t.Errorf("a publish does not show in the next initialize: %q", got)
	}
}

func TestInstructionsStayUnderTheLimit(t *testing.T) {
	var list []skills.SkillSummary
	for i := range 300 {
		list = append(list, skills.SkillSummary{Name: fmt.Sprintf("skill-%03d", i), Category: fmt.Sprintf("cat-%d", i%12), Trigger: "kiedy piszesz zażółć gęślą jaźń " + strings.Repeat("\U0001F600", 10), Version: 1})
	}
	svc := withRoles(&skillstest.Fake{}, skills.RoleRead)
	svc.SkillsFunc = func(context.Context, skills.Principal, skills.SkillFilter) ([]skills.SkillSummary, error) {
		return list, nil
	}
	for _, limit := range []int{0, 512, 1000, 2048} {
		cs := connectTo(t, svc, Fixed(skills.Principal{}), Options{InstructionsLimit: limit})
		got := cs.InitializeResult().Instructions
		max := limit
		if max == 0 {
			max = 2048
		}
		if n := len(utf16.Encode([]rune(got))); n > max {
			t.Errorf("limit %d: instructions are %d units", limit, n)
		}
		if !strings.HasPrefix(got, "Before you start a task, load the skill that fits it with skill_get.") {
			t.Errorf("limit %d: rule missing: %q", limit, got)
		}
	}
}

func TestInstructionsFallbackWhenSkillsUnreadable(t *testing.T) {
	svc := withRoles(&skillstest.Fake{}, skills.RoleRead)
	svc.SkillsFunc = func(context.Context, skills.Principal, skills.SkillFilter) ([]skills.SkillSummary, error) {
		return nil, fmt.Errorf("pq: down")
	}
	got := connectTo(t, svc, Fixed(skills.Principal{}), Options{}).InitializeResult().Instructions
	if !strings.HasSuffix(got, "Use skill_list to see the skills.") || strings.Contains(got, "pq") {
		t.Errorf("instructions = %q", got)
	}
}

func TestStaleTextIsReturned(t *testing.T) {
	svc := writerSvc()
	svc.UpdateCardFunc = func(context.Context, skills.Principal, skills.CardID, skills.CardPatch) (skills.Card, error) {
		return skills.Card{}, &skills.StaleError{What: "card 41", Got: 3, Now: 5, Title: "Steps", Text: "the current body"}
	}
	srv := New(context.Background(), svc, Fixed(skills.Principal{}), quiet, Options{})
	res := callTool(t, srv, "card_update", map[string]any{"card": 41, "rev": 3, "body": "mine"})
	want := "card 41 changed since revision 3 (now 5), so nothing was saved. Current text:\n\n# Steps\n\nthe current body"
	if !res.IsError || res.Content[0].(*mcp.TextContent).Text != want {
		t.Errorf("result = %+v", res)
	}
}

func TestBinaryFile(t *testing.T) {
	bin := []byte{0x89, 'P', 'N', 'G', 0, 0xff}
	svc := writerSvc()
	svc.GetFileFunc = func(_ context.Context, _ skills.Principal, _, path string, _ int) (skills.File, error) {
		if path == "logo.png" {
			return skills.File{FileInfo: skills.FileInfo{Path: path, Size: int64(len(bin))}, Content: bin}, nil
		}
		return skills.File{FileInfo: skills.FileInfo{Path: path, Size: 5, Executable: true}, Content: []byte("hello")}, nil
	}
	svc.GetSkillFunc = func(context.Context, skills.Principal, string, int) (skills.SkillDoc, error) {
		return skills.SkillDoc{Markdown: "# the text\n"}, nil
	}
	srv := New(context.Background(), svc, Fixed(skills.Principal{}), quiet, Options{})
	out := func(path string) map[string]any {
		res := callTool(t, srv, "file_get", map[string]any{"name": "s", "path": path})
		if res.IsError {
			t.Fatalf("%s: %v", path, res.Content)
		}
		return res.StructuredContent.(map[string]any)
	}
	o := out("logo.png")
	if _, has := o["content"]; has || o["content_base64"] != base64.StdEncoding.EncodeToString(bin) {
		t.Errorf("binary = %v", o)
	}
	o = out("run.sh")
	if _, has := o["content_base64"]; has || o["content"] != "hello" || o["executable"] != true {
		t.Errorf("text = %v", o)
	}
	if o = out("SKILL.md"); o["content"] != "# the text\n" {
		t.Errorf("SKILL.md = %v", o)
	}
}

func TestToolLog(t *testing.T) {
	svc := writerSvc()
	svc.GetSkillFunc = func(context.Context, skills.Principal, string, int) (skills.SkillDoc, error) {
		return skills.SkillDoc{Markdown: "x"}, nil
	}
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	p := skills.Principal{Subject: "sub", Name: "agents", Agent: "implementor", TenantID: "t1"}
	srv := New(context.Background(), svc, Fixed(p), log, Options{})
	buf.Reset()
	callTool(t, srv, "skill_get", map[string]any{"name": "release", "version": 7})
	var lines []string
	for l := range strings.SplitSeq(strings.TrimSpace(buf.String()), "\n") {
		if strings.Contains(l, "tool call") {
			lines = append(lines, l)
		}
	}
	if len(lines) != 1 {
		t.Fatalf("log = %q", buf.String())
	}
	for _, want := range []string{"tool=skill_get", "skill=release", "tenant=t1", `by="agents (implementor)"`, "agent=implementor", "result=ok"} {
		if !strings.Contains(lines[0], want) {
			t.Errorf("line %q lacks %s", lines[0], want)
		}
	}
	if strings.Contains(lines[0], "version=") {
		t.Errorf("arguments in the line: %s", lines[0])
	}
}

func TestEmptyListsAreArrays(t *testing.T) {
	svc := writerSvc()
	svc.CategoriesFunc = func(context.Context, skills.Principal) ([]skills.Category, error) { return nil, nil }
	svc.GraphFunc = func(context.Context, skills.Principal, bool) (skills.Graph, error) { return skills.Graph{}, nil }
	svc.HistoryFunc = func(context.Context, skills.Principal, skills.HistoryFilter) ([]skills.Event, error) { return nil, nil }
	svc.GetSkillFunc = func(context.Context, skills.Principal, string, int) (skills.SkillDoc, error) {
		return skills.SkillDoc{}, nil
	}
	svc.GetDraftFunc = func(context.Context, skills.Principal, string) (skills.Draft, error) { return skills.Draft{}, nil }
	svc.AddCardTreeFunc = func(context.Context, skills.Principal, string, skills.CardID, []skills.CardNode) ([]skills.Card, error) {
		return nil, nil
	}
	srv := New(context.Background(), svc, Fixed(skills.Principal{}), quiet, Options{})
	for _, c := range []struct {
		tool string
		args map[string]any
		keys []string
	}{
		{"category_list", nil, []string{"categories"}},
		{"skill_list", nil, []string{"skills"}},
		{"skill_search", map[string]any{"query": "x"}, []string{"skills"}},
		{"graph", nil, []string{"nodes", "edges"}},
		{"history", nil, []string{"events"}},
		{"skill_get", map[string]any{"name": "x"}, []string{"mentions", "files"}},
		{"outline_get", map[string]any{"skill": "x"}, []string{"cards", "files", "mentioned_by"}},
		{"card_tree_add", map[string]any{"skill": "x", "nodes": []any{map[string]any{"title": "t", "children": []any{map[string]any{"title": "u"}}}}}, []string{"cards"}},
	} {
		svc.SkillsFunc = func(context.Context, skills.Principal, skills.SkillFilter) ([]skills.SkillSummary, error) {
			return nil, nil
		}
		svc.SearchSkillsFunc = func(context.Context, skills.Principal, string, int) ([]skills.SkillSummary, error) { return nil, nil }
		res := callTool(t, srv, c.tool, c.args)
		if res.IsError {
			t.Fatalf("%s: %v", c.tool, res.Content)
		}
		b, _ := json.Marshal(res.StructuredContent)
		var m map[string]json.RawMessage
		_ = json.Unmarshal(b, &m)
		for _, k := range c.keys {
			if string(m[k]) != "[]" {
				t.Errorf("%s.%s = %s, want []", c.tool, k, m[k])
			}
		}
	}
}

func TestHistoryByAndOrder(t *testing.T) {
	svc := writerSvc()
	svc.HistoryFunc = func(_ context.Context, _ skills.Principal, f skills.HistoryFilter) ([]skills.Event, error) {
		if f.Limit != 50 {
			t.Errorf("limit = %d, want 50", f.Limit)
		}
		if f.Before != 3 {
			t.Errorf("before = %d, want 3", f.Before)
		}
		// The service lists newest first and the tool keeps that order.
		return []skills.Event{
			{Seq: 2, Skill: "a", Action: "published", Actor: "sub-2", ActorName: "agents", Agent: "implementor"},
			{Seq: 1, Skill: "a", Action: "created", Actor: "sub-1", ActorName: "alice", Data: json.RawMessage(`{"k":1}`)},
		}, nil
	}
	srv := New(context.Background(), svc, Fixed(skills.Principal{}), quiet, Options{})
	res := callTool(t, srv, "history", map[string]any{"before": 3})
	ev := res.StructuredContent.(map[string]any)["events"].([]any)
	first, second := ev[0].(map[string]any), ev[1].(map[string]any)
	if fmt.Sprint(first["seq"]) != "2" || first["by"] != "agents (implementor)" || first["agent"] != "implementor" || second["by"] != "alice" {
		t.Errorf("events = %v", ev)
	}
}

func TestClosureToolAnswersDependenciesFirst(t *testing.T) {
	svc := writerSvc()
	svc.ClosureFunc = func(_ context.Context, _ skills.Principal, names []string) (skills.Closure, error) {
		if len(names) != 1 || names[0] != "a" {
			t.Errorf("names = %v", names)
		}
		return skills.Closure{Skills: []skills.ClosureSkill{
			{Name: "b", Category: "git", Version: 2, Artifact: "reg/b@sha256:b", ArtifactPath: "b", RequiredBy: []string{"a"}},
			{Name: "a", Category: "git", Version: 1, Requested: true, RequiredBy: []string{}},
		}}, nil
	}
	srv := New(context.Background(), svc, Fixed(skills.Principal{}), quiet, Options{})
	res := callTool(t, srv, "skill_closure", map[string]any{"names": []any{"a"}})
	list := res.StructuredContent.(map[string]any)["skills"].([]any)
	first, second := list[0].(map[string]any), list[1].(map[string]any)
	if first["name"] != "b" || first["artifact"] != "reg/b@sha256:b" || second["name"] != "a" || second["requested"] != true {
		t.Errorf("skills = %v", list)
	}
}

func TestClosureToolShowsUnpublishedNames(t *testing.T) {
	svc := writerSvc()
	svc.ClosureFunc = func(context.Context, skills.Principal, []string) (skills.Closure, error) {
		return skills.Closure{}, fmt.Errorf("wrapped: %w", &skills.UnpublishedDependencyError{Names: []string{"c"}})
	}
	srv := New(context.Background(), svc, Fixed(skills.Principal{}), quiet, Options{})
	res := callTool(t, srv, "skill_closure", map[string]any{"names": []any{"a"}})
	if !res.IsError || !strings.Contains(res.Content[0].(*mcp.TextContent).Text, "c have no published version") {
		t.Errorf("result = %+v", res)
	}
}

// TestEveryToolRuns calls every tool of the writer list once: the schemas of
// inputs and outputs must accept what the tool itself produces.
func TestEveryToolRuns(t *testing.T) {
	svc := writerSvc()
	svc.CategoriesFunc = func(context.Context, skills.Principal) ([]skills.Category, error) { return nil, nil }
	svc.CreateCategoryFunc = func(context.Context, skills.Principal, string) (skills.Category, error) {
		return skills.Category{Name: "git"}, nil
	}
	svc.UpdateCategoryFunc = func(context.Context, skills.Principal, string, string, int) (skills.Category, error) {
		return skills.Category{}, nil
	}
	svc.DeleteCategoryFunc = func(context.Context, skills.Principal, string, int) error { return nil }
	svc.SearchSkillsFunc = func(context.Context, skills.Principal, string, int) ([]skills.SkillSummary, error) {
		return []skills.SkillSummary{{Name: "a", Source: &skills.Source{Repo: "o/r", Path: "p", SHA: "abc"}}}, nil
	}
	svc.GetSkillFunc = func(context.Context, skills.Principal, string, int) (skills.SkillDoc, error) {
		return skills.SkillDoc{SkillSummary: skills.SkillSummary{Name: "a", Source: &skills.Source{Repo: "o/r", SHA: "abc"}}, Files: []skills.FileInfo{{Path: "f"}}}, nil
	}
	svc.GraphFunc = func(context.Context, skills.Principal, bool) (skills.Graph, error) {
		return skills.Graph{Nodes: []skills.GraphNode{{Name: "a"}}, Edges: []skills.GraphEdge{{From: "a", To: "b"}}}, nil
	}
	svc.ToolListFunc = func(context.Context, skills.Principal, string) ([]skills.Tool, error) {
		return []skills.Tool{{ID: 1, Server: "s", Name: "a", UsedBy: []string{"x"}}}, nil
	}
	svc.ToolRenameFunc = func(context.Context, skills.Principal, string, string, string) error { return nil }
	svc.HistoryFunc = func(context.Context, skills.Principal, skills.HistoryFilter) ([]skills.Event, error) {
		return []skills.Event{{Seq: 1, Data: json.RawMessage(`{"a":[1]}`)}, {Seq: 2}}, nil
	}
	draft := skills.Draft{SkillSummary: skills.SkillSummary{Name: "a"}, Rev: 1, DraftRev: 2, Cards: []skills.Card{{ID: 1, Title: "t"}}, Files: []skills.FileInfo{{Path: "f"}}, MentionedBy: []skills.Mention{{Skill: "b", Version: 1}}}
	svc.CreateSkillFunc = func(context.Context, skills.Principal, skills.SkillInput) (skills.Draft, error) { return draft, nil }
	svc.UpdateSkillFunc = func(context.Context, skills.Principal, string, skills.SkillPatch) (skills.Draft, error) {
		return draft, nil
	}
	svc.DeleteSkillFunc = func(context.Context, skills.Principal, string, int) error { return nil }
	svc.PutSkillFunc = func(context.Context, skills.Principal, skills.PutInput) (skills.Version, error) {
		return skills.Version{Skill: "a", Version: 3}, nil
	}
	svc.GetDraftFunc = func(context.Context, skills.Principal, string) (skills.Draft, error) { return draft, nil }
	svc.PutFileFunc = func(_ context.Context, _ skills.Principal, _ string, in skills.FileInput) (skills.Draft, error) {
		if string(in.Content) != "hi" {
			t.Errorf("file content = %q", in.Content)
		}
		return draft, nil
	}
	svc.DeleteFileFunc = func(context.Context, skills.Principal, string, string, int) (skills.Draft, error) { return draft, nil }
	svc.ImportOutlineFunc = func(context.Context, skills.Principal, string, string, string, int) (skills.Draft, error) {
		return draft, nil
	}
	svc.PublishFunc = func(context.Context, skills.Principal, string, skills.PublishInput) (skills.Version, error) {
		return skills.Version{Skill: "a", Version: 3}, nil
	}
	card := skills.Card{ID: 1, Title: "t"}
	svc.AddCardFunc = func(context.Context, skills.Principal, string, skills.CardInput) (skills.Card, error) {
		return card, nil
	}
	svc.AddCardTreeFunc = func(_ context.Context, _ skills.Principal, _ string, _ skills.CardID, n []skills.CardNode) ([]skills.Card, error) {
		if len(n) != 1 || len(n[0].Children) != 1 {
			t.Errorf("nodes = %+v", n)
		}
		return []skills.Card{card}, nil
	}
	svc.UpdateCardFunc = func(context.Context, skills.Principal, skills.CardID, skills.CardPatch) (skills.Card, error) {
		return card, nil
	}
	svc.MoveCardFunc = func(context.Context, skills.Principal, skills.CardID, skills.CardMove) (skills.Card, error) {
		return card, nil
	}
	svc.SplitCardFunc = func(context.Context, skills.Principal, skills.CardID, int, int, string) ([]skills.Card, error) {
		return []skills.Card{card}, nil
	}
	svc.JoinCardFunc = func(context.Context, skills.Principal, skills.CardID, int) (skills.Card, error) { return card, nil }
	svc.ExplodeCardFunc = func(context.Context, skills.Principal, skills.CardID, int) ([]skills.Card, error) {
		return []skills.Card{card}, nil
	}
	svc.DeleteCardFunc = func(context.Context, skills.Principal, skills.CardID, int) error { return nil }
	svc.RepoScanFunc = func(context.Context, skills.Principal, skills.RepoScanInput) (skills.RepoScan, error) {
		return skills.RepoScan{}, nil
	}
	svc.RepoImportFunc = func(context.Context, skills.Principal, skills.RepoImportInput) (skills.RepoImport, error) {
		return skills.RepoImport{}, nil
	}
	svc.GetFileFunc = func(context.Context, skills.Principal, string, string, int) (skills.File, error) {
		return skills.File{}, nil
	}
	svc.ClosureFunc = func(context.Context, skills.Principal, []string) (skills.Closure, error) {
		return skills.Closure{}, nil
	}

	srv := New(context.Background(), svc, Fixed(skills.Principal{}), quiet, Options{})
	calls := toolArgs()
	for _, name := range writerTools {
		args, ok := calls[name]
		if !ok {
			t.Fatalf("no call for %s", name)
		}
		if res := callTool(t, srv, name, args); res.IsError {
			t.Errorf("%s: %v", name, res.Content[0].(*mcp.TextContent).Text)
		}
	}
	// base64 content, and both or neither refused.
	for name, c := range map[string]map[string]any{
		"base64": {"content_base64": "aGk="},
	} {
		args := map[string]any{"skill": "a", "path": "f", "draft_rev": 1}
		for k, v := range c {
			args[k] = v
		}
		if res := callTool(t, srv, "file_put", args); res.IsError {
			t.Errorf("%s: %v", name, res.Content)
		}
	}
	for _, c := range []map[string]any{{}, {"content": "a", "content_base64": "aGk="}, {"content_base64": "!!"}} {
		args := map[string]any{"skill": "a", "path": "f", "draft_rev": 1}
		for k, v := range c {
			args[k] = v
		}
		if res := callTool(t, srv, "file_put", args); !res.IsError {
			t.Errorf("file_put %v accepted", c)
		}
	}
}

// toolArgs gives valid arguments for every tool of the writer list.
func toolArgs() map[string]map[string]any {
	node := []any{map[string]any{"title": "t", "children": []any{map[string]any{"title": "u"}}}}
	return map[string]map[string]any{
		"category_list": nil, "skill_list": nil, "skill_search": {"query": "q"}, "skill_get": {"name": "a"},
		"file_get": {"name": "a", "path": "f"}, "graph": nil, "skill_closure": {"names": []any{"a"}}, "tool_list": nil, "history": nil,
		"skill_create": {"name": "a", "description": "d", "category": "c"}, "skill_update": {"name": "a", "rev": 1, "new_name": "b"},
		"skill_delete": {"name": "a", "rev": 1}, "skill_put": {"name": "a", "markdown": "m"},
		"card_add": {"skill": "a", "title": "t"}, "card_tree_add": {"skill": "a", "nodes": node},
		"card_update": {"card": 1, "rev": 1, "body": "b"}, "card_move": {"card": 1, "rev": 1, "parent": 2},
		"card_split": {"card": 1, "rev": 1, "offset": 3, "title": "t"}, "card_join": {"card": 1, "rev": 1},
		"card_explode": {"card": 1, "rev": 1}, "card_delete": {"card": 1, "rev": 1},
		"outline_get": {"skill": "a"}, "outline_import": {"skill": "a", "file_name": "x.md", "markdown": "m", "draft_rev": 1},
		"outline_publish": {"skill": "a", "draft_rev": 1}, "file_put": {"skill": "a", "path": "f", "draft_rev": 1, "content": "hi"},
		"file_delete":     {"skill": "a", "path": "f", "draft_rev": 1},
		"category_create": {"name": "n"}, "category_update": {"name": "n", "rev": 1, "new_name": "m"}, "category_delete": {"name": "n", "rev": 1},
		"tool_rename": {"server": "s", "name": "a", "new_name": "b"},
		"repo_scan":   {"repo": "o/r", "version": "v1"}, "repo_import": {"repo": "o/r", "version": "v1", "sha": "0123456789012345678901234567890123456789", "skills": []any{map[string]any{"path": "a"}}},
	}
}
