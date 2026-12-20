package cli

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/spf13/cobra"

	"github.com/szymonrychu/any-skills/internal/api"
	"github.com/szymonrychu/any-skills/internal/auth"
	"github.com/szymonrychu/any-skills/internal/config"
	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/ghskills"
	"github.com/szymonrychu/any-skills/internal/mcpserver"
	"github.com/szymonrychu/any-skills/internal/ociexport"
	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/tenancyfeed"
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
			if cfg.Server.Has(config.RoleAPI) {
				if err := api.CheckBind(cfg.Views.Listen, cfg.Auth.OIDC.Issuer != "", insecure); err != nil {
					return &ConfigError{Err: err}
				}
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
	e, err := engine.New(ctx, cfg, tenant, engine.WithGitHub(ghskills.New(nil)), engine.WithAgentRepos(cfg.Import.AgentRepos))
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
		o.Auth, o.Identify, o.Tenants = v.Authenticate, v.Identify, v.Listing
		o.Resource = api.NewProtectedResource(cfg.Server.PublicURL, iss)
		if f := cfg.Tenancy.Feed; f.URL != "" {
			follower := tenancyfeed.New(tenancyfeed.Options{
				URL: f.URL, TokenFile: f.TokenFile, Every: f.Every, Stale: f.Stale, Groups: f.Groups, Reserved: f.Reserved,
				Declared: cfg.Tenancy.Tenants, Log: log,
				Swap: func(list []config.TenantConfig) { v.SetTenants(list); e.SetTenants(list) },
			})
			fctx, stop := context.WithCancel(ctx)
			done := make(chan struct{})
			defer func() { <-done }()
			defer stop()
			go func() { defer close(done); follower.Run(fctx) }()
		}
		if cfg.Server.Has(config.RoleUI) {
			login, err = web.NewOIDC(ctx, web.OIDCConfig{
				Issuer: iss, ClientID: cfg.Auth.OIDC.ClientID, RedirectURL: strings.TrimRight(cfg.Server.PublicURL, "/") + "/auth/callback",
				SessionKey: cfg.UI.SessionKey, Sessions: e.Sessions(), SigningAlgs: auth.SigningAlgs,
				Map: v.MapClaims, Select: v.Select, Tenants: v.Tenants, Resolve: e.Resolve, Log: log,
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
		o.MCP = mcpserver.Handler(e, func(ctx context.Context) (skills.Principal, error) {
			if p, ok := api.PrincipalFrom(ctx); ok {
				return p, nil
			}
			return skills.Principal{}, &skills.Unauthenticated{Reason: "no principal"}
		}, log, mcpserver.Options{InstructionsLimit: cfg.Server.InstructionsLimit})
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
	srv := api.New(o)
	var viewsAddr string
	if cfg.Server.Has(config.RoleAPI) {
		vln, err := net.Listen("tcp", cfg.Views.Listen)
		if err != nil {
			_ = ln.Close()
			return err
		}
		viewsAddr = vln.Addr().String()
		if o := cfg.Export.OCI; o.Registry != "" {
			x := &ociexport.Exporter{Engine: e, Registry: o.Registry, Repository: o.Repository, Interval: o.Interval, Log: log,
				Auth: authn.FromConfig(authn.AuthConfig{Username: os.Getenv(o.UsernameEnv), Password: os.Getenv(o.PasswordEnv)})}
			xctx, stop := context.WithCancel(ctx)
			done := make(chan struct{})
			defer func() { <-done }()
			defer stop()
			go func() { defer close(done); x.Run(xctx) }()
		}
		views := &http.Server{Handler: web.NewViews(web.Options{Service: e, Auth: o.Auth, Log: log}, srv.Fail), ReadHeaderTimeout: 10 * time.Second}
		go func() { _ = views.Serve(vln) }()
		defer func() {
			sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_ = views.Shutdown(sctx)
		}()
	}
	log.Info("serving", "addr", ln.Addr().String(), "views", viewsAddr, "roles", cfg.Server.Roles)
	return srv.Serve(ctx, ln)
}
