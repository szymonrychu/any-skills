// Package mcpserver exposes skills.Service as MCP tools on the official go-sdk,
// over stdio and stateless streamable HTTP. Every call runs through the
// Service with the caller's principal; this package never decides authorization.
package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"slices"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/szymonrychu/any-skills/internal/catalogue"
	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/version"
)

// DefaultMaxBody bounds one HTTP request body when Options.MaxBody is zero.
const DefaultMaxBody = 8 << 20

// Options tune the server.
type Options struct {
	// InstructionsLimit is server.instructions_limit; zero is the default.
	InstructionsLimit int
	// MaxBody bounds one HTTP request body (DefaultMaxBody when zero).
	MaxBody int64
}

// PrincipalFunc returns the principal of a tool call: fixed for stdio, the
// authenticated request's for HTTP.
type PrincipalFunc func(ctx context.Context) (skills.Principal, error)

// Fixed always returns p.
func Fixed(p skills.Principal) PrincipalFunc {
	return func(context.Context) (skills.Principal, error) { return p, nil }
}

type tools struct {
	svc       skills.Service
	principal PrincipalFunc
	log       *slog.Logger
}

// toolSets register the tools of the server; each calls add.
var toolSets = []func(s *mcp.Server, t tools){registerGet, registerEdit, registerRepo}

// schemas is shared by every server object, so each type's schema is built once.
var schemas = mcp.NewSchemaCache()

// alwaysLoad keeps a tool out of the clients' deferred tool search.
var alwaysLoad = mcp.Meta{"anthropic/alwaysLoad": true}

// New builds the server object of one caller: the tools of C8 over svc, and
// the instructions from the caller's published skills. A caller below writer
// is not shown the editing tools (the engine refuses them too). principal
// resolves the caller of each call; log gets one line per call, never tool
// arguments.
func New(ctx context.Context, svc skills.Service, principal PrincipalFunc, log *slog.Logger, opts Options) *mcp.Server {
	return build(ctx, svc, principal, log, opts, true)
}

// build is New; withInstructions false skips reading the skills, for requests
// other than initialize, which need only the role.
func build(ctx context.Context, svc skills.Service, principal PrincipalFunc, log *slog.Logger, opts Options, withInstructions bool) *mcp.Server {
	if log == nil {
		log = slog.Default()
	}
	instructions, writer := catalogue.Fallback(), false
	if p, err := principal(ctx); err == nil {
		instructions, writer = callerView(ctx, svc, p, log, opts.InstructionsLimit, withInstructions)
	}
	s := mcp.NewServer(&mcp.Implementation{Name: "any-skills", Version: version.Version},
		&mcp.ServerOptions{Logger: log, Instructions: instructions, SchemaCache: schemas})
	t := tools{svc: svc, principal: principal, log: log}
	for _, register := range toolSets {
		register(s, t)
	}
	if !writer {
		s.AddReceivingMiddleware(onlyGetting)
	}
	return s
}

// logErr logs err at Error, or at Debug when the request was cancelled.
func logErr(ctx context.Context, log *slog.Logger, msg string, err error, args ...any) {
	level := slog.LevelError
	if ctx.Err() != nil || errors.Is(err, context.Canceled) {
		level = slog.LevelDebug
	}
	log.Log(ctx, level, msg, append(args, "error", err)...)
}

// callerView reads what the server object depends on: whether the caller may
// edit and, when asked, the instructions.
func callerView(ctx context.Context, svc skills.Service, p skills.Principal, log *slog.Logger, limit int, withInstructions bool) (string, bool) {
	// A role that cannot be read (a remote with a dead login) hides nothing:
	// the server object of `mcp` outlives the login, and the service refuses
	// a call that is not allowed.
	writer := true
	if roles, err := svc.Roles(ctx, p); err != nil {
		logErr(ctx, log, "roles unreadable", err)
	} else {
		writer = slices.Contains(roles, skills.RoleWrite) || slices.Contains(roles, skills.RoleAdmin)
	}
	if !withInstructions {
		return catalogue.Fallback(), writer
	}
	list, err := svc.Skills(ctx, p, skills.SkillFilter{})
	if err != nil {
		logErr(ctx, log, "skills unreadable for the instructions", err)
		return catalogue.Fallback(), writer
	}
	return catalogue.Instructions(list, limit), writer
}

