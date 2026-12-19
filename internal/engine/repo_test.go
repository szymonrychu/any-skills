package engine_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/szymonrychu/any-skills/internal/catalogue"
	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/ghskills"
	"github.com/szymonrychu/any-skills/internal/ghskills/ghskillstest"
	"github.com/szymonrychu/any-skills/internal/skillmd"
	"github.com/szymonrychu/any-skills/internal/skills"
)

const repo = "owner/repo"

type entry = ghskillstest.Entry

const alphaCRLF = "---\r\nname: alpha\r\ndescription: Alpha does things\r\n---\r\n\r\n# Alpha\r\n\r\nText.\r\n\r\n### Skipped level\r\n\r\nUse /grill-me, not a reference.\r\n"

func e1(path, content string) entry { return entry{Path: path, Content: []byte(content)} }

// v1 and v2 of the made-up repository: alpha is the same in both, beta and
// gamma change, delta and tk are new in v2, gone is only in v1, nodesc has no
// description.
func v1Entries() []entry {
	return []entry{
		e1("skills/eng/alpha/SKILL.md", alphaCRLF),
		{Path: "skills/eng/alpha/scripts/run.sh", Content: []byte("#!/bin/sh\necho hi\n"), Mode: 0o755},
		{Path: "skills/eng/alpha/data.bin", Content: []byte{0, 255, 1, 254, '\r', '\n'}},
		{Path: "skills/eng/beta/SKILL.md", Content: skillMD("beta", "Beta v1", "# Beta\n\nOne.\n")},
		{Path: "skills/eng/beta/old.txt", Content: []byte("only in v1")},
		{Path: "skills/eng/gamma/SKILL.md", Content: skillMD("gamma", "Gamma v1", "# Gamma\n\nOne.\n")},
		{Path: "skills/eng/gone/SKILL.md", Content: skillMD("gone", "Gone", "# Gone\n")},
		{Path: "skills/misc/grill/SKILL.md", Content: []byte("---\nname: grill\ndescription: Grill\ndisable-model-invocation: true\n---\n\n# Grill\n\nAsk /grill-me questions.\n")},
	}
}

func v2Entries() []entry {
	return []entry{
		e1("skills/eng/alpha/SKILL.md", alphaCRLF),
		{Path: "skills/eng/alpha/scripts/run.sh", Content: []byte("#!/bin/sh\necho hi\n"), Mode: 0o755},
		{Path: "skills/eng/alpha/data.bin", Content: []byte{0, 255, 1, 254, '\r', '\n'}},
		{Path: "skills/eng/beta/SKILL.md", Content: skillMD("beta", "Beta v2", "# Beta\n\nTwo.\n")},
		{Path: "skills/eng/beta/new.txt", Content: []byte("only in v2")},
		{Path: "skills/eng/gamma/SKILL.md", Content: skillMD("gamma", "Gamma v2", "# Gamma\n\nTwo.\n")},
		{Path: "skills/eng/delta/SKILL.md", Content: skillMD("delta", "Delta", "# Delta\n")},
		{Path: "skills/eng/tk/SKILL.md", Content: skillMD("tk", "Taken", "# Tk\n")},
		{Path: "skills/eng/nodesc/SKILL.md", Content: []byte("---\nname: nodesc\n---\n\n# No description\n")},
		{Path: "skills/misc/grill/SKILL.md", Content: []byte("---\nname: grill\ndescription: Grill\ndisable-model-invocation: true\n---\n\n# Grill\n\nAsk /grill-me questions.\n")},
	}
}

// fakeRepo is the fake GitHub of repo with tags v1, v2 and a branch main on v1.
func fakeRepo(t *testing.T, extra ...map[string][]entry) (*ghskillstest.Fake, map[string]string) {
	t.Helper()
	refs := map[string]string{"v1": shaV1, "v2": shaV2, "main": shaV1}
	arch := map[string][]entry{shaV1: v1Entries(), shaV2: v2Entries()}
	for _, m := range extra {
		for k, v := range m {
			arch[k] = v
		}
	}
	return ghskillstest.Server(t, repo, refs, arch), refs
}

func picks(paths ...string) []skills.RepoPick {
	out := make([]skills.RepoPick, len(paths))
	for i, p := range paths {
		out[i] = skills.RepoPick{Path: p}
	}
	return out
}

func importV1(t *testing.T, e *engine.Engine, paths ...string) skills.RepoImport {
	t.Helper()
	return must(e.RepoImport(t.Context(), writer(), skills.RepoImportInput{Repo: repo, Version: "v1", SHA: shaV1, Skills: picks(paths...)}))
}

func resultOf(t *testing.T, r skills.RepoImport, path string) skills.RepoResult {
	t.Helper()
	for _, x := range r.Results {
		if x.Path == path {
			return x
		}
	}
	t.Fatalf("no result for %s in %+v", path, r)
	return skills.RepoResult{}
}

func scanOf(t *testing.T, e *engine.Engine, version string) skills.RepoScan {
	t.Helper()
	return must(e.RepoScan(t.Context(), writer(), skills.RepoScanInput{Repo: repo, Version: version}))
}

func statusOf(t *testing.T, s skills.RepoScan, path string) skills.RepoSkill {
	t.Helper()
	for _, x := range s.Skills {
		if x.Path == path {
			return x
		}
	}
	t.Fatalf("no skill %s in the scan", path)
	return skills.RepoSkill{}
}

// dump is every table of the database, as the text of an export without its
// manifest, which holds the time.
func dump(t *testing.T, e *engine.Engine) string {
	t.Helper()
	var b bytes.Buffer
	must(e.AdminExport(t.Context(), e.LocalPrincipal(), &b, t.TempDir()))
	zr := must(gzip.NewReader(&b))
	tr := tar.NewReader(zr)
	var out strings.Builder
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		ok(t, err)
		if strings.Contains(h.Name, "manifest") {
			continue
		}
		out.WriteString("== " + h.Name + "\n")
		_, err = io.Copy(&out, tr)
		ok(t, err)
	}
	return out.String()
}

