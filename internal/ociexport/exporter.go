package ociexport

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/skills"
)

// Source is what the exporter reads and records through; *engine.Engine is one.
type Source interface {
	UnexportedVersions(ctx context.Context) ([]engine.VersionRef, error)
	SetArtifact(ctx context.Context, t skills.TenantID, skill string, version int, ref string) error
	GetSkill(ctx context.Context, p skills.Principal, name string, version int) (skills.SkillDoc, error)
	GetFile(ctx context.Context, p skills.Principal, name, path string, version int) (skills.File, error)
}

// Exporter pushes the current published version of every skill that has no
// artifact to <Registry>/<Repository>/<tenant>/<skill>:v<version> and records
// the digest reference.
type Exporter struct {
	Engine     Source
	Registry   string
	Repository string
	Auth       authn.Authenticator
	Interval   time.Duration
	Log        *slog.Logger
}

// Run passes now and then every Interval until ctx ends.
func (x *Exporter) Run(ctx context.Context) {
	tick := time.NewTicker(x.Interval)
	defer tick.Stop()
	for {
		if err := x.Pass(ctx); err != nil && ctx.Err() == nil {
			x.Log.Error("oci export pass failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// Pass exports every version still without an artifact. A version that fails is
// logged and left for the next pass; only a failure to list them is an error.
func (x *Exporter) Pass(ctx context.Context) error {
	refs, err := x.Engine.UnexportedVersions(ctx)
	if err != nil {
		return err
	}
	for _, r := range refs {
		if err := x.export(ctx, r); err != nil {
			x.Log.Warn("oci export skipped", "tenant", r.Tenant, "skill", r.Skill, "version", r.Version, "err", err)
		}
	}
	return nil
}

func (x *Exporter) export(ctx context.Context, r engine.VersionRef) error {
	p := skills.Principal{Subject: "exporter", TenantID: r.Tenant, AllGroups: true}
	doc, err := x.Engine.GetSkill(ctx, p, r.Skill, r.Version)
	if err != nil {
		return err
	}
	files := []File{{Path: "SKILL.md", Content: []byte(doc.Markdown)}}
	for _, fi := range doc.Files {
		f, err := x.Engine.GetFile(ctx, p, r.Skill, fi.Path, r.Version)
		if err != nil {
			return err
		}
		files = append(files, File{Path: fi.Path, Content: f.Content, Executable: fi.Executable})
	}
	img, err := Build(files)
	if err != nil {
		return err
	}
	ref, err := Push(ctx, img, fmt.Sprintf("%s/%s/%s/%s:v%d", x.Registry, x.Repository, r.Tenant, r.Skill, r.Version), x.Auth)
	if err != nil {
		return err
	}
	return x.Engine.SetArtifact(ctx, r.Tenant, r.Skill, r.Version, ref)
}
