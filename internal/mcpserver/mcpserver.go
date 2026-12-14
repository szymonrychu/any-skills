// Package mcpserver exposes skills.Service as MCP tools on the official go-sdk,
// over stdio and stateless streamable HTTP. Every call runs through the
// Service with the caller's principal; this package never decides authorization.
package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/version"
)

// DefaultMaxBody bounds one HTTP request body when Options.MaxBody is zero.
const DefaultMaxBody = 8 << 20

// Options tune the server.
type Options struct {
	// Instructions is sent to every client in the initialize result; empty sends none.
	Instructions string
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

// toolSets register the tools of the server; each calls add. There are none yet.
var toolSets []func(s *mcp.Server, t tools)

// New builds the MCP server with the tools over svc. principal resolves the
// caller of each call; log gets only error categories, never tool arguments.
func New(svc skills.Service, principal PrincipalFunc, log *slog.Logger, opts Options) *mcp.Server {
	if log == nil {
		log = slog.Default()
	}
	s := mcp.NewServer(&mcp.Implementation{Name: "any-skills", Version: version.Version}, &mcp.ServerOptions{Logger: log, Instructions: opts.Instructions})
	t := tools{svc: svc, principal: principal, log: log}
	for _, register := range toolSets {
		register(s, t)
	}
	return s
}

// add registers f as a tool; it resolves the principal and turns a service
// error into a tool error with a fixed public message (store errors wrap ids
// and SQL text that must not reach the client).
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
			out, err = f(ctx, p, in)
		}
		if err != nil {
			return nil, out, t.public(tool.Name, err)
		}
		return nil, out, nil
	})
}

func (t tools) public(tool string, err error) error {
	for _, m := range []struct {
		target error
		msg    string
		detail bool // the sentinel's own wrapped detail is safe: it comes from the domain rules
	}{
		{skills.ErrUnauthenticated, "unauthenticated", false},
		{skills.ErrForbidden, "forbidden", false},
		{skills.ErrNotFound, "not found", false},
		{skills.ErrExists, "already exists", false},
		{skills.ErrInvalid, "invalid input", true},
		{skills.ErrConflict, "conflict", true},
		{skills.ErrNotImplemented, "not implemented", false},
	} {
		if errors.Is(err, m.target) {
			t.log.Info("tool call rejected", "tool", tool, "reason", m.msg)
			if m.detail {
				return err
			}
			if se := (*skills.SubjectError)(nil); errors.As(err, &se) {
				return errors.New(m.msg + ": " + se.Subject)
			}
			return errors.New(m.msg)
		}
	}
	t.log.Error("tool call failed", "tool", tool, "error", err)
	return errors.New("internal error")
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
// so any replica answers any request. The caller authenticates the request
// before it reaches the handler.
func Handler(svc skills.Service, principal PrincipalFunc, log *slog.Logger, opts Options) http.Handler {
	s := New(svc, principal, log, opts)
	maxBody := opts.MaxBody
	if maxBody <= 0 {
		maxBody = DefaultMaxBody
	}
	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s },
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, Logger: log, MaxRequestBodyBytes: maxBody})
}