func TestScanChangesNothing(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		f, _ := fakeRepo(t)
		useGitHub(e, f)
		importV1(t, e, "skills/eng/alpha", "skills/eng/beta", "skills/eng/gamma", "skills/eng/gone")
		ok(t, fill(e, writer(), "gamma", "# Gamma\n\nEdited here.\n"))
		mk(t, e, "tk", "eng", "# Tk\n")
		before := dump(t, e)
		if before != dump(t, e) || len(before) < 1000 {
			t.Fatalf("a dump is not repeatable or empty (%d bytes)", len(before))
		}
		s := scanOf(t, e, "v2")
		if before != dump(t, e) {
			t.Error("a scan changed the database")
		}
		if s.SHA != shaV2 || s.Version != "v2" || s.Repo != repo {
			t.Errorf("scan = %+v", s)
		}
		want := map[string]string{
			"skills/eng/alpha": "unchanged", "skills/eng/beta": "update", "skills/eng/gamma": "edited",
			"skills/eng/delta": "new", "skills/eng/tk": "taken", "skills/eng/nodesc": "blocked", "skills/misc/grill": "new",
		}
		for path, st := range want {
			if got := statusOf(t, s, path); got.Status != st {
				t.Errorf("%s: %s, want %s (%+v)", path, got.Status, st, got)
			}
		}
		if g := statusOf(t, s, "skills/eng/gamma"); !g.UpstreamChanged || g.Skill != "gamma" {
			t.Errorf("gamma = %+v", g)
		}
		if g := statusOf(t, s, "skills/eng/tk"); g.Skill != "tk" {
			t.Errorf("tk = %+v", g)
		}
		if g := statusOf(t, s, "skills/eng/nodesc"); len(g.Problems) != 1 || g.Problems[0] != "the description must be 1 to 1024 characters of text without control characters" {
			t.Errorf("nodesc problems = %q", g.Problems)
		}
		if g := statusOf(t, s, "skills/eng/alpha"); len(g.Files) != 2 || g.Category != "eng" || g.Name != "alpha" {
			t.Errorf("alpha = %+v", g)
		}
		if g := statusOf(t, s, "skills/misc/grill"); !g.ManualOnly || g.Category != "misc" {
			t.Errorf("grill = %+v", g)
		}
	})
}

func TestImportIsExact(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		f, _ := fakeRepo(t)
		useGitHub(e, f)
		ctx, w := t.Context(), writer()
		r := must(e.RepoImport(ctx, w, skills.RepoImportInput{Repo: repo, Version: "v1", SHA: shaV1, Category: "all",
			Skills: []skills.RepoPick{{Path: "skills/eng/alpha", Category: "custom"}, {Path: "skills/eng/beta"}}}))
		if a := resultOf(t, r, "skills/eng/alpha"); a.Result != "imported" || a.Skill != "alpha" || a.Version != 0 {
			t.Fatalf("alpha = %+v", a)
		}
		if got := string(must(e.DraftFile(ctx, w, "alpha", "SKILL.md")).Content); got != alphaCRLF {
			t.Errorf("SKILL.md = %q", got)
		}
		if got := must(e.DraftFile(ctx, w, "alpha", "data.bin")).Content; !bytes.Equal(got, []byte{0, 255, 1, 254, '\r', '\n'}) {
			t.Errorf("data.bin = %v", got)
		}
		d := must(e.GetDraft(ctx, w, "alpha"))
		exec := map[string]bool{}
		for _, fi := range d.Files {
			exec[fi.Path] = fi.Executable
		}
		if !exec["scripts/run.sh"] || exec["data.bin"] || len(d.Files) != 2 {
			t.Errorf("files = %+v", d.Files)
		}
		if d.Version != 0 || d.Category != "custom" || must(e.GetDraft(ctx, w, "beta")).Category != "all" {
			t.Errorf("draft = %+v", d.SkillSummary)
		}
		if _, err := e.GetSkill(ctx, reader(), "alpha", 0); err == nil {
			t.Error("an import without publish is visible to a reader")
		}
		cats := must(e.Categories(ctx, w))
		var got []string
		for _, c := range cats {
			got = append(got, c.Name)
		}
		slices.Sort(got)
		if !slices.Equal(got, []string{"all", "custom"}) {
			t.Errorf("categories = %v", got)
		}
		// With no category given anywhere, the proposed one is made.
		importV1(t, e, "skills/eng/gamma")
		if must(e.GetDraft(ctx, w, "gamma")).Category != "eng" {
			t.Error("gamma is not in eng")
		}
	})
}

func TestImportUsesTheScannedSHA(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	f, refs := fakeRepo(t)
	useGitHub(e, f)
	s := scanOf(t, e, "main")
	if s.SHA != shaV1 {
		t.Fatalf("scan sha = %s", s.SHA)
	}
	refs["main"] = shaV2 // the branch moves between scan and import
	n := len(f.Requests())
	r := must(e.RepoImport(t.Context(), writer(), skills.RepoImportInput{Repo: repo, Version: "main", SHA: s.SHA, Skills: picks("skills/eng/beta")}))
	if resultOf(t, r, "skills/eng/beta").Result != "imported" {
		t.Fatalf("result = %+v", r)
	}
	for _, rq := range f.Requests()[n:] {
		if rq.Host == "api.github.com" {
			t.Errorf("the import resolved the version again: %+v", rq)
		}
	}
	d := must(e.GetDraft(t.Context(), writer(), "beta"))
	if d.Description != "Beta v1" || d.Source == nil || d.Source.SHA != shaV1 || d.Source.Version != "main" || d.Source.Repo != repo {
		t.Errorf("draft = %+v source %+v", d.SkillSummary, d.Source)
	}
}

