package ociexport

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/skills"
)

// Source is what the exporter reads and records through; *engine.Engine is one.
type Source interface {
	CurrentVersions(ctx context.Context) ([]engine.VersionRef, error)
	SetArtifact(ctx context.Context, t skills.TenantID, skill string, version int, ref, dir string) error
	Skills(ctx context.Context, p skills.Principal, f skills.SkillFilter) ([]skills.SkillSummary, error)
	GetSkill(ctx context.Context, p skills.Principal, name string, version int) (skills.SkillDoc, error)
	GetFile(ctx context.Context, p skills.Principal, name, path string, version int) (skills.File, error)
}

// Exporter pushes, for every category that has a current published version
// without an artifact, one image of all its current published skills to
// <Registry>/<Repository>/<tenant>/categories/<category>:d-<digest> and records
// the digest reference on each of them.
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

type group struct {
	tenant   skills.TenantID
	category string
}

// Pass exports the bundle of every category that holds a current version that
// is stale: never exported, exported under another name, or exported in the
// bundle of another category. The category it left is bundled again too, since
// its bundle still holds the skill. A bundle that fails is logged and left for
// the next pass; only a failure to list the versions is an error.
func (x *Exporter) Pass(ctx context.Context) error {
	refs, err := x.Engine.CurrentVersions(ctx)
	if err != nil {
		return err
	}
	var groups []group
	add := func(g group) {
		if g.category != "" && !slices.Contains(groups, g) {
			groups = append(groups, g)
		}
	}
	for _, r := range refs {
		base := fmt.Sprintf("%s/%s/%s/categories/", x.Registry, x.Repository, r.Tenant)
		if r.Artifact != "" && r.ArtifactPath == r.Skill && strings.HasPrefix(r.Artifact, base+r.Category+"@") {
			continue
		}
		add(group{r.Tenant, r.Category})
		if left, ok := strings.CutPrefix(r.Artifact, base); ok {
			add(group{r.Tenant, strings.SplitN(left, "@", 2)[0]})
		}
	}
	for _, g := range groups {
		if err := x.bundle(ctx, g); err != nil {
			x.Log.Warn("oci export skipped", "tenant", g.tenant, "category", g.category, "err", err)
		}
	}
	return nil
}

// bundle pushes one image with a directory per current published skill of the
// category and records it on each of them.
func (x *Exporter) bundle(ctx context.Context, g group) error {
	p := skills.Principal{Subject: "exporter", TenantID: g.tenant, AllGroups: true}
	list, err := x.Engine.Skills(ctx, p, skills.SkillFilter{Category: g.category})
	if err != nil {
		return err
	}
	var files []File
	var members []skills.SkillSummary
	for _, s := range list {
		fs, err := x.skillFiles(ctx, p, s)
		if err != nil {
			x.Log.Warn("oci export left a skill out of its bundle", "tenant", g.tenant, "skill", s.Name, "err", err)
			continue
		}
		files, members = append(files, fs...), append(members, s)
	}
	if len(members) == 0 {
		return nil
	}
	img, err := Build(files)
	if err != nil {
		return err
	}
	d, err := img.Digest()
	if err != nil {
		return err
	}
	ref, err := Push(ctx, img, fmt.Sprintf("%s/%s/%s/categories/%s:d-%s", x.Registry, x.Repository, g.tenant, g.category, d.Hex[:12]), x.Auth)
	if err != nil {
		return err
	}
	for _, s := range members {
		if err := x.Engine.SetArtifact(ctx, g.tenant, s.Name, s.Version, ref, s.Name); err != nil {
			return err
		}
	}
	return nil
}

// skillFiles is the files of the current version of s under the directory s.Name,
// with the header of SKILL.md normalized.
func (x *Exporter) skillFiles(ctx context.Context, p skills.Principal, s skills.SkillSummary) ([]File, error) {
	doc, err := x.Engine.GetSkill(ctx, p, s.Name, s.Version)
	if err != nil {
		return nil, err
	}
	md, err := Normalize([]byte(doc.Markdown))
	if err != nil {
		return nil, err
	}
	files := []File{{Path: s.Name + "/SKILL.md", Content: md}}
	for _, fi := range doc.Files {
		f, err := x.Engine.GetFile(ctx, p, s.Name, fi.Path, s.Version)
		if err != nil {
			return nil, err
		}
		files = append(files, File{Path: s.Name + "/" + fi.Path, Content: f.Content, Executable: fi.Executable})
	}
	return files, nil
}
