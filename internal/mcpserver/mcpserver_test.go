package mcpserver

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/skills/skillstest"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

type probeIn struct {
	Echo string `json:"echo"`
}

type probeOut struct {
	Echo    string `json:"echo"`
	Subject string `json:"subject"`
}

// withProbe registers one tool, "probe", for the test. Its function runs with
// the caller's principal; the tool set is restored afterwards.
func withProbe(t *testing.T, f func(p skills.Principal, in probeIn) (probeOut, error)) {
	t.Helper()
	old := toolSets
	toolSets = append(slices.Clone(old), func(s *mcp.Server, tt tools) {
		add(s, tt, &mcp.Tool{Name: "probe", Description: "test tool"}, func(_ context.Context, p skills.Principal, in probeIn) (probeOut, error) {
			return f(p, in)
		})
	})
	t.Cleanup(func() { toolSets = old })
}

// writerSvc is a Fake whose caller is a writer with no skills.
func writerSvc() *skillstest.Fake {
	return &skillstest.Fake{
		RolesFunc: func(context.Context, skills.Principal) ([]skills.Role, error) {
			return []skills.Role{skills.RoleRead, skills.RoleWrite}, nil
		},
		SkillsFunc: func(context.Context, skills.Principal, skills.SkillFilter) ([]skills.SkillSummary, error) {
			return nil, nil
		},
	}
}

func connect(t *testing.T, principal PrincipalFunc, opts Options) *mcp.ClientSession {
	t.Helper()
	return connectTo(t, writerSvc(), principal, opts)
}

func connectTo(t *testing.T, svc skills.Service, principal PrincipalFunc, opts Options) *mcp.ClientSession {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	srv := New(ctx, svc, principal, quiet, opts)
	ct, st := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func callProbe(t *testing.T, cs *mcp.ClientSession) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "probe", Arguments: map[string]any{"echo": "hi"}})
	if err != nil {
		t.Fatalf("protocol error, want a tool result: %v", err)
	}
	return res
}

func TestToolRunsAsThePrincipalOfTheCall(t *testing.T) {
	withProbe(t, func(p skills.Principal, in probeIn) (probeOut, error) {
		return probeOut{Echo: in.Echo, Subject: p.Subject}, nil
	})
	cs := connect(t, Fixed(skills.Principal{Subject: "alice"}), Options{})
	res := callProbe(t, cs)
	if res.IsError {
		t.Fatalf("tool error: %v", res.Content)
	}
	out, _ := res.StructuredContent.(map[string]any)
	if out["subject"] != "alice" || out["echo"] != "hi" {
		t.Errorf("output = %v", res.StructuredContent)
	}
}

func TestMissingPrincipalIsUnauthenticated(t *testing.T) {
	withProbe(t, func(skills.Principal, probeIn) (probeOut, error) { return probeOut{}, errors.New("must not run") })
	deny := func(context.Context) (skills.Principal, error) { return skills.Principal{}, skills.ErrUnauthenticated }
	res := callProbe(t, connect(t, deny, Options{}))
	if !res.IsError || res.Content[0].(*mcp.TextContent).Text != "unauthenticated" {
		t.Errorf("result = %+v", res)
	}
}