func TestUpdateFollowsRepoAndPath(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		f, _ := fakeRepo(t)
		useGitHub(e, f)
		ctx, w := t.Context(), writer()
		importV1(t, e, "skills/eng/beta")
		publish(t, e, w, "beta", 1)
		d := must(e.GetDraft(ctx, w, "beta"))
		name, trig, cat := "beta-local", "when beta is needed", "elsewhere"
		must(e.CreateCategory(ctx, w, cat))
		d = must(e.UpdateSkill(ctx, w, "beta", skills.SkillPatch{Rev: d.Rev, Name: &name, Trigger: &trig, Category: &cat}))
		if st := statusOf(t, scanOf(t, e, "v2"), "skills/eng/beta"); st.Status != "update" || st.Skill != "beta-local" {
			t.Fatalf("after a rename: %+v", st)
		}
		r := must(e.RepoImport(ctx, w, skills.RepoImportInput{Repo: repo, Version: "v2", SHA: shaV2, Skills: picks("skills/eng/beta")}))
		if x := resultOf(t, r, "skills/eng/beta"); x.Result != "updated" || x.Skill != "beta-local" {
			t.Fatalf("result = %+v", x)
		}
		d = must(e.GetDraft(ctx, w, "beta-local"))
		if d.Name != "beta-local" || d.Trigger != trig || d.Category != cat || d.Description != "Beta v2" {
			t.Errorf("draft = %+v", d.SkillSummary)
		}
		text := string(must(e.DraftFile(ctx, w, "beta-local", "SKILL.md")).Content)
		if !strings.Contains(text, "name: beta-local") || !strings.Contains(text, "Two.") || strings.Contains(text, "One.") {
			t.Errorf("text = %q", text)
		}
		if len(d.Files) != 1 || d.Files[0].Path != "new.txt" {
			t.Errorf("files = %+v", d.Files)
		}
		if d.Source == nil || d.Source.Version != "v2" || d.Source.SHA != shaV2 {
			t.Errorf("source = %+v", d.Source)
		}
		v1 := must(e.GetSkill(ctx, writer(), "beta-local", 1))
		if !strings.Contains(v1.Markdown, "One.") || v1.Description != "Beta v1" || len(v1.Files) != 1 || v1.Files[0].Path != "old.txt" {
			t.Errorf("version 1 changed: %+v", v1)
		}
	})
}

func TestEditedIsRefused(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		f, _ := fakeRepo(t)
		useGitHub(e, f)
		ctx, w := t.Context(), writer()
		importV1(t, e, "skills/eng/gamma")
		orig := string(must(e.DraftFile(ctx, w, "gamma", "SKILL.md")).Content)
		import2 := func(overwrite bool) skills.RepoResult {
			p := picks("skills/eng/gamma")
			p[0].Overwrite = overwrite
			r := must(e.RepoImport(ctx, w, skills.RepoImportInput{Repo: repo, Version: "v2", SHA: shaV2, Skills: p}))
			return resultOf(t, r, "skills/eng/gamma")
		}
		// Renaming alone is no edit.
		d := must(e.GetDraft(ctx, w, "gamma"))
		nn := "gamma-2"
		must(e.UpdateSkill(ctx, w, "gamma", skills.SkillPatch{Rev: d.Rev, Name: &nn}))
		if st := statusOf(t, scanOf(t, e, "v2"), "skills/eng/gamma"); st.Status != "update" {
			t.Errorf("renamed: %+v", st)
		}
		// An edit is one; undoing it is none.
		orig = strings.Replace(orig, "name: gamma", "name: gamma-2", 1)
		ok(t, fill(e, w, "gamma-2", strings.Replace(orig, "One.", "Edited.", 1)))
		x := import2(false)
		const text = "gamma-2 was changed here since version v1 was imported; pass overwrite to replace it"
		if x.Result != "refused" || x.Reason != text {
			t.Fatalf("result = %+v", x)
		}
		ok(t, fill(e, w, "gamma-2", orig))
		if st := statusOf(t, scanOf(t, e, "v2"), "skills/eng/gamma"); st.Status != "update" {
			t.Errorf("edit undone: %+v", st)
		}
		ok(t, fill(e, w, "gamma-2", strings.Replace(orig, "One.", "Edited again.", 1)))
		if x := import2(true); x.Result != "updated" {
			t.Fatalf("overwrite: %+v", x)
		}
		if got := string(must(e.DraftFile(ctx, w, "gamma-2", "SKILL.md")).Content); !strings.Contains(got, "Two.") || strings.Contains(got, "Edited") {
			t.Errorf("text = %q", got)
		}
	})
}

func TestMissingUpstreamIsReported(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	f, _ := fakeRepo(t)
	useGitHub(e, f)
	importV1(t, e, "skills/eng/gone", "skills/eng/beta")
	s := scanOf(t, e, "v2")
	want := "skills/eng/gone (skill gone) does not exist at v2; it stays here unchanged"
	if !slices.Contains(s.Problems, want) {
		t.Errorf("problems = %q", s.Problems)
	}
	if !slices.Contains(names(must(e.Skills(t.Context(), writer(), skills.SkillFilter{Drafts: true}))), "gone") {
		t.Error("the skill is gone")
	}
	// A scan of another folder does not talk about it.
	s = must(e.RepoScan(t.Context(), writer(), skills.RepoScanInput{Repo: repo, Version: "v2", Folder: "skills/misc"}))
	if len(s.Problems) != 0 || len(s.Skills) != 1 {
		t.Errorf("folder scan = %+v", s)
	}
}

func TestNameTaken(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		f, _ := fakeRepo(t)
		useGitHub(e, f)
		ctx, w := t.Context(), writer()
		mk(t, e, "tk", "eng", "# Mine\n")
		in := skills.RepoImportInput{Repo: repo, Version: "v2", SHA: shaV2, Skills: picks("skills/eng/tk")}
		x := resultOf(t, must(e.RepoImport(ctx, w, in)), "skills/eng/tk")
		if x.Result != "refused" || x.Reason != "the name tk is taken by a skill from elsewhere; give another name" {
			t.Fatalf("result = %+v", x)
		}
		in.Skills[0].Name = "tk-2"
		x = resultOf(t, must(e.RepoImport(ctx, w, in)), "skills/eng/tk")
		if x.Result != "imported" || x.Skill != "tk-2" {
			t.Fatalf("result = %+v", x)
		}
		if got := string(must(e.DraftFile(ctx, w, "tk-2", "SKILL.md")).Content); !strings.Contains(got, "name: tk-2") || strings.Contains(got, "name: tk\n") {
			t.Errorf("SKILL.md = %q", got)
		}
		if got := string(must(e.DraftFile(ctx, w, "tk", "SKILL.md")).Content); !strings.Contains(got, "Mine") {
			t.Errorf("the other skill changed: %q", got)
		}
	})
}

