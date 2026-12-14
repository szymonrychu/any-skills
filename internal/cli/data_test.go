package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/szymonrychu/any-skills/internal/cli"
	"github.com/szymonrychu/any-skills/internal/config"
	"github.com/szymonrychu/any-skills/internal/skills"
)

// session runs commands against one temp data dir, so state persists between calls.
type session struct {
	t     *testing.T
	yaml  string
	stdin string
	opts  []cli.RootOption
}

func newSession(t *testing.T, extraYAML string) *session {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "xdg"))
	for _, k := range []string{"ANY_SKILLS_DIR", "ANY_SKILLS_CONFIG", "ANY_SKILLS_TENANT"} {
		t.Setenv(k, "")
	}
	t.Chdir(dir)
	return &session{t: t, yaml: "data_dir: " + filepath.Join(dir, "data") + "\n" + extraYAML}
}

func (s *session) run(args ...string) (string, error) {
	s.t.Helper()
	cfg := filepath.Join(s.t.TempDir(), "cfg.yaml")
	if err := os.WriteFile(cfg, []byte(s.yaml), 0o600); err != nil {
		s.t.Fatal(err)
	}
	var out bytes.Buffer
	cmd := cli.NewRootCmd(s.opts...)
	cmd.SetOut(&out)
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetIn(strings.NewReader(s.stdin))
	cmd.SetArgs(append([]string{"--config", cfg}, args...))
	err := cmd.Execute()
	return out.String(), err
}

func (s *session) mustRun(args ...string) string {
	s.t.Helper()
	out, err := s.run(args...)
	if err != nil {
		s.t.Fatalf("%v: %v", args, err)
	}
	return out
}

func TestSpecCreateGetJSON(t *testing.T) {
	s := newSession(t, "")
	s.mustRun("spec", "create", "alpha", "--title", "Alpha", "--label", "x", "--label", "y")
	var v skills.SpecView
	if err := json.Unmarshal([]byte(s.mustRun("-o", "json", "spec", "get", "alpha")), &v); err != nil {
		t.Fatal(err)
	}
	if v.Spec.Name != "alpha" || v.Spec.Title != "Alpha" || v.Spec.Status != skills.SpecDraft || len(v.Spec.Labels) != 2 {
		t.Fatalf("view %+v", v)
	}
	if out := s.mustRun("spec", "list", "--label", "x"); !strings.Contains(out, "alpha") {
		t.Fatalf("list %q", out)
	}
	if out := s.mustRun("spec", "list", "--status", "done"); out != "" {
		t.Fatalf("filtered list %q", out)
	}
}

func TestDocPutFromStdinAndGetLatest(t *testing.T) {
	s := newSession(t, "")
	s.mustRun("spec", "create", "alpha", "--title", "A")
	for _, body := range []string{"first\n", "second\n"} {
		s.stdin = body
		s.mustRun("doc", "put", "alpha", "retro", "--file", "-")
	}
	if out := s.mustRun("doc", "get", "alpha", "retro"); out != "# Retro\n\nsecond\n" {
		t.Fatalf("latest %q", out)
	}
	if out := s.mustRun("doc", "get", "alpha", "retro", "--version", "1"); out != "# Retro\n\nfirst\n" {
		t.Fatalf("v1 %q", out)
	}
	if out := s.mustRun("doc", "versions", "alpha", "retro"); !strings.HasPrefix(out, "v2") || !strings.Contains(out, "v1") {
		t.Fatalf("versions %q", out)
	}
}

func TestDocPutBuildsCardsAndOutlineImport(t *testing.T) {
	s := newSession(t, "")
	s.mustRun("spec", "create", "alpha", "--title", "A")
	s.stdin = "# Runbook\n\n## Deploy\n\nx\n"
	s.mustRun("doc", "put", "alpha", "runbook", "--file", "-")
	if out := s.mustRun("outline", "get", "alpha", "runbook"); !strings.Contains(out, "Runbook") || !strings.Contains(out, "Deploy") {
		t.Fatalf("outline %q", out)
	}
	if _, err := s.run("outline", "import", "alpha", "runbook", "--from-document"); err == nil || !strings.Contains(err.Error(), "replace") {
		t.Fatalf("import over a tree: %v", err)
	}
	s.stdin = "# Other\n"
	if out := s.mustRun("outline", "import", "alpha", "runbook", "--file", "-", "--replace"); out != "imported 1 cards\n" {
		t.Fatalf("import %q", out)
	}
}