// onlyGetting leaves the editing tools out of tools/list. A call by name still
// reaches the service, which refuses it with its own text.
func onlyGetting(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		res, err := next(ctx, method, req)
		if lt, ok := res.(*mcp.ListToolsResult); ok && err == nil {
			lt.Tools = slices.DeleteFunc(lt.Tools, func(t *mcp.Tool) bool { return !slices.Contains(gettingTools, t.Name) })
		}
		return res, err
	}
}

// checked is implemented by tool inputs with numbers that must not be negative.
type checked interface{ check() error }

// MaxResult is the most one result may take on the wire: the SDK sends it
// twice (as text and as structured content), and the login proxy in front of
// the service cuts a response at 1 MiB.
const MaxResult = 960 << 10

// sized is implemented by results that can be large; what names the thing in
// the refusal text.
type sized interface{ what() string }

// tooLarge refuses a result whose two encoded copies pass MaxResult. Text is
// never cut.
func tooLarge(out any) error {
	s, ok := out.(sized)
	if !ok {
		return nil
	}
	b, err := json.Marshal(out)
	if err != nil {
		return nil
	}
	if n := 2 * len(b); n > MaxResult {
		return skills.Refused(skills.ErrInvalid, fmt.Sprintf("%s is too large to send over MCP (%d bytes); open it in the web UI or export the skill", s.what(), n))
	}
	return nil
}

// num is a named number of a tool input.
type num struct {
	name string
	v    int64
}

// notNegative refuses the first negative of the numbers.
func notNegative(nums ...num) error {
	for _, x := range nums {
		if x.v < 0 {
			return skills.Refused(skills.ErrInvalid, x.name+" must not be negative")
		}
	}
	return nil
}

// logged is implemented by tool inputs that name a skill.
type logged interface{ logSkill() string }

// add registers f as a tool; it resolves the principal, writes the call's one
// log line and turns an error into a tool error whose text is fixed unless the
// error is one of the typed errors written for the caller.
func add[In, Out any](s *mcp.Server, t tools, tool *mcp.Tool, f func(context.Context, skills.Principal, In) (Out, error)) {
	if tool.InputSchema == nil {
		tool.InputSchema = schemaFor[In]()
	}
	if tool.OutputSchema == nil && reflect.TypeFor[Out]() != reflect.TypeFor[any]() {
		tool.OutputSchema = schemaFor[Out]()
	}
	mcp.AddTool(s, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		var out Out
		p, err := t.principal(ctx)
		if err == nil {
			if c, ok := any(in).(checked); ok {
				err = c.check()
			}
		}
		if err == nil {
			out, err = f(ctx, p, in)
		}
		if err == nil {
			err = tooLarge(out)
		}
		skill := ""
		if l, ok := any(in).(logged); ok {
			skill = l.logSkill()
		}
		msg, result := t.public(err)
		t.log.Info("tool call", "tool", tool.Name, "skill", skill, "tenant", string(p.TenantID), "by", p.By(), "agent", p.Agent, "result", result)
		if err != nil {
			if result == "internal" {
				logErr(ctx, t.log, "tool call failed", err, "tool", tool.Name)
			}
			return nil, out, errors.New(msg)
		}
		return nil, out, nil
	})
}

