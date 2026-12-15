package web_test

import (
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/szymonrychu/any-skills/internal/skills"
)

func (s *site) putFile(who, name, path, content string, exec bool) skills.Draft {
	s.t.Helper()
	d, err := s.e.PutFile(s.t.Context(), s.who(who), name, skills.FileInput{Path: path, Content: []byte(content), Executable: exec, DraftRev: s.draft(name).DraftRev})
	if err != nil {
		s.t.Fatal(err)
	}
	return d
}

func (s *site) publishReal(who, name string) skills.Version {
	s.t.Helper()
	v, err := s.e.Publish(s.t.Context(), s.who(who), name, skills.PublishInput{DraftRev: s.draft(name).DraftRev})
	if err != nil {
		s.t.Fatal(err)
	}
	return v
}

func TestSettingsForm(t *testing.T) {
	s := newSite(t)
	s.seedDeploy()
	s.category("w", "ops")
	u := s.as("w")
	rev := strconv.Itoa(s.draft("deploy").Rev)
	resp, body := u.post("/skills/deploy/settings", url.Values{"rev": {rev}, "name": {"deploy"}, "category": {"ops"}, "description": {"New words"}, "trigger": {"when shipping"}})
	wantStatus(t, resp, body, http.StatusSeeOther)
	d := s.draft("deploy")
	if d.Category != "ops" || d.Description != "New words" || d.Trigger != "when shipping" {
		t.Errorf("settings not saved: %+v", d.SkillSummary)
	}
	// the same revision again is stale: both values are shown
	resp, body = u.post("/skills/deploy/settings", url.Values{"rev": {rev}, "name": {"deploy"}, "category": {"git"}, "description": {"My late words"}, "trigger": {""}})
	wantStatus(t, resp, body, http.StatusConflict)
	wantAll(t, body, "changed since revision", "My late words", `name="rev" value="`+strconv.Itoa(d.Rev)+`"`, "New words")
	// a rename leads to the new address
	resp, body = u.post("/skills/deploy/settings", url.Values{"rev": {strconv.Itoa(d.Rev)}, "name": {"ship"}, "category": {"ops"}, "description": {"New words"}, "trigger": {"when shipping"}})
	wantStatus(t, resp, body, http.StatusSeeOther)
	if loc := resp.Header.Get("Location"); loc != "/skills/ship" {
		t.Errorf("location %q", loc)
	}
	// a reader has no form and cannot post
	s.publishReal("w", "ship")
	resp, body = s.as("r").post("/skills/ship/settings", url.Values{"rev": {"1"}, "name": {"x"}})
	wantStatus(t, resp, body, http.StatusForbidden)
}

func TestPanelLists(t *testing.T) {
	s := newSite(t)
	s.seedDeploy()
	s.putFile("w", "other", "scripts/run.sh", "echo hi\n", true)
	s.putFile("w", "other", "notes.txt", "12345", false)
	s.publishReal("w", "other")
	s.publishReal("w", "deploy")
	_, body := s.as("w").get("/skills/other")
	main := fullMain(body)
	wantAll(t, main, `<a href="/skills/deploy">deploy</a> - published version 1`, "scripts/run.sh", "executable", "5 bytes", "8 bytes")
	_, body = s.as("w").get("/skills/deploy")
	wantAll(t, fullMain(body), `<a href="/skills/other">other</a>`)
	// draft-only mention: a new card in another skill
	s.mk("w", "third", "git", "# Third\n\n## Uses\n\nSee [[skill:other]].\n")
	_, body = s.as("w").get("/skills/other")
	wantAll(t, fullMain(body), `<a href="/skills/third">third</a> - card Uses`)
	// a reader sees the lists of the published text and no forms
	_, body = s.as("r").get("/skills/other")
	wantAll(t, fullMain(body), "scripts/run.sh")
	lacks(t, fullMain(body), "<form", "Mentioned by")
}