func TestDocPutImplPlanNeedsHeader(t *testing.T) {
	s := newSession(t, "")
	s.mustRun("spec", "create", "alpha", "--title", "A")
	s.stdin = "steps"
	_, err := s.run("doc", "put", "alpha", "impl_plan", "--file", "-")
	if cli.ExitCode(err) != cli.ExitUsage {
		t.Fatalf("err %v", err)
	}
	header := filepath.Join(t.TempDir(), "h.json")
	if err := os.WriteFile(header, []byte(`{"goal":"g","architecture":"a","tech_stack":"t","constraints":["c"],"review_focus":["r"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s.mustRun("doc", "put", "alpha", "impl_plan", "--file", "-", "--header", header)
	var d skills.Document
	if err := json.Unmarshal([]byte(s.mustRun("-o", "json", "doc", "get", "alpha", "impl_plan")), &d); err != nil || d.ImplPlan == nil || d.ImplPlan.Goal != "g" {
		t.Fatalf("doc %+v err %v", d, err)
	}
}

func TestApproveMovesReviewToApproved(t *testing.T) {
	s := newSession(t, "")
	s.mustRun("spec", "create", "alpha", "--title", "A")
	s.mustRun("card", "add", "alpha", "plan", "--title", "Plan")
	s.mustRun("outline", "publish", "alpha", "plan")
	s.mustRun("spec", "update", "alpha", "--status", "review")
	s.mustRun("approve", "alpha", "--verdict", "approve", "--note", "ok")
	var v skills.SpecView
	if err := json.Unmarshal([]byte(s.mustRun("-o", "json", "spec", "get", "alpha")), &v); err != nil {
		t.Fatal(err)
	}
	if v.Spec.Status != skills.SpecApproved || v.Approval == nil || v.Approval.Note != "ok" {
		t.Fatalf("view %+v", v)
	}
	if out := s.mustRun("approvals", "alpha"); !strings.HasPrefix(out, "approve") {
		t.Fatalf("approvals %q", out)
	}
	if _, err := s.run("approve", "alpha", "--verdict", "maybe"); cli.ExitCode(err) != cli.ExitUsage {
		t.Fatalf("bad verdict err %v", err)
	}
}

func TestForbiddenIsRuntimeExit1(t *testing.T) {
	s := newSession(t, "local: {principal: {subject: nobody, groups: [x]}}\naccess: {readers: [r], writers: [w]}\n")
	_, err := s.run("spec", "create", "alpha", "--title", "A")
	if !errors.Is(err, skills.ErrForbidden) || cli.ExitCode(err) != cli.ExitRuntime {
		t.Fatalf("err %v", err)
	}
}

// remoteWho answers Whoami with the principal it is given.
type remoteWho struct{ skills.Service }

func (remoteWho) Whoami(_ context.Context, p skills.Principal) (skills.Principal, error) { return p, nil }

func TestRemoteUsedWhenURLSet(t *testing.T) {
	s := newSession(t, "remote: {url: 'https://skills.example'}\n")
	var gotURL string
	s.opts = []cli.RootOption{cli.WithRemote(func(cfg *config.Config) (skills.Service, skills.Principal, error) {
		gotURL = cfg.Remote.URL
		return remoteWho{}, skills.Principal{Subject: "remote-user", TenantID: "t"}, nil
	})}
	out := s.mustRun("-o", "json", "whoami")
	if gotURL != "https://skills.example" || !strings.Contains(out, "remote-user") {
		t.Fatalf("url %q out %q", gotURL, out)
	}
	s2 := newSession(t, "remote: {url: 'https://skills.example'}\n")
	if _, err := s2.run("whoami"); cli.ExitCode(err) != cli.ExitConfig {
		t.Fatalf("no client err %v", err)
	}
}
