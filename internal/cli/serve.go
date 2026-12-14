package cli

import (
	"context"
	"errors"
	"net"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/szymonrychu/any-skills/internal/api"
	"github.com/szymonrychu/any-skills/internal/auth"
	"github.com/szymonrychu/any-skills/internal/config"
	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/mcpserver"
	"github.com/szymonrychu/any-skills/internal/ragpush"
	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/web"
)

// WithOnListen registers a callback that serve calls with the bound address
// once it listens (tests use it to find the port of ":0").
func WithOnListen(f func(net.Addr)) RootOption {
	return func(d *rootDeps) { d.onListen = f }
}

func newServeCmd(deps *rootDeps) *cobra.Command {
	var listen string
	var insecure bool
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Run the HTTP service (API, MCP and web UI, per server.roles)",
		Long: "Serve the HTTP API, the MCP endpoint and the web UI, as selected by server.roles.\n\n" +
			"With auth.oidc.issuer set every request needs a bearer token from that issuer. Without it every client acts as the local principal, " +
			"so a listen address that is not loopback is refused unless --insecure is given.\n\n" +
			"A local tenant (--tenant or ANY_SKILLS_TENANT) applies only without an issuer.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := loadConfig(cmd)
			if err != nil {
				return err
			}
			if err := cfg.ValidateServe(); err != nil {
				return &ConfigError{Err: err}
			}
			if cmd.Flags().Changed("listen") {
				cfg.Server.Listen = listen
			}
			if err := api.CheckBind(cfg.Server.Listen, cfg.Auth.OIDC.Issuer != "", insecure); err != nil {
				return &ConfigError{Err: err}
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			return runServe(ctx, cmd, cfg, deps)
		},
	}
	cmd.Flags().StringVar(&listen, "listen", "", "listen address (overrides server.listen)")
	cmd.Flags().BoolVar(&insecure, "insecure", false, "allow a non-loopback listen address without authentication")
	return cmd
}

func runServe(ctx context.Context, cmd *cobra.Command, cfg *config.Config, deps *rootDeps) (err error) {
	log := NewLogger(cmd.ErrOrStderr(), cfg.Log.Level, cfg.Log.Format)
	if cfg.Remote.URL != "" {
		log.Warn("remote.url is ignored by serve: serve always uses its own database")
	}
	tenant := ""
	if cfg.Auth.OIDC.Issuer == "" {
		if tenant, err = localTenant(cmd); err != nil {
			return err
		}
	}
	e, err := engine.New(ctx, cfg, tenant)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, e.Close()) }()
	o := api.Options{Log: log, Ready: e.Ping, Auth: api.Local(e.LocalPrincipal())}
	var login *web.OIDC
	if iss := cfg.Auth.OIDC.Issuer; iss != "" {
		v, err := auth.New(ctx, cfg.Auth, cfg.Tenancy, e.Resolve)
		if err != nil {
			return err
		}
		o.Auth = v.Authenticate
		o.Resource = api.NewProtectedResource(cfg.Server.PublicURL, iss)
		if cfg.Server.Has(config.RoleUI) {
			login, err = web.NewOIDC(ctx, web.OIDCConfig{
				Issuer: iss, ClientID: cfg.Auth.OIDC.ClientID, RedirectURL: strings.TrimRight(cfg.Server.PublicURL, "/") + "/auth/callback",
				SessionKey: cfg.UI.SessionKey, SigningAlgs: auth.SigningAlgs,
				Map: v.MapClaims, Select: v.Select, Tenants: v.Tenants, Resolve: e.Resolve,
			})
			if err != nil {
				return err
			}
		}
	}
	if cfg.Server.Has(config.RoleAPI) {
		o.Service = e
	}
	if cfg.Server.Has(config.RoleMCP) {
		reviewURL := ""
		if cfg.Server.Has(config.RoleUI) {
			reviewURL = cfg.Server.PublicURL
		}
		o.MCP = mcpserver.Handler(e, func(ctx context.Context) (skills.Principal, error) {
			if p, ok := api.PrincipalFrom(ctx); ok {
				return p, nil
			}
			return skills.Principal{}, &skills.Unauthenticated{Reason: "no principal"}
		}, log, mcpserver.Options{Instructions: skills.Instructions(reviewURL)})
	}
	if cfg.Server.Has(config.RoleWorker) {
		p := &ragpush.Pusher{Svc: e, Src: e, HTTP: ragpush.HTTPClient(ctx, cfg.RAG),
			URL: cfg.RAG.URL, Token: cfg.RAG.Token, Collection: cfg.RAG.Collection, Log: log}
		var principals []skills.Principal
		for _, t := range e.Tenants() {
			principals = append(principals, skills.Principal{Subject: "any-skills-worker", TenantID: t, AllGroups: true})
		}
		wctx, stopWorker := context.WithCancel(ctx)
		done := make(chan error, 1)
		go func() { done <- p.Run(wctx, principals, cfg.RAG.Interval) }()
		defer func() { stopWorker(); err = errors.Join(err, <-done) }()
	}
	if cfg.Server.Has(config.RoleUI) {
		o.UI = web.New(web.Options{Service: e, Auth: o.Auth, Resource: o.Resource, OIDC: login, Log: log})
	}
	ln, err := net.Listen("tcp", cfg.Server.Listen)
	if err != nil {
		return err
	}
	if deps.onListen != nil {
		deps.onListen(ln.Addr())
	}
	log.Info("serving", "addr", ln.Addr().String(), "roles", cfg.Server.Roles)
	return api.New(o).Serve(ctx, ln)
}