func TestOneBadSkill(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ents := []entry{
			{Path: "s/broken/SKILL.md", Content: []byte("---\nname: broken\ndescription: [unclosed\n---\n\n# B\n")},
			{Path: "s/unknown/SKILL.md", Content: skillMD("unknown", "Mentions a ghost", "# U\n\nSee [[skill:ghost]].\n")},
			{Path: "s/taken/SKILL.md", Content: skillMD("taken", "Taken", "# T\n")},
			{Path: "s/good/SKILL.md", Content: skillMD("good", "Good", "# G\n")},
		}
		f := ghskillstest.Server(t, repo, map[string]string{"v1": shaV1}, map[string][]entry{shaV1: ents})
		useGitHub(e, f)
		ctx, w := t.Context(), writer()
		mk(t, e, "taken", "keep", "# Mine\n")
		ps := picks("s/broken", "s/unknown", "s/taken", "s/good")
		ps[1].Category = "ghostly"
		r := must(e.RepoImport(ctx, w, skills.RepoImportInput{Repo: repo, Version: "v1", SHA: shaV1, Skills: ps}))
		refused := 0
		for _, x := range r.Results {
			if x.Result == "refused" {
				refused++
				if x.Reason == "" {
					t.Errorf("no reason: %+v", x)
				}
			}
		}
		if refused != 3 || resultOf(t, r, "s/good").Result != "imported" {
			t.Fatalf("results = %+v", r.Results)
		}
		if x := resultOf(t, r, "s/unknown"); !strings.Contains(x.Reason, `no skill is named "ghost"`) {
			t.Errorf("unknown: %+v", x)
		}
		got := names(must(e.Skills(ctx, w, skills.SkillFilter{Drafts: true})))
		slices.Sort(got)
		if !slices.Equal(got, []string{"good", "taken"}) {
			t.Errorf("skills = %v", got)
		}
		for _, c := range must(e.Categories(ctx, w)) {
			if c.Name == "ghostly" {
				t.Error("a refused skill left its category behind")
			}
		}
	})
}

func secretFile() entry {
	return entry{Path: "s/leaky/notes.txt", Content: []byte("token " + "gh" + "p_" + strings.Repeat("a", 36) + "\n")}
}

func TestPublishOption(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ents := []entry{
			{Path: "s/good/SKILL.md", Content: skillMD("good", "Good", "# G\n")},
			{Path: "s/leaky/SKILL.md", Content: skillMD("leaky", "Leaky", "# L\n")},
			secretFile(),
		}
		f := ghskillstest.Server(t, repo, map[string]string{"v1": shaV1}, map[string][]entry{shaV1: ents})
		useGitHub(e, f)
		ctx := t.Context()
		// An agent that is also flagged admin still cannot publish over the check.
		p := writer()
		p.Admin, p.AgentClient, p.Agent = true, true, "implementor"
		e.Apply(engine.WithAgentRepos([]string{"*"}))
		r := must(e.RepoImport(ctx, p, skills.RepoImportInput{Repo: repo, Version: "v1", SHA: shaV1, Skills: picks("s/good", "s/leaky"), Category: "c", Publish: true}))
		if g := resultOf(t, r, "s/good"); g.Result != "imported" || g.Version != 1 || g.Reason != "" {
			t.Errorf("good = %+v", g)
		}
		l := resultOf(t, r, "s/leaky")
		if l.Result != "imported" || l.Version != 0 || !strings.HasPrefix(l.Reason, "not published: notes.txt line 1: GitHub token") {
			t.Errorf("leaky = %+v", l)
		}
		if d := must(e.GetDraft(ctx, writer(), "leaky")); d.Version != 0 || len(d.Files) != 1 {
			t.Errorf("draft = %+v", d)
		}
		if got := must(e.GetSkill(ctx, reader(), "good", 0)); got.Version != 1 {
			t.Errorf("good = %+v", got.SkillSummary)
		}
		// Publishing again changes nothing: the same version comes back.
		r = must(e.RepoImport(ctx, writer(), skills.RepoImportInput{Repo: repo, Version: "v1", SHA: shaV1, Skills: picks("s/good"), Publish: true}))
		if g := resultOf(t, r, "s/good"); g.Result != "unchanged" || g.Version != 1 {
			t.Errorf("again = %+v", g)
		}
	})
}

func TestPlainMentionsStay(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	f, _ := fakeRepo(t)
	useGitHub(e, f)
	r := importV1(t, e, "skills/misc/grill")
	if x := resultOf(t, r, "skills/misc/grill"); x.Result != "imported" || len(x.Problems) != 0 {
		t.Fatalf("result = %+v", x)
	}
	d := must(e.GetDraft(t.Context(), writer(), "grill"))
	if len(d.Mentions) != 0 || len(d.MentionedBy) != 0 {
		t.Errorf("draft mentions %v", d.Mentions)
	}
	if got := string(must(e.DraftFile(t.Context(), writer(), "grill", "SKILL.md")).Content); !strings.Contains(got, "Ask /grill-me questions.") {
		t.Errorf("text = %q", got)
	}
}

func TestManualOnlyImport(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	f, _ := fakeRepo(t)
	useGitHub(e, f)
	ctx := t.Context()
	must(e.RepoImport(ctx, writer(), skills.RepoImportInput{Repo: repo, Version: "v1", SHA: shaV1, Skills: picks("skills/misc/grill", "skills/eng/beta"), Publish: true}))
	list := must(e.Skills(ctx, reader(), skills.SkillFilter{}))
	var grill *skills.SkillSummary
	for i := range list {
		if list[i].Name == "grill" {
			grill = &list[i]
		}
	}
	if grill == nil || !grill.ManualOnly {
		t.Fatalf("list = %+v", list)
	}
	text := catalogue.Instructions(list, 0)
	if strings.Contains(text, "grill") || !strings.Contains(text, "beta") {
		t.Errorf("instructions = %q", text)
	}
	if doc := must(e.GetSkill(ctx, reader(), "grill", 0)); !strings.Contains(doc.Markdown, "Grill") || !doc.ManualOnly {
		t.Errorf("doc = %+v", doc)
	}
}