// public is the text the caller sees for err and the category logged for it.
// Only the typed errors written for the caller show their own text, never the
// text of a wrapper around them: anything else may wrap store or driver text.
func (t tools) public(err error) (msg, result string) {
	if err == nil {
		return "", "ok"
	}
	var (
		refusal *skills.Refusal
		stale   *skills.StaleError
		ment    *skills.MentionedError
		unknown *skills.UnknownSkillError
		check   *skills.CheckError
		unpub   *skills.UnpublishedDependencyError
		subject *skills.SubjectError
	)
	switch {
	case errors.Is(err, skills.ErrUnauthenticated):
		return "unauthenticated", "unauthenticated"
	case errors.As(err, &stale):
		return stale.Error(), "conflict"
	case errors.As(err, &ment):
		return ment.Error(), "conflict"
	case errors.As(err, &unknown):
		return unknown.Error(), "not_found"
	case errors.As(err, &check):
		return check.Error(), "invalid"
	case errors.As(err, &unpub):
		return unpub.Error(), "invalid"
	case errors.As(err, &refusal) && refusal.Kind != nil:
		return refusal.Text, kindName(refusal.Kind)
	case errors.As(err, &subject) && (errors.Is(subject, skills.ErrNotFound) || errors.Is(subject, skills.ErrExists)):
		return subject.Error(), kindName(subject.Err)
	}
	for _, m := range []struct {
		target error
		msg    string
		name   string
	}{
		{skills.ErrForbidden, "forbidden", "forbidden"},
		{skills.ErrNotFound, "not found", "not_found"},
		{skills.ErrExists, "already exists", "exists"},
		{skills.ErrInvalid, "invalid input", "invalid"},
		{skills.ErrConflict, "conflict", "conflict"},
		{skills.ErrNotImplemented, "not implemented", "not_implemented"},
	} {
		if errors.Is(err, m.target) {
			return m.msg, m.name
		}
	}
	return "internal error", "internal"
}

func kindName(kind error) string {
	switch {
	case errors.Is(kind, skills.ErrForbidden):
		return "forbidden"
	case errors.Is(kind, skills.ErrNotFound):
		return "not_found"
	case errors.Is(kind, skills.ErrExists):
		return "exists"
	case errors.Is(kind, skills.ErrConflict):
		return "conflict"
	case errors.Is(kind, skills.ErrUnavailable):
		return "unavailable"
	}
	return "invalid"
}

// schemaFor infers the schema of T; the types are fixed at build time, so a
// failure is a programming error.
func schemaFor[T any]() *jsonschema.Schema {
	s, err := jsonschema.For[T](nil)
	if err != nil {
		panic(fmt.Sprintf("schema for %s: %v", reflect.TypeFor[T](), err))
	}
	return s
}

// Handler serves the tools over stateless streamable HTTP: no session state,
// so any replica answers any request. The server object is built per request
// for the caller's tenant and role. The caller authenticates the request
// before it reaches the handler.
func Handler(svc skills.Service, principal PrincipalFunc, log *slog.Logger, opts Options) http.Handler {
	if log == nil {
		log = slog.Default()
	}
	maxBody := opts.MaxBody
	if maxBody <= 0 {
		maxBody = DefaultMaxBody
	}
	inner := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		return build(r.Context(), svc, principal, log, opts, r.Context().Value(instructionsKey{}) != nil)
	}, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, Logger: log, MaxRequestBodyBytes: maxBody})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.Body != nil {
			head, _ := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
			r.Body = struct {
				io.Reader
				io.Closer
			}{io.MultiReader(bytes.NewReader(head), r.Body), r.Body}
			if carriesInstructions(head) {
				r = r.WithContext(context.WithValue(r.Context(), instructionsKey{}, true))
			}
		}
		inner.ServeHTTP(w, r)
	})
}

type instructionsKey struct{}

// carriesInstructions reports whether a JSON-RPC body holds a request whose
// answer carries the instructions: initialize, or server/discover of the newer protocol.
func carriesInstructions(body []byte) bool {
	body = bytes.TrimSpace(body)
	var msgs []struct {
		Method string `json:"method"`
	}
	if len(body) > 0 && body[0] == '[' {
		_ = json.Unmarshal(body, &msgs)
	} else {
		var m struct {
			Method string `json:"method"`
		}
		_ = json.Unmarshal(body, &m)
		msgs = append(msgs, m)
	}
	for _, m := range msgs {
		if m.Method == "initialize" || m.Method == "server/discover" {
			return true
		}
	}
	return false
}
