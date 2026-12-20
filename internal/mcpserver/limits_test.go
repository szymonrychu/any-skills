package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/skills/skillstest"
)

func resultText(res *mcp.CallToolResult) string {
	if len(res.Content) == 0 {
		return ""
	}
	return res.Content[0].(*mcp.TextContent).Text
}

func TestResultSizeIsBounded(t *testing.T) {
	fill := func(n int) string { return strings.Repeat("a", n) }
	bin := func(n int) []byte { return []byte(strings.Repeat("\xff", n)) }
	const tooLargeSuffix = " is too large to send over MCP ("

	svc := writerSvc()
	var md, file string
	var raw []byte
	svc.GetSkillFunc = func(context.Context, skills.Principal, string, int) (skills.SkillDoc, error) {
		return skills.SkillDoc{SkillSummary: skills.SkillSummary{Name: "release"}, Markdown: md}, nil
	}
	svc.GetFileFunc = func(context.Context, skills.Principal, string, string, int) (skills.File, error) {
		if raw != nil {
			return skills.File{FileInfo: skills.FileInfo{Path: "scripts/x.sh"}, Content: raw}, nil
		}
		return skills.File{FileInfo: skills.FileInfo{Path: "scripts/x.sh"}, Content: []byte(file)}, nil
	}
	var header string
	svc.GetDraftFunc = func(context.Context, skills.Principal, string) (skills.Draft, error) {
		return skills.Draft{Header: header}, nil
	}
	srv := New(context.Background(), svc, Fixed(skills.Principal{}), quiet, Options{})

	type kase struct {
		name, tool string
		args       map[string]any
		set        func(n int)
		at         int
		what       string
	}
	for _, c := range []kase{
		{"skill_get", "skill_get", map[string]any{"name": "release"}, func(n int) { md = fill(n) }, 0, "SKILL.md of release"},
		{"file_get SKILL.md", "file_get", map[string]any{"name": "release", "path": "SKILL.md"}, func(n int) { md = fill(n) }, 0, "SKILL.md of release"},
		{"file_get text", "file_get", map[string]any{"name": "release", "path": "scripts/x.sh"}, func(n int) { file, raw = fill(n), nil }, 0, "file scripts/x.sh of release"},
		{"file_get base64", "file_get", map[string]any{"name": "release", "path": "scripts/x.sh"}, func(n int) { raw = bin(n) }, 0, "file scripts/x.sh of release"},
		{"outline_get", "outline_get", map[string]any{"skill": "release"}, func(n int) { header = fill(n) }, 0, "draft of release"},
	} {
		t.Run(c.name, func(t *testing.T) {
			// The largest n that still passes, by binary search on the tool itself.
			lo, hi := 0, MaxResult
			for lo < hi {
				mid := (lo + hi + 1) / 2
				c.set(mid)
				if callTool(t, srv, c.tool, c.args).IsError {
					hi = mid - 1
				} else {
					lo = mid
				}
			}
			c.set(lo)
			if res := callTool(t, srv, c.tool, c.args); res.IsError || lo < MaxResult/4 {
				t.Fatalf("just under (n=%d): %s", lo, resultText(res))
			}
			c.set(lo + 1)
			res := callTool(t, srv, c.tool, c.args)
			var size int
			_, _ = fmt.Sscanf(strings.TrimPrefix(resultText(res), c.what+tooLargeSuffix), "%d", &size)
			if size <= MaxResult || size > MaxResult+16 {
				t.Errorf("reported size %d is not just over %d", size, MaxResult)
			}
			if !res.IsError || !strings.HasPrefix(resultText(res), c.what+tooLargeSuffix) || !strings.HasSuffix(resultText(res), " bytes); open it in the web UI or export the skill") {
				t.Errorf("just over: %+v", res)
			}
		})
	}
}