func TestSourceIsShown(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		f, _ := fakeRepo(t)
		useGitHub(e, f)
		e.Apply(engine.WithAgentRepos([]string{repo}))
		ctx, w := t.Context(), writer()
		ag := w
		ag.AgentClient, ag.Agent = true, "implementor"
		must(e.RepoImport(ctx, ag, skills.RepoImportInput{Repo: repo, Version: "v1", SHA: shaV1, Skills: picks("skills/eng/beta"), Publish: true}))
		doc := must(e.GetSkill(ctx, reader(), "beta", 0))
		if doc.Source == nil || doc.Source.Modified || doc.Source.URL() != "https://github.com/owner/repo/tree/"+shaV1+"/skills/eng/beta" || doc.Source.Version != "v1" {
			t.Errorf("source = %+v", doc.Source)
		}
		evs := eventsOf(t, e, "repo_imported")
		if len(evs) != 1 || evs[0].Agent != "implementor" || !strings.Contains(string(evs[0].Data), shaV1) || !strings.Contains(string(evs[0].Data), "skills/eng/beta") {
			t.Errorf("events = %+v", evs)
		}
		// Local edit and publish: modified.
		putFile(t, e, w, "beta", "extra.txt", []byte("mine"))
		publish(t, e, w, "beta", 2)
		if doc = must(e.GetSkill(ctx, reader(), "beta", 0)); doc.Source == nil || !doc.Source.Modified {
			t.Errorf("source after an edit = %+v", doc.Source)
		}
		// Restoring version 1 brings its source back.
		must(e.RepoImport(ctx, ag, skills.RepoImportInput{Repo: repo, Version: "v2", SHA: shaV2, Skills: []skills.RepoPick{{Path: "skills/eng/beta", Overwrite: true}}}))
		if d := must(e.GetDraft(ctx, w, "beta")); d.Source == nil || d.Source.SHA != shaV2 {
			t.Fatalf("source = %+v", d.Source)
		}
		d := must(e.Restore(ctx, w, "beta", 1, rev(t, e, "beta")))
		if d.Source == nil || d.Source.SHA != shaV1 || d.Source.Version != "v1" {
			t.Errorf("restored source = %+v", d.Source)
		}
	})
}

func TestDeadline(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	f, _ := fakeRepo(t)
	useGitHub(e, f)
	clock := time.Unix(1_700_000_000, 0)
	e.Apply(engine.WithClock(func() time.Time { clock = clock.Add(20 * time.Second); return clock }))
	ps := picks("skills/eng/alpha", "skills/eng/beta", "skills/eng/gamma")
	in := skills.RepoImportInput{Repo: repo, Version: "v1", SHA: shaV1, Skills: ps}
	r := must(e.RepoImport(t.Context(), writer(), in))
	var got []string
	for _, x := range r.Results {
		got = append(got, x.Result)
	}
	if !slices.Equal(got, []string{"imported", "imported", "refused"}) || r.Results[2].Reason != "not reached in time; run the import again" {
		t.Fatalf("results = %+v", r.Results)
	}
	r = must(e.RepoImport(t.Context(), writer(), skills.RepoImportInput{Repo: repo, Version: "v1", SHA: shaV1, Skills: ps[2:]}))
	if r.Results[0].Result != "imported" {
		t.Errorf("second call = %+v", r.Results)
	}
	e.Apply(engine.WithClock(time.Now))
	r = must(e.RepoImport(t.Context(), writer(), in))
	for _, x := range r.Results {
		if x.Result != "unchanged" {
			t.Errorf("a repeat = %+v", x)
		}
	}
}

func agentP() skills.Principal {
	p := writer()
	p.AgentClient, p.Agent = true, "implementor"
	return p
}

func TestAgentRepoList(t *testing.T) {
	defer guard(t)
	const fmtList = "agents may import only from the repositories listed in import.agent_repos, and %s is not one of them; ask the owner to import it in the web UI or to add it to the list"
	const none = "agents may import only from the repositories listed in import.agent_repos, and none is listed; ask the owner to import it in the web UI or to list it"
	scanBoth := func(t *testing.T, e *engine.Engine, f *ghskillstest.Fake, p skills.Principal, repoName string) (error, error) {
		t.Helper()
		_ = f
		_, e1 := e.RepoScan(t.Context(), p, skills.RepoScanInput{Repo: repoName, Version: "v1"})
		_, e2 := e.RepoImport(t.Context(), p, skills.RepoImportInput{Repo: repoName, Version: "v1", SHA: shaV1, Skills: picks("skills/eng/beta")})
		return e1, e2
	}
	refusedWith := func(t *testing.T, f *ghskillstest.Fake, e1, e2 error, text string) {
		t.Helper()
		wantText(t, e1, skills.ErrForbidden, text)
		wantText(t, e2, skills.ErrForbidden, text)
		if n := len(f.Requests()); n != 0 {
			t.Errorf("GitHub saw %d requests", n)
		}
	}
	t.Run("listed", func(t *testing.T) {
		e := newEngine(t)
		f, _ := fakeRepo(t)
		useGitHub(e, f)
		e.Apply(engine.WithAgentRepos([]string{repo}))
		e1, e2 := scanBoth(t, e, f, agentP(), repo)
		if e1 != nil || e2 != nil {
			t.Fatalf("%v %v", e1, e2)
		}
		// Upper case input matches too.
		if _, err := e.RepoScan(t.Context(), agentP(), skills.RepoScanInput{Repo: "https://github.com/Owner/Repo", Version: "v1"}); err != nil {
			t.Errorf("upper case: %v", err)
		}
	})
	t.Run("unlisted", func(t *testing.T) {
		e := newEngine(t)
		f, _ := fakeRepo(t)
		useGitHub(e, f)
		e.Apply(engine.WithAgentRepos([]string{repo}))
		e1, e2 := scanBoth(t, e, f, agentP(), "evil/repo")
		refusedWith(t, f, e1, e2, strings.Replace(fmtList, "%s", "evil/repo", 1))
	})
	t.Run("owner wildcard", func(t *testing.T) {
		e := newEngine(t)
		f, _ := fakeRepo(t)
		useGitHub(e, f)
		e.Apply(engine.WithAgentRepos([]string{"owner/*"}))
		_, err := e.RepoScan(t.Context(), agentP(), skills.RepoScanInput{Repo: "owner/other", Version: "v1"})
		wantText(t, err, skills.ErrNotFound, "GitHub has no public repository owner/other")
		if len(f.Requests()) == 0 {
			t.Error("owner/* did not let owner/other through")
		}
		before := len(f.Requests())
		_, err = e.RepoScan(t.Context(), agentP(), skills.RepoScanInput{Repo: "notowner/repo", Version: "v1"})
		wantText(t, err, skills.ErrForbidden, strings.Replace(fmtList, "%s", "notowner/repo", 1))
		if len(f.Requests()) != before {
			t.Error("another owner reached GitHub")
		}
	})
	t.Run("star", func(t *testing.T) {
		e := newEngine(t)
		f, _ := fakeRepo(t)
		useGitHub(e, f)
		e.Apply(engine.WithAgentRepos([]string{"*"}))
		_, err := e.RepoScan(t.Context(), agentP(), skills.RepoScanInput{Repo: "any/thing", Version: "v1"})
		wantText(t, err, skills.ErrNotFound, "GitHub has no public repository any/thing")
	})
	t.Run("empty list", func(t *testing.T) {
		e := newEngine(t)
		f, _ := fakeRepo(t)
		useGitHub(e, f)
		e1, e2 := scanBoth(t, e, f, agentP(), repo)
		refusedWith(t, f, e1, e2, none)
		// Without the agent header the limit still applies.
		p := agentP()
		p.Agent = ""
		e1, e2 = scanBoth(t, e, f, p, repo)
		refusedWith(t, f, e1, e2, none)
		// A writer who is not an agent client is not limited.
		if _, err := e.RepoScan(t.Context(), writer(), skills.RepoScanInput{Repo: repo, Version: "v1"}); err != nil {
			t.Errorf("writer: %v", err)
		}
	})
}

