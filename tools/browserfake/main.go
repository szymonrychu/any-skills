// Command browserfake is the server of the import steps in tools/editor/test.mjs:
// the web UI and the HTTP API on SQLite and the local principal, with a fake
// GitHub (the one of the Go tests) in place of the real one, so the browser
// steps never touch the network. It serves the made-up repository
// example-org/skills at the versions v1 and v2 (also main).
//
// With -oidc-ttl it serves the same UI behind a sign-in against an in-process
// OIDC issuer that approves at once, with a web session that lasts that long,
// so a browser step can let the session end. The issuer is the one of the Go
// tests; it listens on loopback only.
//
// Usage: browserfake -listen 127.0.0.1:PORT -db file:/path/test.db [-oidc-ttl 4s]
package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"strings"
	"testing"
	"time"

	"github.com/szymonrychu/any-skills/internal/api"
	"github.com/szymonrychu/any-skills/internal/auth"
	"github.com/szymonrychu/any-skills/internal/auth/authtest"
	"github.com/szymonrychu/any-skills/internal/config"
	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/ghskills"
	"github.com/szymonrychu/any-skills/internal/ghskills/ghskillstest"
	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/web"
)

// tb stands in for a test. A failure is logged
// and ends the process with a non-zero status. Only the methods below exist.
type tb struct{ testing.TB }

func (tb) Helper()        {}
func (tb) Cleanup(func()) {}
func (tb) Fatalf(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "browserfake: "+format+"\n", a...)
	os.Exit(1)
}
func (t tb) Fatal(a ...any)                 { t.Fatalf("%s", fmt.Sprint(a...)) }
func (t tb) Errorf(format string, a ...any) { t.Fatalf(format, a...) }

var (
	shaV1 = strings.Repeat("a", 40)
	shaV2 = strings.Repeat("b", 40)
)

func md(name, desc, body string) []byte {
	return []byte("---\nname: " + name + "\ndescription: " + desc + "\n---\n\n" + body)
}

func fixture(v int) []ghskillstest.Entry {
	tdd, review := "# Cycle\n\nRed, green.\n", "# Steps\n\nLook.\n"
	if v == 2 {
		tdd, review = "# Cycle\n\nRed, green, refactor.\n", "# Steps\n\nLook twice.\n"
	}
	return []ghskillstest.Entry{
		{Path: "engineering/tdd/SKILL.md", Content: md("tdd", "Use <b>bold</b> when testing.", tdd)},
		{Path: "engineering/tdd/scripts/run.sh", Content: []byte("#!/bin/sh\necho hi\n"), Mode: 0o755},
		{Path: "engineering/review/SKILL.md", Content: md("review", "Use when reviewing.", review)},
		{Path: "misc/same/SKILL.md", Content: md("same", "Use when the same.", "# Same\n\nText.\n")},
		{Path: "misc/notes/SKILL.md", Content: []byte("---\nname: notes\ndescription: Use when: writing notes\n---\n\n# Notes\n\nText.\n")},
		{Path: "tools/bad/SKILL.md", Content: []byte("---\nname: bad\n---\n\n# Bad\n")},
	}
}

func main() {
	listen := flag.String("listen", "127.0.0.1:0", "listen address")
	db := flag.String("db", "", "SQLite url, file:/path")
	ttl := flag.Duration("oidc-ttl", 0, "serve behind an in-process OIDC sign-in whose sessions end after this long unused (the issuer decides; tokens last as long)")
	flag.Parse()
	if err := run(*listen, *db, *ttl); err != nil {
		fmt.Fprintln(os.Stderr, "browserfake:", err)
		os.Exit(1)
	}
}

func run(listen, db string, ttl time.Duration) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	cfg := config.Default()
	cfg.Database = config.Database{Driver: "sqlite", URL: db}
	if ttl > 0 {
		cfg.Access.Admins = []string{"admins"} // the signed-in user of -oidc-ttl
	}
	f := ghskillstest.Server(tb{}, "example-org/skills", map[string]string{"v1": shaV1, "v2": shaV2, "main": shaV2},
		map[string][]ghskillstest.Entry{shaV1: fixture(1), shaV2: fixture(2)})
	e, err := engine.New(ctx, &cfg, "", engine.WithGitHub(ghskills.New(f)))
	if err != nil {
		return err
	}
	defer func() { _ = e.Close() }()
	auth := api.Local(e.LocalPrincipal())
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		return err
	}
	opt := web.Options{Service: e, Auth: auth}
	if ttl > 0 {
		if opt, err = signIn(ctx, &cfg, e, ln.Addr().String(), ttl); err != nil {
			return err
		}
	}
	return api.New(api.Options{Service: e, Auth: auth, Ready: e.Ping, UI: web.New(opt)}).Serve(ctx, ln)
}

// signIn puts the UI behind an OIDC sign-in whose user alice is an admin of the
// one tenant, and seeds a skill whose card holds CRLF line breaks.
func signIn(ctx context.Context, cfg *config.Config, e *engine.Engine, addr string, ttl time.Duration) (web.Options, error) {
	iss := authtest.New(tb{})
	iss.SetLogin(map[string]any{"sub": "alice", "groups": []string{"admins"}})
	iss.SetLifetimes(ttl, ttl)
	iss.SetRotation(true)
	cfg.Auth.OIDC = config.OIDC{Issuer: iss.URL, Audience: authtest.Audience, ClientID: "any-skills-ui"}
	cfg.Auth.Claims.Groups = "groups"
	v, err := auth.New(ctx, cfg.Auth, cfg.Tenancy, e.Resolve)
	if err != nil {
		return web.Options{}, err
	}
	login, err := web.NewOIDC(ctx, web.OIDCConfig{
		Issuer: iss.URL, ClientID: "any-skills-ui", RedirectURL: "http://" + addr + "/auth/callback", SessionKey: strings.Repeat("k", 32),
		SigningAlgs: auth.SigningAlgs, Map: v.MapClaims, Select: v.Select, Tenants: v.Tenants, Resolve: e.Resolve, Sessions: e.Sessions(),
	})
	if err != nil {
		return web.Options{}, err
	}
	p := skills.Principal{Subject: "seed", TenantID: skills.TenantID(cfg.Tenancy.DefaultTenant), Admin: true}
	if _, err := e.CreateCategory(ctx, p, "tools"); err != nil {
		return web.Options{}, err
	}
	if _, err := e.CreateSkill(ctx, p, skills.SkillInput{Name: "notes", Description: "Notes", Category: "tools",
		Markdown: "# Notes\n\nTop.\n\n## Crlf\r\n\r\nalpha\r\nbeta\r\n"}); err != nil {
		return web.Options{}, err
	}
	return web.Options{Service: e, Auth: v.Authenticate, OIDC: login}, nil
}