func TestLimitsAndNegatives(t *testing.T) {
	svc := writerSvc()
	svc.SearchSkillsFunc = func(_ context.Context, _ skills.Principal, _ string, limit int) ([]skills.SkillSummary, error) {
		if limit != 20 && limit != 100 {
			t.Errorf("search limit = %d", limit)
		}
		return nil, nil
	}
	svc.HistoryFunc = func(_ context.Context, _ skills.Principal, f skills.HistoryFilter) ([]skills.Event, error) {
		if f.Limit != 50 && f.Limit != 500 {
			t.Errorf("history limit = %d", f.Limit)
		}
		return nil, nil
	}
	srv := New(context.Background(), svc, Fixed(skills.Principal{}), quiet, Options{})
	ok := func(tool string, args map[string]any) {
		t.Helper()
		if res := callTool(t, srv, tool, args); res.IsError {
			t.Errorf("%s %v: %s", tool, args, resultText(res))
		}
	}
	ok("skill_search", map[string]any{"query": "q"})
	ok("skill_search", map[string]any{"query": "q", "limit": 0})
	ok("skill_search", map[string]any{"query": "q", "limit": 100})
	ok("history", nil)
	ok("history", map[string]any{"limit": 500})

	// The maximum is in the input schema.
	cs := connectTo(t, svc, Fixed(skills.Principal{}), Options{})
	lt, _ := cs.ListTools(context.Background(), nil)
	for _, tl := range lt.Tools {
		if tl.Name != "skill_search" && tl.Name != "history" {
			continue
		}
		b, _ := json.Marshal(tl.InputSchema)
		want := map[string]string{"skill_search": `"maximum":100`, "history": `"maximum":500`}[tl.Name]
		if !strings.Contains(string(b), want) {
			t.Errorf("%s schema %s lacks %s", tl.Name, b, want)
		}
	}

	refused := func(tool string, args map[string]any) {
		t.Helper()
		res := callTool(t, srv, tool, args)
		if !res.IsError {
			t.Errorf("%s %v accepted", tool, args)
			return
		}
		if txt := resultText(res); txt == "invalid input" || txt == "internal error" || txt == "not implemented" {
			t.Errorf("%s %v: text %q is not the refusal", tool, args, txt)
		}
	}
	refused("skill_search", map[string]any{"query": "q", "limit": -1})
	refused("history", map[string]any{"limit": -1})

	base := toolArgs()
	negatives := map[string][]string{
		"skill_get": {"version"}, "file_get": {"version"}, "history": {"after"},
		"skill_update": {"rev"}, "skill_delete": {"rev"}, "skill_put": {"draft_rev"},
		"card_add": {"parent"}, "card_tree_add": {"parent"},
		"card_update": {"card", "rev"}, "card_move": {"card", "rev", "parent"},
		"card_split": {"card", "rev", "offset"}, "card_join": {"card", "rev"}, "card_explode": {"card", "rev"}, "card_delete": {"card", "rev"},
		"outline_import": {"draft_rev"}, "outline_publish": {"draft_rev"}, "file_put": {"draft_rev"}, "file_delete": {"draft_rev"},
		"category_update": {"rev"}, "category_delete": {"rev"},
	}
	var tools []string
	for tool := range negatives {
		tools = append(tools, tool)
	}
	sort.Strings(tools)
	for _, tool := range tools {
		for _, field := range negatives[tool] {
			t.Run(tool+"/"+field, func(t *testing.T) {
				args := map[string]any{}
				for k, v := range base[tool] {
					args[k] = v
				}
				args[field] = -1
				res := callTool(t, srv, tool, args)
				want := field + " must not be negative"
				if !res.IsError || resultText(res) != want {
					t.Errorf("result = %q (error %v), want %q", resultText(res), res.IsError, want)
				}
			})
		}
	}
}

// failing makes every service call fail with driver text.
const secretText = "pq: password authentication failed for user admin (password=hunter2) at 10.9.8.7:5432"