func TestReaderCannotScan(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	f, _ := fakeRepo(t)
	useGitHub(e, f)
	_, err := e.RepoScan(t.Context(), reader(), skills.RepoScanInput{Repo: repo, Version: "v1"})
	wantText(t, err, skills.ErrForbidden, "this login may read skills, not change them")
	_, err = e.RepoImport(t.Context(), reader(), skills.RepoImportInput{Repo: repo, Version: "v1", SHA: shaV1, Skills: picks("x")})
	wantText(t, err, skills.ErrForbidden, "this login may read skills, not change them")
	if len(f.Requests()) != 0 {
		t.Error("a reader reached GitHub")
	}
}

func TestEngineImplementsEverything(t *testing.T) {
	var _ skills.Service = (*engine.Engine)(nil)
	if _, has := reflect.TypeFor[engine.Engine]().FieldByName("Unimplemented"); has {
		t.Error("the engine still embeds Unimplemented")
	}
}

func TestImportInputIsChecked(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	f, _ := fakeRepo(t)
	useGitHub(e, f)
	ctx, w := t.Context(), writer()
	many := make([]skills.RepoPick, 501)
	for i := range many {
		many[i].Path = "p/" + strings.Repeat("a", i%5) + string(rune('a'+i%26)) + string(rune('a'+i/26%26)) + string(rune('a'+i/676))
	}
	bad := map[string][]skills.RepoPick{
		"no picks":     nil,
		"no path":      {{}},
		"bad path":     {{Path: "../x"}},
		"bad name":     {{Path: "a", Name: "Bad Name"}},
		"bad category": {{Path: "a", Category: "Bad"}},
		"twice":        {{Path: "a"}, {Path: "a"}},
		"too many":     many,
	}
	for name, ps := range bad {
		_, err := e.RepoImport(ctx, w, skills.RepoImportInput{Repo: repo, Version: "v1", SHA: shaV1, Skills: ps})
		if !errors.Is(err, skills.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, in := range []skills.RepoImportInput{
		{Repo: repo, Version: "v1", SHA: "v1", Skills: picks("a")},
		{Repo: repo, Version: "a..b", SHA: shaV1, Skills: picks("a")},
		{Repo: "a/b/c", Version: "v1", SHA: shaV1, Skills: picks("a")},
		{Repo: repo, Version: "v1", SHA: shaV1, Skills: picks("a"), Category: "Bad"},
	} {
		if _, err := e.RepoImport(ctx, w, in); !errors.Is(err, skills.ErrInvalid) {
			t.Errorf("%+v: %v", in, err)
		}
	}
	if _, err := e.RepoScan(ctx, w, skills.RepoScanInput{Repo: repo}); !errors.Is(err, skills.ErrInvalid) {
		t.Errorf("no version: %v", err)
	}
	if len(f.Requests()) != 0 {
		t.Errorf("invalid input reached GitHub: %d requests", len(f.Requests()))
	}
	// A skill the archive does not hold is refused alone.
	r := must(e.RepoImport(ctx, w, skills.RepoImportInput{Repo: repo, Version: "v1", SHA: shaV1, Skills: picks("skills/eng/nowhere", "skills/eng/beta")}))
	if x := resultOf(t, r, "skills/eng/nowhere"); x.Result != "refused" || !strings.Contains(x.Reason, "nowhere") {
		t.Errorf("missing = %+v", x)
	}
	if resultOf(t, r, "skills/eng/beta").Result != "imported" {
		t.Errorf("results = %+v", r.Results)
	}
}

func TestUpstreamErrorsHaveTheirKinds(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	f, _ := fakeRepo(t)
	useGitHub(e, f)
	ctx, w := t.Context(), writer()
	scan := func(r, v string) error {
		_, err := e.RepoScan(ctx, w, skills.RepoScanInput{Repo: r, Version: v})
		return err
	}
	wantText(t, scan(repo, "v9"), skills.ErrNotFound, `owner/repo has no tag, branch or commit "v9"`)
	wantText(t, scan("owner/none", "v1"), skills.ErrNotFound, "GitHub has no public repository owner/none")
	f.Override = func(rw http.ResponseWriter, r *http.Request) bool {
		rw.Header().Set("X-RateLimit-Remaining", "0")
		rw.Header().Set("X-RateLimit-Reset", "1799999940")
		rw.WriteHeader(http.StatusForbidden)
		return true
	}
	err := scan(repo, "v1")
	if !errors.Is(err, skills.ErrUnavailable) || !strings.HasPrefix(err.Error(), "GitHub allows no more requests from this address until ") {
		t.Errorf("rate limit: %v", err)
	}
	f.Override = func(rw http.ResponseWriter, r *http.Request) bool { rw.WriteHeader(http.StatusBadGateway); return true }
	wantText(t, scan(repo, "v1"), skills.ErrUnavailable, "GitHub answered 502; try again later")
}

func TestSlotWaitTimesOutWithTheTimeoutText(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	f, _ := fakeRepo(t)
	useGitHub(e, f)
	release := make(chan struct{})
	started := make(chan struct{})
	var once sync.Once
	f.Override = func(rw http.ResponseWriter, r *http.Request) bool {
		if r.Host != "codeload.github.com" {
			return false
		}
		once.Do(func() { close(started) })
		select {
		case <-release:
		case <-r.Context().Done():
		}
		return false
	}
	c := ghskills.New(f)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { // holds the one fetch slot of the process
		defer wg.Done()
		_, _ = c.Fetch(context.Background(), repo, shaV1, "", nil)
	}()
	defer func() { close(release); wg.Wait() }()
	<-started
	e.SetBudgetForTest(300 * time.Millisecond)
	_, err := e.RepoScan(t.Context(), writer(), skills.RepoScanInput{Repo: repo, Version: shaV1})
	wantText(t, err, skills.ErrUnavailable, "GitHub did not answer in time; try again")
	_, err = e.RepoImport(t.Context(), writer(), skills.RepoImportInput{Repo: repo, Version: "v1", SHA: shaV1, Skills: picks("skills/eng/beta")})
	wantText(t, err, skills.ErrUnavailable, "GitHub did not answer in time; try again")
}

func TestPublishOptionPublishesAnUnchangedDraft(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		f, _ := fakeRepo(t)
		useGitHub(e, f)
		ctx, w := t.Context(), writer()
		importV1(t, e, "skills/eng/beta")
		if d := must(e.GetDraft(ctx, w, "beta")); d.Version != 0 {
			t.Fatalf("draft = %+v", d.SkillSummary)
		}
		r := must(e.RepoImport(ctx, w, skills.RepoImportInput{Repo: repo, Version: "v1", SHA: shaV1, Skills: picks("skills/eng/beta"), Publish: true}))
		if x := resultOf(t, r, "skills/eng/beta"); x.Result != "unchanged" || x.Version != 1 {
			t.Errorf("result = %+v", x)
		}
		if got := must(e.GetSkill(ctx, reader(), "beta", 0)); got.Version != 1 {
			t.Errorf("reader sees %+v", got.SkillSummary)
		}
	})
}