func TestToolErrorsArePublicMessages(t *testing.T) {
	const secret = "pq: relation skills at 10.0.0.7"
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"not found", fmt.Errorf("%w: skill x in tenant t1 (%s)", skills.ErrNotFound, secret), "not found"},
		{"not found names the subject", skills.NotFound("skill x"), "not found: skill x"},
		{"exists names the subject", skills.Exists("skill x"), "already exists: skill x"},
		{"forbidden", fmt.Errorf("%w: group %s", skills.ErrForbidden, secret), "forbidden"},
		{"unauthenticated", &skills.Unauthenticated{Reason: secret}, "unauthenticated"},
		{"conflict is fixed", fmt.Errorf("%w: %s", skills.ErrConflict, secret), "conflict"},
		{"invalid is fixed", fmt.Errorf("%w: %s", skills.ErrInvalid, secret), "invalid input"},
		{"not implemented", skills.ErrNotImplemented, "not implemented"},
		{"internal", errors.New(secret), "internal error"},
		{"wrapped driver error", fmt.Errorf("save card: %w", errors.New(secret)), "internal error"},
		{"refusal shows its text", skills.Refused(skills.ErrConflict, `a skill named "release" already exists`), `a skill named "release" already exists`},
		{"imported skill is read-only", skills.Refused(skills.ErrConflict, "a is imported from owner/repo at main; it changes only by importing again"), "a is imported from owner/repo at main; it changes only by importing again"},
		{"wrapped refusal shows only its text", fmt.Errorf("%s: %w", secret, skills.Refused(skills.ErrForbidden, "this login may read skills, not change them")), "this login may read skills, not change them"},
		{"unknown skill", &skills.UnknownSkillError{Name: "x", Valid: []string{"b", "a"}}, `no skill is named "x"; valid names: a, b`},
		{"unknown skill, none", &skills.UnknownSkillError{Name: "x"}, `no skill is named "x"; there are no skills yet`},
		{"mentioned", &skills.MentionedError{Skill: "git", By: []skills.Mention{{Skill: "release", Version: 4}}}, "git cannot be deleted: it is mentioned by release (published version 4)"},
		{"check", &skills.CheckError{Findings: []skills.Finding{{File: "SKILL.md", Line: 14, Kind: "GitHub token"}}}, "not published: SKILL.md line 14: GitHub token. Remove it, or ask an admin to publish it in the web UI"},
		{"stale card", &skills.StaleError{What: "card 41", Got: 3, Now: 5, Title: "Steps", Text: "do it"}, "card 41 changed since revision 3 (now 5), so nothing was saved. Current text:\n\n# Steps\n\ndo it"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			withProbe(t, func(skills.Principal, probeIn) (probeOut, error) { return probeOut{}, c.err })
			res := callProbe(t, connect(t, Fixed(skills.Principal{}), Options{}))
			if !res.IsError || len(res.Content) == 0 {
				t.Fatalf("result = %+v, want a tool error", res)
			}
			text := res.Content[0].(*mcp.TextContent).Text
			if text != c.want {
				t.Errorf("message = %q, want %q", text, c.want)
			}
			if strings.Contains(text, "10.0.0.7") || strings.Contains(text, "tenant") {
				t.Errorf("message leaks internals: %q", text)
			}
		})
	}
}

// TestInternalErrorsStayInternal: a driver error wrapped by the engine never
// reaches the agent, and is logged.
func TestInternalErrorsStayInternal(t *testing.T) {
	const secret = "pq: duplicate key value violates constraint cards_pkey at 10.0.0.7"
	svc := writerSvc()
	svc.UpdateCardFunc = func(context.Context, skills.Principal, skills.CardID, skills.CardPatch) (skills.Card, error) {
		return skills.Card{}, fmt.Errorf("update card 41: %w", errors.New(secret))
	}
	var buf bytes.Buffer
	srv := New(context.Background(), svc, Fixed(skills.Principal{}), slog.New(slog.NewTextHandler(&buf, nil)), Options{})
	res := callTool(t, srv, "card_update", map[string]any{"card": 41, "rev": 1, "body": "x"})
	if !res.IsError || res.Content[0].(*mcp.TextContent).Text != "internal error" {
		t.Fatalf("result = %+v", res)
	}
	if !strings.Contains(buf.String(), "10.0.0.7") {
		t.Errorf("the driver error was not logged: %s", buf.String())
	}
}

func callTool(t *testing.T, srv *mcp.Server, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	ct, st := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("protocol error: %v", err)
	}
	return res
}

func TestHandlerAnswersStatelessJSON(t *testing.T) {
	withProbe(t, func(p skills.Principal, in probeIn) (probeOut, error) { return probeOut{Echo: in.Echo}, nil })
	ts := httptest.NewServer(Handler(writerSvc(), Fixed(skills.Principal{}), quiet, Options{}))
	t.Cleanup(ts.Close)
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	req, err := http.NewRequest("POST", ts.URL, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") || !strings.Contains(string(b), `"probe"`) {
		t.Errorf("= %d %s %s", resp.StatusCode, resp.Header.Get("Content-Type"), b)
	}
}
