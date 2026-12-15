package engine_test

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/ghskills"
	"github.com/szymonrychu/any-skills/internal/skills"
)

// TestLiveMattpocockSkills runs L4 of the plan against the real
// mattpocock/skills on GitHub. It makes network requests, so it runs only with
// ANY_SKILLS_LIVE_GITHUB=1.
func TestLiveMattpocockSkills(t *testing.T) {
	if os.Getenv("ANY_SKILLS_LIVE_GITHUB") != "1" {
		t.Skip("set ANY_SKILLS_LIVE_GITHUB=1 to run against the real GitHub")
	}
	defer guard(t)
	e := newEngine(t)
	e.Apply(engine.WithGitHub(ghskills.New(nil)))
	ctx, w := t.Context(), writer()
	const live = "mattpocock/skills"

	timed := func(what string, f func()) {
		start := time.Now()
		f()
		d := time.Since(start)
		t.Logf("%s took %s", what, d.Round(time.Millisecond))
		if d >= 45*time.Second {
			t.Errorf("%s took %s, over 45 s", what, d)
		}
	}
	count := func(s skills.RepoScan, status string) (n int) {
		for _, k := range s.Skills {
			if k.Status == status {
				n++
			}
		}
		return n
	}
	manual := func(s skills.RepoScan) (n int) {
		for _, k := range s.Skills {
			if k.ManualOnly {
				n++
			}
		}
		return n
	}

	var s1 skills.RepoScan
	timed("scan v1.3.1", func() {
		s1 = must(e.RepoScan(ctx, w, skills.RepoScanInput{Repo: live, Version: "v1.3.1"}))
	})
	if !strings.HasPrefix(s1.SHA, "24fe0ef7") || len(s1.Skills) != 37 || count(s1, "new") != 37 || manual(s1) != 22 {
		t.Fatalf("v1.3.1: sha %s, %d skills, %d new, %d manual; problems %v", s1.SHA, len(s1.Skills), count(s1, "new"), manual(s1), s1.Problems)
	}
	t.Logf("v1.3.1: sha %s, problems %q", s1.SHA, s1.Problems)

	paths := make([]string, len(s1.Skills))
	for i, k := range s1.Skills {
		paths[i] = k.Path
	}
	var imp skills.RepoImport
	timed("import v1.3.1", func() {
		imp = must(e.RepoImport(ctx, w, skills.RepoImportInput{Repo: live, Version: "v1.3.1", SHA: s1.SHA, Skills: picks(paths...)}))
	})
	for _, r := range imp.Results {
		if r.Result != "imported" {
			t.Errorf("not imported: %+v", r)
		}
	}
	cats := map[string]bool{}
	for _, c := range must(e.Categories(ctx, w)) {
		cats[c.Name] = true
	}
	for _, c := range []string{"engineering", "productivity", "misc", "in-progress"} {
		if !cats[c] {
			t.Errorf("no category %s (have %v)", c, cats)
		}
	}
	guard := ""
	for _, k := range s1.Skills {
		for _, f := range k.Files {
			if strings.HasSuffix(f.Path, "scripts/block-dangerous-git.sh") && strings.HasPrefix(k.Path, "skills/") && strings.Contains(k.Path, "git-guardrails-claude-code") {
				guard = k.Name
				if !f.Executable {
					t.Errorf("%s/%s is not executable", k.Path, f.Path)
				}
			}
		}
	}
	if guard == "" {
		t.Error("git-guardrails-claude-code has no scripts/block-dangerous-git.sh in the scan")
	} else if d := must(e.GetDraft(ctx, w, guard)); !slices.ContainsFunc(d.Files, func(f skills.FileInfo) bool { return f.Path == "scripts/block-dangerous-git.sh" && f.Executable }) {
		t.Errorf("the draft of %s lacks the executable script: %+v", guard, d.Files)
	}
	// SKILL.md of three skills against the files on GitHub, by sha256.
	for _, k := range s1.Skills[:3] {
		resp, err := http.Get("https://raw.githubusercontent.com/" + live + "/" + s1.SHA + "/" + k.Path + "/SKILL.md")
		ok(t, err)
		raw, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		ok(t, err)
		got := must(e.DraftFile(ctx, w, k.Name, "SKILL.md")).Content
		a, b := sha256.Sum256(raw), sha256.Sum256(got)
		if resp.StatusCode != 200 || a != b {
			t.Errorf("%s: GitHub %d %s, draft %s", k.Name, resp.StatusCode, hex.EncodeToString(a[:]), hex.EncodeToString(b[:]))
		}
	}

	// One card of grilling is changed here; v1.3.2 is scanned.
	d := must(e.GetDraft(ctx, w, "grilling"))
	if len(d.Cards) == 0 {
		t.Fatal("grilling has no cards")
	}
	last := d.Cards[len(d.Cards)-1]
	must(e.UpdateCard(ctx, w, last.ID, skills.CardPatch{Rev: last.Rev, Body: &[]string{last.Body + "\nChanged here.\n"}[0]}))
	var s2 skills.RepoScan
	timed("scan v1.3.2", func() {
		s2 = must(e.RepoScan(ctx, w, skills.RepoScanInput{Repo: live, Version: "v1.3.2"}))
	})
	t.Logf("v1.3.2: sha %s, %d skills: new %d, update %d, edited %d, unchanged %d, blocked %d, taken %d; manual %d; problems %q",
		s2.SHA, len(s2.Skills), count(s2, "new"), count(s2, "update"), count(s2, "edited"), count(s2, "unchanged"), count(s2, "blocked"), count(s2, "taken"), manual(s2), s2.Problems)
	if !strings.HasPrefix(s2.SHA, "d1478fcb") || len(s2.Skills) != 38 || count(s2, "new") != 1 || count(s2, "update") != 16 || count(s2, "edited") != 1 || count(s2, "unchanged") != 20 || manual(s2) != 23 {
		t.Errorf("v1.3.2 scan differs from the plan")
	}
	if g := statusOf(t, s2, pathOf(s2, "grilling")); g.Status != "edited" {
		t.Errorf("grilling = %+v", g)
	}
	paths = paths[:0]
	for _, k := range s2.Skills {
		paths = append(paths, k.Path)
	}
	timed("import v1.3.2", func() {
		imp = must(e.RepoImport(ctx, w, skills.RepoImportInput{Repo: live, Version: "v1.3.2", SHA: s2.SHA, Skills: picks(paths...)}))
	})
	refused := 0
	for _, r := range imp.Results {
		if r.Result == "refused" {
			refused++
			if r.Skill != "" && r.Skill != "grilling" || !strings.Contains(r.Reason, "grilling was changed here") {
				t.Errorf("refused: %+v", r)
			}
		}
	}
	if refused != 1 {
		t.Errorf("%d refused", refused)
	}
	over := picks(pathOf(s2, "grilling"))
	over[0].Overwrite = true
	imp = must(e.RepoImport(ctx, w, skills.RepoImportInput{Repo: live, Version: "v1.3.2", SHA: s2.SHA, Skills: over}))
	if imp.Results[0].Result != "updated" {
		t.Errorf("overwrite = %+v", imp.Results[0])
	}

	_, err := e.RepoScan(ctx, w, skills.RepoScanInput{Repo: live, Version: "v9.9.9"})
	t.Logf("v9.9.9: %v", err)
	wantText(t, err, skills.ErrNotFound, "mattpocock/skills has no tag, branch or commit \"v9.9.9\"")
	_, err = e.RepoScan(ctx, w, skills.RepoScanInput{Repo: "mattpocock/no-such-repo", Version: "main"})
	t.Logf("no-such-repo: %v", err)
	wantText(t, err, skills.ErrNotFound, "GitHub has no public repository mattpocock/no-such-repo")
}

func pathOf(s skills.RepoScan, name string) string {
	for _, k := range s.Skills {
		if k.Name == name {
			return k.Path
		}
	}
	return ""
}