func TestLenientHeaderIsKeptWithItsNote(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		md := "---\nname: lenient\ndescription: Use when: x\n---\n\n# Lenient\n\nText.\n"
		f := ghskillstest.Server(t, repo, map[string]string{"v1": shaV1},
			map[string][]entry{shaV1: {{Path: "s/lenient/SKILL.md", Content: []byte(md)}}})
		useGitHub(e, f)
		ctx, w := t.Context(), writer()
		s := scanOf(t, e, "v1")
		k := statusOf(t, s, "s/lenient")
		if k.Status != "new" || k.Description != "Use when: x" || !slices.Contains(k.Problems, skillmd.LenientNote) {
			t.Fatalf("scan = %+v", k)
		}
		r := must(e.RepoImport(ctx, w, skills.RepoImportInput{Repo: repo, Version: "v1", SHA: shaV1, Skills: picks("s/lenient"), Category: "c"}))
		if x := resultOf(t, r, "s/lenient"); x.Result != "imported" || !slices.Contains(x.Problems, skillmd.LenientNote) {
			t.Errorf("result = %+v", x)
		}
		if got := string(must(e.DraftFile(ctx, w, "lenient", "SKILL.md")).Content); got != md {
			t.Errorf("SKILL.md = %q", got)
		}
		if d := must(e.GetDraft(ctx, w, "lenient")); d.Description != "Use when: x" {
			t.Errorf("description = %q", d.Description)
		}
	})
}

func TestContextEndingMidImportKeepsWhatWasCommitted(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	f, _ := fakeRepo(t)
	useGitHub(e, f)
	e.SetBudgetForTest(400 * time.Millisecond)
	calls := 0
	e.Apply(engine.WithClock(func() time.Time {
		calls++
		if calls == 3 { // the check before the second skill: our deadline passes here
			time.Sleep(600 * time.Millisecond)
		}
		return time.Now()
	}))
	r, err := e.RepoImport(t.Context(), writer(), skills.RepoImportInput{Repo: repo, Version: "v1", SHA: shaV1,
		Skills: picks("skills/eng/alpha", "skills/eng/beta", "skills/eng/gamma")})
	if err != nil {
		t.Fatalf("err = %v, want the results", err)
	}
	var got []string
	for _, x := range r.Results {
		got = append(got, x.Path+" "+x.Result+" "+x.Reason)
	}
	want := []string{"skills/eng/alpha imported ", "skills/eng/beta refused GitHub did not answer in time; try again", "skills/eng/gamma refused GitHub did not answer in time; try again"}
	if !slices.Equal(got, want) {
		t.Fatalf("results = %q", got)
	}
	if n := names(must(e.Skills(t.Context(), writer(), skills.SkillFilter{Drafts: true}))); !slices.Equal(n, []string{"alpha"}) {
		t.Errorf("skills = %v", n)
	}
}

func TestCallerCancelIsNotTheGitHubTimeout(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	f, _ := fakeRepo(t)
	useGitHub(e, f)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := e.RepoScan(ctx, writer(), skills.RepoScanInput{Repo: repo, Version: shaV1})
	if !errors.Is(err, context.Canceled) || errors.Is(err, skills.ErrUnavailable) {
		t.Errorf("scan: %v", err)
	}
	_, err = e.RepoImport(ctx, writer(), skills.RepoImportInput{Repo: repo, Version: "v1", SHA: shaV1, Skills: picks("skills/eng/beta")})
	if !errors.Is(err, context.Canceled) || errors.Is(err, skills.ErrUnavailable) {
		t.Errorf("import: %v", err)
	}
}

func TestAgentsCannotNameACommit(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	f, _ := fakeRepo(t)
	useGitHub(e, f)
	e.Apply(engine.WithAgentRepos([]string{"*"}))
	const text = "agents name a tag or branch; a commit sha is for people"
	_, err := e.RepoScan(t.Context(), agentP(), skills.RepoScanInput{Repo: repo, Version: shaV1})
	wantText(t, err, skills.ErrForbidden, text)
	_, err = e.RepoImport(t.Context(), agentP(), skills.RepoImportInput{Repo: repo, Version: strings.ToUpper(shaV1), SHA: shaV1, Skills: picks("skills/eng/beta")})
	wantText(t, err, skills.ErrForbidden, text)
	for _, v := range []string{shaV1[:7], strings.ToUpper(shaV1[:4]), "dead", "beef"} {
		_, err = e.RepoScan(t.Context(), agentP(), skills.RepoScanInput{Repo: repo, Version: v})
		wantText(t, err, skills.ErrForbidden, text)
	}
	if n := len(f.Requests()); n != 0 {
		t.Errorf("GitHub saw %d requests", n)
	}
	// A tag resolves to a sha as always.
	if s, err := e.RepoScan(t.Context(), agentP(), skills.RepoScanInput{Repo: repo, Version: "v1"}); err != nil || s.SHA != shaV1 || len(s.Problems) != 0 {
		t.Errorf("tag: %+v %v", s, err)
	}
	// A person may, and the scan says the sha is taken as given.
	s, err := e.RepoScan(t.Context(), writer(), skills.RepoScanInput{Repo: repo, Version: shaV1})
	if err != nil || len(s.Problems) != 1 || !strings.Contains(s.Problems[0], "taken as given and may belong to a fork") {
		t.Errorf("person: %+v %v", s.Problems, err)
	}
}

