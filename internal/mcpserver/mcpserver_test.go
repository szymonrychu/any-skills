package mcpserver

import (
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

func connect(t *testing.T, principal PrincipalFunc, opts Options) *mcp.ClientSession {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	srv := New(nil, principal, quiet, opts)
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

func TestServerHasNoToolsYet(t *testing.T) {
	cs := connect(t, Fixed(skills.Principal{}), Options{})
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil || len(res.Tools) != 0 {
		t.Fatalf("tools = %v (%v), want none", res.Tools, err)
	}
}

func TestInstructionsAreSentToTheClient(t *testing.T) {
	cs := connect(t, Fixed(skills.Principal{}), Options{Instructions: "use skills"})
	if got := cs.InitializeResult().Instructions; got != "use skills" {
		t.Errorf("instructions = %q", got)
	}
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
		{"conflict keeps its rule text", fmt.Errorf("%w: skill changed meanwhile", skills.ErrConflict), "conflict: skill changed meanwhile"},
		{"invalid keeps its rule text", fmt.Errorf("%w: name is required", skills.ErrInvalid), "invalid input: name is required"},
		{"not implemented", skills.ErrNotImplemented, "not implemented"},
		{"internal", errors.New(secret), "internal error"},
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

func TestHandlerAnswersStatelessJSON(t *testing.T) {
	withProbe(t, func(p skills.Principal, in probeIn) (probeOut, error) { return probeOut{Echo: in.Echo}, nil })
	ts := httptest.NewServer(Handler(nil, Fixed(skills.Principal{}), quiet, Options{}))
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