func TestDeleteMentionedInWeb(t *testing.T) {
	s := newSite(t)
	s.seedDeploy()
	other := s.draft("other")
	resp, body := s.as("w").post("/skills/other/delete", url.Values{"rev": {strconv.Itoa(other.Rev)}})
	wantStatus(t, resp, body, http.StatusConflict)
	wantAll(t, fullMain(body), `cannot be deleted: it is mentioned by <a href="/skills/deploy">deploy</a>`, "card Steps")
	s.mk("w", "third", "git", "# Third\n\n## Uses\n\nSee [[skill:other]].\n")
	resp, body = s.as("w").post("/skills/other/delete", url.Values{"rev": {strconv.Itoa(other.Rev)}})
	wantStatus(t, resp, body, http.StatusConflict)
	wantAll(t, fullMain(body), `<a href="/skills/deploy">deploy</a>`, `<a href="/skills/third">third</a>`)
	d := s.draft("deploy")
	resp, body = s.as("w").post("/skills/deploy/delete", url.Values{"rev": {strconv.Itoa(d.Rev)}})
	wantStatus(t, resp, body, http.StatusSeeOther)
}

func TestFileForms(t *testing.T) {
	s := newSite(t)
	s.seedDeploy()
	u := s.as("w")
	up := func(fields map[string]string, name, content string) (*http.Response, string) {
		fields["draft_rev"] = strconv.Itoa(s.draft("deploy").DraftRev)
		return u.postFile("/skills/deploy/files", fields, name, content)
	}
	resp, body := up(map[string]string{"path": "scripts/run.sh", "executable": "1"}, "run.sh", "echo 1\n")
	wantStatus(t, resp, body, http.StatusSeeOther)
	resp, body = up(map[string]string{"path": "scripts/run.sh"}, "run.sh", "echo 2\n")
	wantStatus(t, resp, body, http.StatusSeeOther)
	f := s.draft("deploy").Files
	if len(f) != 1 || f[0].Size != 7 || f[0].Executable {
		t.Fatalf("replace: %+v", f)
	}
	// the executable mark alone, without an upload
	resp, body = up(map[string]string{"path": "scripts/run.sh", "executable": "1"}, "", "")
	wantStatus(t, resp, body, http.StatusSeeOther)
	if f = s.draft("deploy").Files; !f[0].Executable || f[0].Size != 7 {
		t.Fatalf("executable: %+v", f)
	}
	// text is shown as text, whatever the name; binary and html are never rendered
	up(map[string]string{"path": "page.html"}, "page.html", "<script>alert(1)</script>")
	up(map[string]string{"path": "pic.svg"}, "pic.svg", "<svg onload=alert(1)/>")
	up(map[string]string{"path": "bin.dat"}, "bin.dat", "a\x00b\xff")
	for _, c := range []struct{ path, typ, disp string }{
		{"page.html", "text/plain; charset=utf-8", "inline"},
		{"pic.svg", "text/plain; charset=utf-8", "inline"},
		{"scripts/run.sh", "text/plain; charset=utf-8", "inline"},
		{"bin.dat", "application/octet-stream", "attachment"},
	} {
		resp, _ := u.get("/skills/deploy/files/" + c.path)
		if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != c.typ || !strings.HasPrefix(resp.Header.Get("Content-Disposition"), c.disp+";") ||
			resp.Header.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: %d %q %q %q", c.path, resp.StatusCode, resp.Header.Get("Content-Type"), resp.Header.Get("Content-Disposition"), resp.Header.Get("X-Content-Type-Options"))
		}
	}
	resp, _ = u.get("/skills/deploy/files/page.html?download=1")
	if !strings.HasPrefix(resp.Header.Get("Content-Disposition"), "attachment;") || resp.Header.Get("Content-Type") != "application/octet-stream" {
		t.Errorf("download of html: %q %q", resp.Header.Get("Content-Disposition"), resp.Header.Get("Content-Type"))
	}
	// delete
	resp, body = u.post("/skills/deploy/files/delete", url.Values{"path": {"bin.dat"}, "draft_rev": {strconv.Itoa(s.draft("deploy").DraftRev)}})
	wantStatus(t, resp, body, http.StatusSeeOther)
	for _, f := range s.draft("deploy").Files {
		if f.Path == "bin.dat" {
			t.Error("bin.dat is still there")
		}
	}
	s.publishReal("w", "deploy")
	// a reader cannot upload, and gets the published file only
	resp, body = s.as("r").postFile("/skills/deploy/files", map[string]string{"draft_rev": "1", "path": "x"}, "x", "x")
	wantStatus(t, resp, body, http.StatusForbidden)
	s.putFile("w", "deploy", "late.txt", "x", false)
	resp, _ = s.as("r").get("/skills/deploy/files/late.txt")
	if resp.StatusCode != http.StatusNotFound && resp.StatusCode != http.StatusForbidden {
		t.Errorf("reader got a draft file: %d", resp.StatusCode)
	}
}