func TestAgentImportShaMustBeWhatTheVersionNamesNow(t *testing.T) {
	defer guard(t)
	e := newEngine(t)
	f, _ := fakeRepo(t)
	useGitHub(e, f)
	e.Apply(engine.WithAgentRepos([]string{"*"}))
	// "v1" names shaV1; a different sha under it is refused after one resolve
	// and before anything is fetched.
	before := len(f.Requests())
	_, err := e.RepoImport(t.Context(), agentP(), skills.RepoImportInput{Repo: repo, Version: "v1", SHA: shaV2, Skills: picks("skills/eng/beta")})
	if err == nil || !errors.Is(err, skills.ErrConflict) || !strings.Contains(err.Error(), "scan again") {
		t.Fatalf("want a conflict telling to scan again, got %v", err)
	}
	for _, rq := range f.Requests()[before:] {
		if strings.Contains(rq.Host+rq.Path, "tar") || strings.Contains(rq.Host, "codeload") {
			t.Errorf("fetched after the mismatch: %s", rq)
		}
	}
	// The sha the version names is imported.
	out, err := e.RepoImport(t.Context(), agentP(), skills.RepoImportInput{Repo: repo, Version: "v1", SHA: shaV1, Skills: picks("skills/eng/beta")})
	if err != nil || len(out.Results) != 1 || out.Results[0].Result != "imported" {
		t.Errorf("match: %+v %v", out, err)
	}
	// A person is not held to it.
	if _, err := e.RepoImport(t.Context(), writer(), skills.RepoImportInput{Repo: repo, Version: "v1", SHA: shaV2, Skills: picks("skills/eng/beta")}); err != nil {
		t.Errorf("person: %v", err)
	}
}

var shaLinks = strings.Repeat("c", 40)

func TestImportedSkillsLinkEachOther(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		callerText := string(skillMD("caller", "Caller", "# Caller\n\nRun `/target`, then the `helper` skill and up:third.\n"))
		f, _ := fakeRepo(t, map[string][]entry{shaLinks: {
			e1("skills/a/caller/SKILL.md", callerText),
			{Path: "skills/b/target/SKILL.md", Content: skillMD("target", "Target", "# Target\n")},
			{Path: "skills/b/helper/SKILL.md", Content: skillMD("helper", "Helper", "# Helper\n")},
			{Path: "skills/c/third/SKILL.md", Content: skillMD("third", "Third", "# Third\n")},
			{Path: "skills/c/self/SKILL.md", Content: skillMD("self", "Self", "# Self\n\nSee `/self`.\n")},
		}})
		useGitHub(e, f)
		ps := picks("skills/a/caller", "skills/b/target", "skills/b/helper", "skills/c/third", "skills/c/self")
		ps[2].Name = "helper-x"
		must(e.RepoImport(ctx, w, skills.RepoImportInput{Repo: repo, Version: "links", SHA: shaLinks, Category: "all", Skills: ps, Publish: true}))
		mk(t, e, "native", "all", "# Native\n\nRun `/target`.\n")
		for _, drafts := range []bool{true, false} {
			var edges []string
			for _, ed := range must(e.Graph(ctx, w, drafts)).Edges {
				edges = append(edges, ed.From+">"+ed.To)
			}
			slices.Sort(edges)
			if want := []string{"caller>helper-x", "caller>target", "caller>third"}; !slices.Equal(edges, want) {
				t.Errorf("drafts=%v edges = %v, want %v", drafts, edges, want)
			}
		}
		if d := must(e.GetDraft(ctx, w, "target")); len(d.MentionedBy) != 2 || d.MentionedBy[0].Skill != "caller" || d.MentionedBy[1].Skill != "caller" {
			t.Errorf("mentioned by = %+v", d.MentionedBy)
		}
		if got := string(must(e.DraftFile(ctx, w, "caller", "SKILL.md")).Content); !strings.HasSuffix(got, callerText[strings.Index(callerText, "# Caller"):]) {
			t.Errorf("text changed: %q", got)
		}
	})
}

func TestForwardSkillRefInOneImport(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		sha := strings.Repeat("d", 40)
		f, _ := fakeRepo(t, map[string][]entry{sha: {
			{Path: "s/first/SKILL.md", Content: skillMD("first", "First", "# First\n\nUse [[skill:second]].\n")},
			{Path: "s/second/SKILL.md", Content: skillMD("second", "Second", "# Second\n")},
			{Path: "s/x/SKILL.md", Content: skillMD("x", "X", "# X\n\n[[skill:y]]\n")},
			{Path: "s/y/SKILL.md", Content: skillMD("y", "Y", "# Y\n\n[[skill:x]]\n")},
		}})
		useGitHub(e, f)
		r := must(e.RepoImport(ctx, w, skills.RepoImportInput{Repo: repo, Version: "fwd", SHA: sha, Category: "all", Skills: picks("s/first", "s/second", "s/x", "s/y")}))
		if len(r.Results) != 4 || r.Results[0].Path != "s/first" || r.Results[1].Path != "s/second" {
			t.Fatalf("results = %+v", r.Results)
		}
		for _, p := range []string{"s/first", "s/second"} {
			if x := resultOf(t, r, p); x.Result != "imported" {
				t.Errorf("%s: %+v", p, x)
			}
		}
		if d := must(e.GetDraft(ctx, w, "first")); len(d.Mentions) != 1 || d.Mentions[0] != "second" {
			t.Errorf("mentions = %v", d.Mentions)
		}
		if x := resultOf(t, r, "s/x"); x.Result != "refused" {
			t.Errorf("cycle: %+v", x)
		}
	})
}