func failingSvc() *skillstest.Fake {
	e := func() error { return fmt.Errorf("query: %w", fmt.Errorf("%s", secretText)) }
	return &skillstest.Fake{
		RolesFunc: func(context.Context, skills.Principal) ([]skills.Role, error) {
			return []skills.Role{skills.RoleWrite}, nil
		},
		SkillsFunc: func(context.Context, skills.Principal, skills.SkillFilter) ([]skills.SkillSummary, error) {
			return nil, e()
		},
		CategoriesFunc: func(context.Context, skills.Principal) ([]skills.Category, error) { return nil, e() },
		CreateCategoryFunc: func(context.Context, skills.Principal, string) (skills.Category, error) {
			return skills.Category{}, e()
		},
		UpdateCategoryFunc: func(context.Context, skills.Principal, string, string, int) (skills.Category, error) {
			return skills.Category{}, e()
		},
		DeleteCategoryFunc: func(context.Context, skills.Principal, string, int) error { return e() },
		SearchSkillsFunc:   func(context.Context, skills.Principal, string, int) ([]skills.SkillSummary, error) { return nil, e() },
		GetSkillFunc: func(context.Context, skills.Principal, string, int) (skills.SkillDoc, error) {
			return skills.SkillDoc{}, e()
		},
		GetFileFunc: func(context.Context, skills.Principal, string, string, int) (skills.File, error) {
			return skills.File{}, e()
		},
		GraphFunc:   func(context.Context, skills.Principal, bool) (skills.Graph, error) { return skills.Graph{}, e() },
		HistoryFunc: func(context.Context, skills.Principal, skills.HistoryFilter) ([]skills.Event, error) { return nil, e() },
		CreateSkillFunc: func(context.Context, skills.Principal, skills.SkillInput) (skills.Draft, error) {
			return skills.Draft{}, e()
		},
		UpdateSkillFunc: func(context.Context, skills.Principal, string, skills.SkillPatch) (skills.Draft, error) {
			return skills.Draft{}, e()
		},
		DeleteSkillFunc: func(context.Context, skills.Principal, string, int) error { return e() },
		PutSkillFunc: func(context.Context, skills.Principal, skills.PutInput) (skills.Version, error) {
			return skills.Version{}, e()
		},
		GetDraftFunc: func(context.Context, skills.Principal, string) (skills.Draft, error) { return skills.Draft{}, e() },
		PutFileFunc: func(context.Context, skills.Principal, string, skills.FileInput) (skills.Draft, error) {
			return skills.Draft{}, e()
		},
		DeleteFileFunc: func(context.Context, skills.Principal, string, string, int) (skills.Draft, error) {
			return skills.Draft{}, e()
		},
		ImportOutlineFunc: func(context.Context, skills.Principal, string, string, string, int) (skills.Draft, error) {
			return skills.Draft{}, e()
		},
		PublishFunc: func(context.Context, skills.Principal, string, skills.PublishInput) (skills.Version, error) {
			return skills.Version{}, e()
		},
		AddCardFunc: func(context.Context, skills.Principal, string, skills.CardInput) (skills.Card, error) {
			return skills.Card{}, e()
		},
		AddCardTreeFunc: func(context.Context, skills.Principal, string, skills.CardID, []skills.CardNode) ([]skills.Card, error) {
			return nil, e()
		},
		UpdateCardFunc: func(context.Context, skills.Principal, skills.CardID, skills.CardPatch) (skills.Card, error) {
			return skills.Card{}, e()
		},
		MoveCardFunc: func(context.Context, skills.Principal, skills.CardID, skills.CardMove) (skills.Card, error) {
			return skills.Card{}, e()
		},
		SplitCardFunc: func(context.Context, skills.Principal, skills.CardID, int, int, string) ([]skills.Card, error) {
			return nil, e()
		},
		JoinCardFunc: func(context.Context, skills.Principal, skills.CardID, int) (skills.Card, error) {
			return skills.Card{}, e()
		},
		ExplodeCardFunc: func(context.Context, skills.Principal, skills.CardID, int) ([]skills.Card, error) { return nil, e() },
		DeleteCardFunc:  func(context.Context, skills.Principal, skills.CardID, int) error { return e() },
		RepoScanFunc: func(context.Context, skills.Principal, skills.RepoScanInput) (skills.RepoScan, error) {
			return skills.RepoScan{}, e()
		},
		RepoImportFunc: func(context.Context, skills.Principal, skills.RepoImportInput) (skills.RepoImport, error) {
			return skills.RepoImport{}, e()
		},
		ToolListFunc:   func(context.Context, skills.Principal, string) ([]skills.Tool, error) { return nil, e() },
		ToolRenameFunc: func(context.Context, skills.Principal, string, string, string) error { return e() },
		ClosureFunc: func(context.Context, skills.Principal, []string) (skills.Closure, error) {
			return skills.Closure{}, e()
		},
	}
}

