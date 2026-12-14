package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/szymonrychu/any-skills/internal/config"
	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/skills"
)

// depsKey carries the root collaborators in the command context.
type depsKey struct{}

// WithRemote injects the client used when remote.url is set; it returns the
// service and the principal to call it as.
func WithRemote(f func(cfg *config.Config) (skills.Service, skills.Principal, error)) RootOption {
	return func(d *rootDeps) { d.remote = f }
}

// openService picks the target of a data command: the remote client when
// remote.url is set, else the local engine.
func openService(cmd *cobra.Command) (skills.Service, skills.Principal, func() error, error) {
	cfg, err := loadConfig(cmd)
	if err != nil {
		return nil, skills.Principal{}, nil, err
	}
	deps, _ := cmd.Context().Value(depsKey{}).(*rootDeps)
	tenant, err := localTenant(cmd)
	if err != nil {
		return nil, skills.Principal{}, nil, err
	}
	if cfg.Remote.URL == "" {
		e, err := engine.New(cmd.Context(), cfg, tenant)
		if err != nil {
			return nil, skills.Principal{}, nil, err
		}
		return e, e.LocalPrincipal(), e.Close, nil
	}
	if deps == nil || deps.remote == nil {
		return nil, skills.Principal{}, nil, &ConfigError{Err: errors.New("remote.url is set but no remote client is available")}
	}
	svc, p, err := deps.remote(cfg)
	if err != nil {
		if errors.Is(err, config.ErrInvalid) {
			err = &ConfigError{Err: err}
		}
		return nil, skills.Principal{}, nil, err
	}
	if t, ok := svc.(interface{ WithTenant(string) skills.Service }); ok && tenant != "" {
		svc = t.WithTenant(tenant)
	}
	return svc, p, func() error { return nil }, nil
}

// withService opens the service for one command run and closes it after.
func withService(cmd *cobra.Command, f func(ctx context.Context, svc skills.Service, p skills.Principal) error) (err error) {
	svc, p, closeFn, err := openService(cmd)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, closeFn()) }()
	return f(cmd.Context(), svc, p)
}

// result is what a data command produces: the value for -o json and its text
// rendering.
type result struct {
	v    any
	text func(w io.Writer) error
}

// line renders v as one formatted text line.
func line(v any, format string, a ...any) (result, error) {
	return result{v, func(w io.Writer) error { _, err := fmt.Fprintf(w, format, a...); return err }}, nil
}

// serve runs f against the service and prints its result in the chosen format.
func serve(cmd *cobra.Command, f func(ctx context.Context, svc skills.Service, p skills.Principal) (result, error)) error {
	return withService(cmd, func(ctx context.Context, svc skills.Service, p skills.Principal) error {
		r, err := f(ctx, svc, p)
		if err != nil {
			return err
		}
		return printResult(cmd, r.v, r.text)
	})
}

// rows renders one tab-separated line per item.
func rows[T any](v []T, cell func(T) []any) result {
	return result{v, func(w io.Writer) error {
		for _, it := range v {
			if _, err := fmt.Fprintln(w, tabbed(cell(it))); err != nil {
				return err
			}
		}
		return nil
	}}
}

func tabbed(cells []any) string {
	parts := make([]string, len(cells))
	for i, c := range cells {
		parts[i] = fmt.Sprint(c)
	}
	return strings.Join(parts, "\t")
}

func newWhoamiCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "whoami",
		Short: "Print the principal commands run as (subject, tenant, groups, admin)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return serve(cmd, func(ctx context.Context, svc skills.Service, p skills.Principal) (result, error) {
				who, err := svc.Whoami(ctx, p)
				if err != nil {
					return result{}, err
				}
				return line(who, "%s\ttenant=%s\tgroups=%v\tadmin=%t\n", who.Subject, who.TenantID, who.Groups, who.Admin)
			})
		},
	}
}