func TestUploadIsBoundedAndChecked(t *testing.T) {
	s := newSite(t)
	s.seedDeploy()
	u := s.as("w")
	rev := func() string { return strconv.Itoa(s.draft("deploy").DraftRev) }
	// exactly the limit is stored; one byte more is refused with one status, nothing stored
	resp, body := u.postFile("/skills/deploy/files", map[string]string{"draft_rev": rev(), "path": "exact.bin"}, "big", strings.Repeat("a", skills.MaxFileBytes))
	wantStatus(t, resp, body, http.StatusSeeOther)
	if f, err := s.e.DraftFile(t.Context(), s.who("w"), "deploy", "exact.bin"); err != nil || len(f.Content) != skills.MaxFileBytes {
		t.Fatalf("exact file: %v", err)
	}
	resp, body = u.postFile("/skills/deploy/files", map[string]string{"draft_rev": rev(), "path": "big.bin"}, "big", strings.Repeat("a", skills.MaxFileBytes+1))
	wantStatus(t, resp, body, http.StatusBadRequest)
	resp, body = u.post("/skills/deploy/files/delete", url.Values{"path": {"exact.bin"}, "draft_rev": {rev()}})
	wantStatus(t, resp, body, http.StatusSeeOther)
	for _, path := range []string{"../x", "C:/y", "A.txt/", "SKILL.md", "a\\b"} {
		resp, body := u.postFile("/skills/deploy/files", map[string]string{"draft_rev": rev(), "path": path}, "f", "x")
		wantStatus(t, resp, body, http.StatusBadRequest)
	}
	u.postFile("/skills/deploy/files", map[string]string{"draft_rev": rev(), "path": "Notes.txt"}, "f", "x")
	resp, body = u.postFile("/skills/deploy/files", map[string]string{"draft_rev": rev(), "path": "notes.txt"}, "f", "x")
	wantStatus(t, resp, body, http.StatusBadRequest)
	wantAll(t, body, "names must differ in more than case")
	resp, body = u.postFile("/skills/deploy/files", map[string]string{"draft_rev": rev(), "path": "huge.bin"}, "big", strings.Repeat("a", skills.MaxFileBytes+(2<<20)))
	wantStatus(t, resp, body, http.StatusRequestEntityTooLarge)
	for _, f := range s.draft("deploy").Files {
		if strings.HasPrefix(f.Path, "big") || strings.HasPrefix(f.Path, "huge") {
			t.Errorf("stored %s", f.Path)
		}
	}
	// a stale draft revision shows the current text
	resp, body = u.postFile("/skills/deploy/files", map[string]string{"draft_rev": "1", "path": "late.txt"}, "f", "x")
	wantStatus(t, resp, body, http.StatusConflict)
}

func TestChangesPage(t *testing.T) {
	s := newSite(t)
	s.seedDeploy()
	s.publishReal("w", "deploy")
	d := s.draft("deploy")
	if _, err := s.e.UpdateSkill(t.Context(), s.who("w"), "deploy", skills.SkillPatch{Rev: d.Rev, Description: ptr("Changed words")}); err != nil {
		t.Fatal(err)
	}
	s.putFile("w", "deploy", "a.txt", "a", false)
	s.putFile("w", "deploy", "b.txt", "hidden\u200bchar", false)
	c := s.card("deploy", "Notes")
	if _, err := s.e.UpdateCard(t.Context(), s.who("w"), c.ID, skills.CardPatch{Rev: c.Rev, Body: ptr("Fresh note text.")}); err != nil {
		t.Fatal(err)
	}
	_, body := s.as("w").get("/skills/deploy/changes")
	main := fullMain(body)
	wantAll(t, main, "Fresh note text.", "Changed words", "added", "a.txt", "The check found", "hidden character U&#43;200B", `action="/skills/deploy/publish"`, `name="draft_rev"`)
	lacks(t, main, `name="override"`)
	resp, _ := s.as("r").get("/skills/deploy/changes")
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("reader: %d", resp.StatusCode)
	}
}