func TestNoToolLeaksDriverText(t *testing.T) {
	var buf safeBuffer
	log := slogInfo(&buf)
	srv := New(context.Background(), failingSvc(), Fixed(skills.Principal{Subject: "s"}), log, Options{})
	for _, name := range writerTools {
		t.Run(name, func(t *testing.T) {
			buf.Reset()
			res := callTool(t, srv, name, toolArgs()[name])
			if !res.IsError || resultText(res) != "internal error" {
				t.Fatalf("result = %+v", res)
			}
			b, _ := json.Marshal(res)
			for _, leak := range []string{"hunter2", "10.9.8.7", "pq:", "password"} {
				if strings.Contains(string(b), leak) {
					t.Errorf("result leaks %q: %s", leak, b)
				}
				for _, l := range strings.Split(buf.String(), "\n") {
					if strings.Contains(l, "level=INFO") && strings.Contains(l, leak) {
						t.Errorf("info log leaks %q: %s", leak, l)
					}
				}
			}
		})
	}
}

func TestOnlyInitializeReadsTheSkills(t *testing.T) {
	var reads atomic.Int32
	svc := withRoles(&skillstest.Fake{}, skills.RoleRead)
	svc.SkillsFunc = func(context.Context, skills.Principal, skills.SkillFilter) ([]skills.SkillSummary, error) {
		reads.Add(1)
		return nil, nil
	}
	svc.CategoriesFunc = func(context.Context, skills.Principal) ([]skills.Category, error) { return nil, nil }
	h := withCaller(Handler(svc, func(ctx context.Context) (skills.Principal, error) {
		return ctx.Value(ctxKey{}).(skills.Principal), nil
	}, quiet, Options{}))
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "1"}, nil).Connect(ctx,
		&mcp.StreamableClientTransport{Endpoint: ts.URL, HTTPClient: &http.Client{Transport: headerTransport{"t1"}}, DisableStandaloneSSE: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cs.Close() }()
	after := reads.Load()
	if after != 1 {
		t.Fatalf("reads at connect = %d, want 1", after)
	}
	if _, err := cs.ListTools(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "category_list"}); err != nil {
		t.Fatal(err)
	}
	if got := reads.Load(); got != after {
		t.Errorf("skills read %d times after connect, want none", got-after)
	}
}

func TestCancelledRequestIsNotAnError(t *testing.T) {
	var buf safeBuffer
	svc := writerSvc()
	svc.SkillsFunc = func(ctx context.Context, _ skills.Principal, _ skills.SkillFilter) ([]skills.SkillSummary, error) {
		return nil, ctx.Err()
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	New(ctx, svc, Fixed(skills.Principal{}), slogInfo(&buf), Options{})
	if strings.Contains(buf.String(), "level=ERROR") {
		t.Errorf("a cancelled request logged an error: %s", buf.String())
	}
}
