package engine_test

import (
	"testing"

	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/skills"
)

func summaryNamed(t *testing.T, e *engine.Engine, name string) skills.SkillSummary {
	t.Helper()
	for _, s := range must(e.Skills(t.Context(), reader(), skills.SkillFilter{})) {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("no skill %s", name)
	return skills.SkillSummary{}
}

func TestArtifactShownOnSkillAndVersions(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		mk(t, e, "a", "git", "# A\r\n\r\nText.\r\n")
		publish(t, e, w, "a", 1)
		if got := summaryNamed(t, e, "a").Artifact; got != "" {
			t.Fatalf("artifact before export = %q", got)
		}
		ok(t, e.SetArtifact(ctx, tenantA, "a", 1, "reg/x/a@sha256:one", "a"))
		if got := summaryNamed(t, e, "a").Artifact; got != "reg/x/a@sha256:one" {
			t.Errorf("list artifact = %q", got)
		}
		if got := summaryNamed(t, e, "a").ArtifactPath; got != "a" {
			t.Errorf("list artifact path = %q", got)
		}
		if got := must(e.GetSkill(ctx, reader(), "a", 0)).Artifact; got != "reg/x/a@sha256:one" {
			t.Errorf("get artifact = %q", got)
		}
		putFile(t, e, w, "a", "extra.txt", []byte("x"))
		publish(t, e, w, "a", 2)
		if got := summaryNamed(t, e, "a").Artifact; got != "" {
			t.Errorf("v2 artifact before export = %q", got)
		}
		vs := must(e.Versions(ctx, reader(), "a"))
		if vs[0].Artifact != "" || vs[1].Artifact != "reg/x/a@sha256:one" {
			t.Errorf("versions = %+v", vs)
		}
		ok(t, e.SetArtifact(ctx, tenantA, "a", 2, "reg/x/a@sha256:two", "a"))
		if got := summaryNamed(t, e, "a").Artifact; got != "reg/x/a@sha256:two" {
			t.Errorf("v2 artifact = %q", got)
		}
	})
}

func TestCurrentVersionsWithArtifacts(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		mk(t, e, "a", "git", "# A\r\n\r\nText.\r\n")
		mk(t, e, "b", "git", "# B\r\n\r\nText.\r\n")
		mk(t, e, "draft", "git", "# D\r\n\r\nText.\r\n")
		publish(t, e, w, "a", 1)
		publish(t, e, w, "b", 1)
		putFile(t, e, w, "b", "extra.txt", []byte("x"))
		publish(t, e, w, "b", 2)
		ok(t, e.SetArtifact(ctx, tenantA, "a", 1, "reg/a@sha256:one", "a"))
		got := must(e.CurrentVersions(ctx))
		if len(got) != 2 || got[0] != (engine.VersionRef{Tenant: tenantA, Skill: "a", Version: 1, Category: "git", Artifact: "reg/a@sha256:one", ArtifactPath: "a"}) ||
			got[1] != (engine.VersionRef{Tenant: tenantA, Skill: "b", Version: 2, Category: "git"}) {
			t.Fatalf("current = %+v", got)
		}
	})
}