func ptr[T any](v T) *T { return &v }

func TestPublishRefusedThenOverridden(t *testing.T) {
	s := newSite(t)
	s.seedDeploy()
	s.putFile("w", "deploy", "x.txt", "hidden\u200bchar", false)
	post := func(who string, v url.Values) (*http.Response, string) {
		v.Set("draft_rev", strconv.Itoa(s.draft("deploy").DraftRev))
		return s.as(who).post("/skills/deploy/publish", v)
	}
	resp, body := post("w", url.Values{})
	wantStatus(t, resp, body, http.StatusBadRequest)
	wantAll(t, fullMain(body), "not published: x.txt line 1: hidden character U+200B")
	lacks(t, fullMain(body), `name="override"`)
	// a writer cannot override, even by posting the field
	resp, body = post("w", url.Values{"override": {"1"}})
	wantStatus(t, resp, body, http.StatusForbidden)
	// an admin sees the checkbox and publishes
	resp, body = post("adm", url.Values{})
	wantStatus(t, resp, body, http.StatusBadRequest)
	wantAll(t, fullMain(body), `name="override"`, "x.txt")
	resp, body = post("adm", url.Values{"override": {"1"}, "note": {"known"}})
	wantStatus(t, resp, body, http.StatusSeeOther)
	vs, _ := s.e.Versions(t.Context(), s.who("w"), "deploy")
	if len(vs) != 1 || !vs[0].Override {
		t.Fatalf("versions %+v", vs)
	}
	_, hist := s.as("adm").get("/history")
	wantAll(t, hist, "published over the check")
}

func TestVersionsAndRestore(t *testing.T) {
	s := newSite(t)
	s.seedDeploy()
	s.publishReal("w", "deploy")
	c := s.card("deploy", "Notes")
	if _, err := s.e.UpdateCard(t.Context(), s.who("w"), c.ID, skills.CardPatch{Rev: c.Rev, Body: ptr("Second text.")}); err != nil {
		t.Fatal(err)
	}
	s.publishReal("w", "deploy")
	u := s.as("w")
	_, body := u.get("/skills/deploy/versions")
	wantAll(t, fullMain(body), "wanda", time.Now().UTC().Format("2006-01-02 15:"), "/skills/deploy/versions/1", "/skills/deploy/versions/2", `value="1"`)
	_, body = u.get("/skills/deploy/versions/1")
	wantAll(t, fullMain(body), "Note text.")
	lacks(t, fullMain(body), "Second text.")
	resp, body := u.post("/skills/deploy/restore", url.Values{"version": {"1"}, "draft_rev": {strconv.Itoa(s.draft("deploy").DraftRev)}})
	wantStatus(t, resp, body, http.StatusSeeOther)
	if loc := resp.Header.Get("Location"); loc != "/skills/deploy/changes" {
		t.Errorf("location %q", loc)
	}
	if !strings.Contains(s.text("deploy"), "Note text.") {
		t.Error("the draft was not restored")
	}
	// a reader sees the list and no restore form; version 3 does not exist
	_, body = s.as("r").get("/skills/deploy/versions")
	lacks(t, fullMain(body), "<form")
	resp, _ = u.get("/skills/deploy/versions/9")
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("version 9: %d", resp.StatusCode)
	}
}

func TestDownload(t *testing.T) {
	s := newSite(t)
	s.seedDeploy()
	s.publishReal("w", "other")
	s.publishReal("w", "deploy")
	doc, err := s.e.GetSkill(t.Context(), s.who("r"), "deploy", 0)
	if err != nil {
		t.Fatal(err)
	}
	resp, body := s.as("r").get("/skills/deploy/SKILL.md")
	if body != doc.Markdown {
		t.Errorf("bytes differ:\n%q\n%q", body, doc.Markdown)
	}
	if cd := resp.Header.Get("Content-Disposition"); !strings.HasPrefix(cd, `attachment; filename="SKILL.md"`) || resp.Header.Get("Content-Type") != "text/markdown; charset=utf-8" {
		t.Errorf("headers %q %q", cd, resp.Header.Get("Content-Type"))
	}
	resp, _ = s.as("r").get("/skills/deploy/SKILL.md?version=7")
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("version 7: %d", resp.StatusCode)
	}
}

func TestImportIntoSkill(t *testing.T) {
	s := newSite(t)
	s.seedDeploy()
	u := s.as("w")
	fields := func() map[string]string {
		return map[string]string{"draft_rev": strconv.Itoa(s.draft("deploy").DraftRev)}
	}
	resp, body := u.postFile("/skills/deploy/import", fields(), "new.md", "# Deploy\n\nBrand new text.\n")
	wantStatus(t, resp, body, http.StatusSeeOther)
	if !strings.Contains(s.text("deploy"), "Brand new text.") || strings.Contains(s.text("deploy"), "Note text.") {
		t.Errorf("draft: %q", s.text("deploy"))
	}
	resp, body = u.postFile("/skills/deploy/import", fields(), "skill.zip", "x")
	wantStatus(t, resp, body, http.StatusBadRequest)
	wantAll(t, fullMain(body), "only markdown files (.md or .markdown) can be imported, not skill.zip")
	resp, body = u.postFile("/skills/deploy/import", map[string]string{"draft_rev": "1"}, "n.md", "# Deploy\n")
	wantStatus(t, resp, body, http.StatusConflict)
}

func TestDeletedPage(t *testing.T) {
	s := newSite(t)
	s.mk("w", "gone", "git", "# Gone\n")
	s.mk("w", "stays", "git", "# Stays\n")
	for _, n := range []string{"gone", "stays"} {
		if err := s.e.DeleteSkill(t.Context(), s.who("w"), n, s.draft(n).Rev); err != nil {
			t.Fatal(err)
		}
	}
	s.mk("w", "stays", "git", "# Other stays\n") // the name is taken again
	adm := s.as("adm")
	_, body := adm.get("/deleted")
	wantAll(t, fullMain(body), "gone", "stays", "wanda", "git", `action="/deleted/`, "<td>none</td>", time.Now().UTC().Format("2006-01-02 15:"))
	s.mk("w", "pub", "git", "# Pub\n")
	s.publishReal("w", "pub")
	if err := s.e.DeleteSkill(t.Context(), s.who("agent"), "pub", s.draft("pub").Rev); err != nil {
		t.Fatal(err)
	}
	_, body = adm.get("/deleted")
	wantAll(t, fullMain(body), "agents (implementor)", "<td>1</td>")
	_, home := adm.get("/")
	wantAll(t, home, "Deleted skills (3)")
	gone, _ := s.e.DeletedSkills(t.Context(), s.who("adm"))
	id := map[string]string{}
	for _, g := range gone {
		id[g.Name] = strconv.FormatInt(int64(g.ID), 10)
	}
	// a name in use shows the C7 text and keeps the form
	resp, body := adm.post("/deleted/"+id["stays"]+"/restore", url.Values{"name": {""}})
	wantStatus(t, resp, body, http.StatusConflict)
	wantAll(t, fullMain(body), `cannot be brought back: a skill named &#34;<a href="/skills/stays">stays</a>&#34; exists; give another name`, `action="/deleted/`+id["stays"])
	resp, body = adm.post("/deleted/"+id["stays"]+"/restore", url.Values{"name": {"stays-again"}})
	wantStatus(t, resp, body, http.StatusSeeOther)
	if loc := resp.Header.Get("Location"); loc != "/skills/stays-again" {
		t.Errorf("location %q", loc)
	}
	resp, body = adm.post("/deleted/"+id["gone"]+"/restore", url.Values{})
	wantStatus(t, resp, body, http.StatusSeeOther)
	// a writer, a reader and an agent are refused and see no link
	for _, who := range []string{"w", "r", "agent"} {
		resp, _ := s.as(who).get("/deleted")
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s GET: %d", who, resp.StatusCode)
		}
		resp, body := s.as(who).post("/deleted/"+id["gone"]+"/restore", url.Values{})
		wantStatus(t, resp, body, http.StatusForbidden)
		_, home := s.as(who).get("/")
		lacks(t, home, "/deleted")
	}
}

func TestFileLinksEscapeThePath(t *testing.T) {
	s := newSite(t)
	s.seedDeploy()
	u := s.as("w")
	names := []string{"a#b.txt", "a?b.txt", "a%20b.txt", "a b.txt", "\u00e9.txt", "dir x/\u00e9 #1.txt"}
	for _, n := range names {
		resp, body := u.postFile("/skills/deploy/files", map[string]string{"draft_rev": strconv.Itoa(s.draft("deploy").DraftRev), "path": n}, "f", "content of "+n)
		wantStatus(t, resp, body, http.StatusSeeOther)
	}
	s.publishReal("w", "deploy")
	for _, who := range []string{"w", "r"} {
		_, page := s.as(who).get("/skills/deploy")
		for _, n := range names {
			href := ""
			parts := strings.Split(n, "/")
			for i, p := range parts {
				parts[i] = url.PathEscape(p)
			}
			href = "/skills/deploy/files/" + strings.Join(parts, "/")
			wantAll(t, page, `href="`+href+`"`)
			for _, q := range []string{"", "?version=1"} {
				resp, body := s.as(who).get(href + q)
				if resp.StatusCode != 200 || body != "content of "+n {
					t.Errorf("%s %s%s: %d %q", who, href, q, resp.StatusCode, body)
				}
			}
		}
	}
	_, page := u.get("/skills/deploy/versions/1")
	wantAll(t, page, `href="/skills/deploy/files/a%23b.txt?version=1"`)
}

func TestReplaceKeepsTheExecutableMark(t *testing.T) {
	s := newSite(t)
	s.seedDeploy()
	s.putFile("w", "deploy", "run.sh", "echo\n", true)
	s.putFile("w", "deploy", "plain.txt", "x", false)
	_, page := s.as("w").get("/skills/deploy")
	re := regexp.MustCompile(`name="path" value="run.sh"><input type="file"[^>]*><label><input type="checkbox" name="executable" value="1" checked>`)
	if !re.MatchString(page) {
		t.Errorf("replace form of run.sh is not pre-checked:\n%s", fullMain(page))
	}
	lacks(t, page, `name="path" value="plain.txt"><input type="file" name="file" required aria-label="Replace plain.txt"><label><input type="checkbox" name="executable" value="1" checked>`)
	// posting the pre-checked form keeps the mark; unticking drops it
	resp, body := s.as("w").postFile("/skills/deploy/files", map[string]string{"draft_rev": strconv.Itoa(s.draft("deploy").DraftRev), "path": "run.sh", "executable": "1"}, "run.sh", "new\n")
	wantStatus(t, resp, body, http.StatusSeeOther)
	for _, f := range s.draft("deploy").Files {
		if f.Path == "run.sh" && !f.Executable {
			t.Error("the mark was lost")
		}
	}
	resp, body = s.as("w").postFile("/skills/deploy/files", map[string]string{"draft_rev": strconv.Itoa(s.draft("deploy").DraftRev), "path": "run.sh"}, "run.sh", "newer\n")
	wantStatus(t, resp, body, http.StatusSeeOther)
	for _, f := range s.draft("deploy").Files {
		if f.Path == "run.sh" && f.Executable {
			t.Error("unticking did not drop the mark")
		}
	}
}

func TestAgentAdminCannotOverride(t *testing.T) {
	s := newSite(t)
	s.seedDeploy()
	s.putFile("w", "deploy", "x.txt", "hidden\u200bchar", false)
	a := s.who("adm")
	a.AgentClient = true
	_, err := s.e.Publish(t.Context(), a, "deploy", skills.PublishInput{DraftRev: s.draft("deploy").DraftRev, Override: true})
	if !errors.Is(err, skills.ErrForbidden) {
		t.Errorf("err %v", err)
	}
}
