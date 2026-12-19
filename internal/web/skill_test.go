package web_test

import (
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/szymonrychu/any-skills/internal/skills"
)

const deployText = "# Deploy\n\nIntro.\n\n## Steps\n\nDo [[skill:other]] first.\n\n## Notes\n\nNote text.\n\n### Deep\n\nDeep text.\n"

// seedDeploy makes the skill deploy (with a reference to other) and returns it.
func (s *site) seedDeploy() skills.Draft {
	s.t.Helper()
	s.mk("w", "other", "git", "# Other\n\nText.\n")
	return s.mk("w", "deploy", "git", deployText)
}

func (s *site) draft(name string) skills.Draft {
	s.t.Helper()
	d, err := s.e.GetDraft(s.t.Context(), s.who("w"), name)
	if err != nil {
		s.t.Fatal(err)
	}
	return d
}

func (s *site) card(name, title string) skills.Card {
	s.t.Helper()
	for _, c := range s.draft(name).Cards {
		if c.Title == title {
			return c
		}
	}
	s.t.Fatalf("no card %q", title)
	return skills.Card{}
}

func (s *site) text(name string) string {
	s.t.Helper()
	f, err := s.e.DraftFile(s.t.Context(), s.who("w"), name, "SKILL.md")
	if err != nil {
		s.t.Fatal(err)
	}
	return string(f.Content)
}

func idStr(c skills.Card) string  { return strconv.FormatInt(int64(c.ID), 10) }
func revStr(c skills.Card) string { return strconv.Itoa(c.Rev) }

func fullMain(body string) string {
	if i := strings.Index(body, "<main>"); i >= 0 {
		body = body[i:]
	}
	if i := strings.Index(body, "</main>"); i >= 0 {
		body = body[:i]
	}
	return body
}

func TestCardForms(t *testing.T) {
	s := newSite(t)
	s.seedDeploy()
	u := s.as("w")
	post := func(path string, v url.Values, want int) string {
		t.Helper()
		resp, body := u.post(path, v)
		wantStatus(t, resp, body, want)
		return resp.Header.Get("Location")
	}

	// add a child under Steps, opens in the editor
	steps := s.card("deploy", "Steps")
	loc := post("/skills/deploy/cards", url.Values{"parent": {idStr(steps)}, "title": {"Added"}}, http.StatusSeeOther)
	if !strings.Contains(loc, "edit=1") || !strings.HasPrefix(loc, "/skills/deploy?card=") {
		t.Errorf("add redirects to %q", loc)
	}
	added := s.card("deploy", "Added")
	if added.Parent != steps.ID {
		t.Errorf("added under %d, want %d", added.Parent, steps.ID)
	}
	_, page := u.get(loc)
	wantAll(t, page, `action="/cards/`+idStr(added)+`/save"`, `name="rev" value="`+revStr(added)+`"`, `data-editor`)

	// save
	post("/cards/"+idStr(added)+"/save", url.Values{"rev": {revStr(added)}, "title": {"Renamed"}, "body": {"Body of it.\r\nSecond line."}}, http.StatusSeeOther)
	renamed := s.card("deploy", "Renamed")
	if renamed.Rev == added.Rev || !strings.Contains(renamed.Body, "Body of it.") {
		t.Errorf("save: %+v", renamed)
	}
	_, page = u.get("/skills/deploy?card=" + idStr(renamed))
	wantAll(t, page, `name="rev" value="`+revStr(renamed)+`"`, "Body of it.")

	// move: down, up, in, out
	notes := s.card("deploy", "Notes")
	post("/cards/"+idStr(steps)+"/move", url.Values{"rev": {revStr(s.card("deploy", "Steps"))}, "dir": {"down"}}, http.StatusSeeOther)
	d := s.draft("deploy")
	if d.Cards[1].Title != "Notes" {
		t.Errorf("after down: %v", titles(d))
	}
	post("/cards/"+idStr(steps)+"/move", url.Values{"rev": {revStr(s.card("deploy", "Steps"))}, "dir": {"up"}}, http.StatusSeeOther)
	if d = s.draft("deploy"); d.Cards[1].Title != "Steps" {
		t.Errorf("after up: %v", titles(d))
	}
	post("/cards/"+idStr(notes)+"/move", url.Values{"rev": {revStr(s.card("deploy", "Notes"))}, "dir": {"in"}}, http.StatusSeeOther)
	if c := s.card("deploy", "Notes"); c.Parent != steps.ID || c.Depth != 3 {
		t.Errorf("after in: %+v", c)
	}
	post("/cards/"+idStr(notes)+"/move", url.Values{"rev": {revStr(s.card("deploy", "Notes"))}, "dir": {"out"}}, http.StatusSeeOther)
	if c := s.card("deploy", "Notes"); c.Depth != 2 {
		t.Errorf("after out: %+v", c)
	}
	// drag and drop: after a card, or first under a parent
	deep := s.card("deploy", "Deep")
	post("/cards/"+idStr(deep)+"/move", url.Values{"rev": {revStr(deep)}, "first_under": {idStr(steps)}}, http.StatusSeeOther)
	if c := s.card("deploy", "Deep"); c.Parent != steps.ID || c.Position != 0 {
		t.Errorf("after drop first under: %+v", c)
	}
	nt := s.card("deploy", "Notes")
	deep = s.card("deploy", "Deep")
	post("/cards/"+idStr(deep)+"/move", url.Values{"rev": {revStr(deep)}, "after": {idStr(nt)}, "after_rev": {revStr(nt)}, "parent": {strconv.FormatInt(int64(nt.Parent), 10)}}, http.StatusSeeOther)
	if c := s.card("deploy", "Deep"); c.Parent != nt.Parent || c.Position != nt.Position+1 {
		t.Errorf("after drop after: %+v, notes %+v", c, nt)
	}
	// the neighbour changed since the page was drawn: stale, nothing moved
	deep = s.card("deploy", "Deep")
	before := s.text("deploy")
	resp, body := u.post("/cards/"+idStr(deep)+"/move", url.Values{"rev": {revStr(deep)}, "after": {idStr(nt)}, "after_rev": {"99"}, "parent": {strconv.FormatInt(int64(nt.Parent), 10)}})
	wantStatus(t, resp, body, http.StatusConflict)
	wantAll(t, fullMain(body), "so nothing was saved. Current text:")
	if s.text("deploy") != before {
		t.Errorf("a stale drop moved the card")
	}
	// the neighbour is no longer under that parent: stale, nothing moved
	deep = s.card("deploy", "Deep")
	before = s.text("deploy")
	resp, body = u.post("/cards/"+idStr(deep)+"/move", url.Values{"rev": {revStr(deep)}, "after": {idStr(nt)}, "after_rev": {revStr(nt)}, "parent": {idStr(steps)}})
	wantStatus(t, resp, body, http.StatusConflict)
	wantAll(t, fullMain(body), "so nothing was saved. Current text:")
	if s.text("deploy") != before {
		t.Errorf("a stale drop moved the card")
	}

	// split at an offset, join back, explode, delete
	intro := s.card("deploy", "Notes")
	post("/cards/"+idStr(intro)+"/split", url.Values{"rev": {revStr(intro)}, "at": {"5"}, "split_title": {"Second half"}}, http.StatusSeeOther)
	if c := s.card("deploy", "Second half"); !strings.Contains(c.Body, "text.") {
		t.Errorf("split: %+v", c)
	}
	second := s.card("deploy", "Second half")
	post("/cards/"+idStr(second)+"/join", url.Values{"rev": {revStr(second)}}, http.StatusSeeOther)
	for _, c := range s.draft("deploy").Cards {
		if c.Title == "Second half" {
			t.Errorf("join left the card: %v", titles(s.draft("deploy")))
		}
	}
	top := s.draft("deploy").Cards[0]
	post("/cards/"+idStr(top)+"/save", url.Values{"rev": {revStr(top)}, "title": {top.Title}, "body": {"Intro.\n\n## Made\n\nfrom heading\n"}}, http.StatusSeeOther)
	top = s.draft("deploy").Cards[0]
	post("/cards/"+idStr(top)+"/explode", url.Values{"rev": {revStr(top)}}, http.StatusSeeOther)
	made := s.card("deploy", "Made")
	post("/cards/"+idStr(made)+"/delete", url.Values{"rev": {revStr(made)}}, http.StatusSeeOther)
	for _, c := range s.draft("deploy").Cards {
		if c.Title == "Made" {
			t.Errorf("delete left the card")
		}
	}
	// the page shows the forms with the new revisions
	_, page = u.get("/skills/deploy")
	for _, c := range s.draft("deploy").Cards {
		wantAll(t, page, `id="card-`+idStr(c)+`"`, `data-rev="`+revStr(c)+`"`)
	}
}

func titles(d skills.Draft) []string {
	var out []string
	for _, c := range d.Cards {
		out = append(out, c.Title)
	}
	return out
}

func TestCardRefusalsShowTheirText(t *testing.T) {
	s := newSite(t)
	s.seedDeploy()
	u := s.as("w")
	steps, notes, top := s.card("deploy", "Steps"), s.card("deploy", "Notes"), s.draft("deploy").Cards[0]
	cases := []struct {
		name, path string
		form       url.Values
		want       string
	}{
		{"title ends in #", "/skills/deploy/cards", url.Values{"parent": {idStr(steps)}, "title": {"Bad #"}}, "a card title is one line of 1 to 200 characters"},
		{"empty title", "/skills/deploy/cards", url.Values{"parent": {idStr(steps)}, "title": {""}}, "a card title is one line of 1 to 200 characters"},
		{"join first child", "/cards/" + idStr(steps) + "/join", url.Values{"rev": {revStr(steps)}}, "first"},
		{"join top", "/cards/" + idStr(top) + "/join", url.Values{"rev": {revStr(top)}}, "top card"},
		{"split top", "/cards/" + idStr(top) + "/split", url.Values{"rev": {revStr(top)}, "at": {"2"}, "split_title": {"x"}}, "top card"},
		{"move top", "/cards/" + idStr(top) + "/move", url.Values{"rev": {revStr(top)}, "dir": {"down"}}, "top card"},
		{"delete top", "/cards/" + idStr(top) + "/delete", url.Values{"rev": {revStr(top)}}, "top card"},
		{"in without sibling", "/cards/" + idStr(steps) + "/move", url.Values{"rev": {revStr(steps)}, "dir": {"in"}}, "no card before"},
		{"explode without headings", "/cards/" + idStr(notes) + "/explode", url.Values{"rev": {revStr(notes)}}, "heading"},
		{"unknown reference", "/cards/" + idStr(notes) + "/save", url.Values{"rev": {revStr(notes)}, "title": {"Notes"}, "body": {"see [[skill:nope]]"}}, `no skill is named "nope"`},
	}
	for _, c := range cases {
		before := s.text("deploy")
		resp, body := u.post(c.path, c.form)
		if resp.StatusCode < 400 || resp.StatusCode >= 500 {
			t.Errorf("%s: status %d", c.name, resp.StatusCode)
			continue
		}
		if !strings.Contains(html.UnescapeString(fullMain(body)), c.want) {
			t.Errorf("%s: page lacks %q:\n%s", c.name, c.want, mainOf(body))
		}
		if s.text("deploy") != before {
			t.Errorf("%s: the text changed", c.name)
		}
	}
	// a refused save keeps what was typed, in the editor
	_, body := u.post("/cards/"+idStr(notes)+"/save", url.Values{"rev": {revStr(notes)}, "title": {"Notes"}, "body": {"typed <b>text</b> [[skill:nope]]"}})
	wantAll(t, body, "typed &lt;b&gt;text&lt;/b&gt; [[skill:nope]]", `data-editor`)
}

func TestStaleSaveShowsBothTexts(t *testing.T) {
	s := newSite(t)
	s.seedDeploy()
	steps := s.card("deploy", "Steps")
	// another tab saves first
	other := "Changed elsewhere."
	if _, err := s.e.UpdateCard(t.Context(), s.who("w"), steps.ID, skills.CardPatch{Rev: steps.Rev, Body: &other}); err != nil {
		t.Fatal(err)
	}
	now := s.card("deploy", "Steps")
	u := s.as("w")
	before := s.text("deploy")
	resp, body := u.post("/cards/"+idStr(steps)+"/save", url.Values{"rev": {revStr(steps)}, "title": {"Steps"}, "body": {"My <i>edit</i> of it."}})
	wantStatus(t, resp, body, http.StatusConflict)
	main := fullMain(body)
	stale := "card " + idStr(steps) + " changed since revision " + revStr(steps) + " (now " + revStr(now) + "), so nothing was saved. Current text:"
	wantAll(t, main, stale, "Changed elsewhere.", "My &lt;i&gt;edit&lt;/i&gt; of it.", `name="rev" value="`+revStr(now)+`"`, `action="/cards/`+idStr(steps)+`/save"`, "data-editor")
	if strings.Contains(main, "<i>edit</i>") {
		t.Errorf("my text is not escaped")
	}
	if s.text("deploy") != before {
		t.Errorf("a stale save changed the draft")
	}
	// the form on that page saves with the new revision
	resp, body = u.post("/cards/"+idStr(steps)+"/save", url.Values{"rev": {revStr(now)}, "title": {"Steps"}, "body": {"My edit of it."}})
	wantStatus(t, resp, body, http.StatusSeeOther)
	// another operation on an old revision shows the text too
	resp, body = u.post("/cards/"+idStr(steps)+"/delete", url.Values{"rev": {revStr(steps)}})
	wantStatus(t, resp, body, http.StatusConflict)
	wantAll(t, fullMain(body), "so nothing was saved. Current text:", "My edit of it.")
}

var textareaRE = regexp.MustCompile(`(?s)<textarea name="body"[^>]*>(.*?)</textarea>`)

// browserText reads the text area of the page's edit form the way a browser
// does: one newline right after the tag is dropped, character references are
// decoded, and the value is the text with every line break normalised to LF.
func browserText(t *testing.T, page string) string {
	t.Helper()
	m := textareaRE.FindStringSubmatch(page)
	if m == nil {
		t.Fatalf("no text area:\n%s", mainOf(page))
	}
	v := strings.TrimPrefix(m[1], "\n")
	v = html.UnescapeString(v)
	v = strings.ReplaceAll(v, "\r\n", "\n")
	return strings.ReplaceAll(v, "\r", "\n")
}

func TestNoScriptSaveKeepsBytes(t *testing.T) {
	s := newSite(t)
	src := "# T\r\n\r\nline one\r\nline two\r\n\r\n## LF\n\nalpha\nbeta\n\n## Mixed\r\n\r\nx\r\ny\nz\r\n"
	s.mk("w", "bytes", "git", src)
	u := s.as("w")
	if got := s.text("bytes"); !strings.HasSuffix(got, src) {
		t.Fatalf("stored text is not the source:\n%q", got)
	}
	for _, c := range s.draft("bytes").Cards {
		before := s.text("bytes")
		_, page := u.get("/skills/bytes?card=" + idStr(c) + "&edit=1")
		val := browserText(t, page)
		// a browser submits line breaks as CRLF
		sent := strings.ReplaceAll(val, "\n", "\r\n")
		resp, body := u.post("/cards/"+idStr(c)+"/save", url.Values{"rev": {revStr(c)}, "title": {c.Title}, "body": {sent}})
		wantStatus(t, resp, body, http.StatusSeeOther)
		if after := s.text("bytes"); after != before {
			t.Errorf("card %q: unedited save changed the bytes:\n%q\n%q", c.Title, before, after)
		}
		// an edit changes only that card
		edited := strings.ReplaceAll(val+"\nAdded line.", "\n", "\r\n")
		again := s.card("bytes", c.Title)
		resp, body = u.post("/cards/"+idStr(c)+"/save", url.Values{"rev": {revStr(again)}, "title": {c.Title}, "body": {edited}})
		wantStatus(t, resp, body, http.StatusSeeOther)
		after := s.text("bytes")
		if !strings.Contains(after, "Added line.") || len(after) > len(before)+len("\r\nAdded line.")+2 {
			t.Errorf("card %q: edit gave %q", c.Title, after)
		}
		// put the card back for the next round
		restore := s.card("bytes", c.Title)
		orig := c.Body
		if _, err := s.e.UpdateCard(t.Context(), s.who("w"), c.ID, skills.CardPatch{Rev: restore.Rev, Body: &orig}); err != nil {
			t.Fatal(err)
		}
		if got := s.text("bytes"); got != before {
			t.Errorf("card %q: could not restore:\n%q\n%q", c.Title, before, got)
		}
	}
	// the reader of a text area keeps a CR as a character reference
	_, page := u.get("/skills/bytes?card=" + idStr(s.draft("bytes").Cards[0]) + "&edit=1")
	if !strings.Contains(page, "&#13;") {
		t.Errorf("a CR is not written as &#13;:\n%s", mainOf(page))
	}
	if !regexp.MustCompile(`<textarea name="body"[^>]*data-editor[^>]*>\n`).MatchString(page) {
		t.Errorf("the text area does not start with an extra newline")
	}
}

func TestBodyJSONWins(t *testing.T) {
	s := newSite(t)
	s.seedDeploy()
	steps := s.card("deploy", "Steps")
	resp, body := s.as("w").post("/cards/"+idStr(steps)+"/save", url.Values{"rev": {revStr(steps)}, "title": {"Steps"}, "body": {"ignored"}, "body_json": {`"from json\nsecond"`}})
	wantStatus(t, resp, body, http.StatusSeeOther)
	if c := s.card("deploy", "Steps"); c.Body != "from json\nsecond" {
		t.Errorf("body %q", c.Body)
	}
	resp, body = s.as("w").post("/cards/"+idStr(steps)+"/save", url.Values{"rev": {revStr(s.card("deploy", "Steps"))}, "title": {"Steps"}, "body_json": {`not json`}})
	wantStatus(t, resp, body, http.StatusBadRequest)
}

func TestRenderedReferenceIsALink(t *testing.T) {
	s := newSite(t)
	s.mk("w", "other", "git", "# O\n")
	s.mk("w", "ref", "git", "# Ref <img src=x>\n\nSee [[skill:other]] and `[[skill:other]]` and <b>raw</b> and <script>alert(1)</script>.\n\n```\n[[skill:other]]\n```\n")
	_, page := s.as("w").get("/skills/ref")
	main := fullMain(page)
	if i := strings.Index(main, `<aside`); i >= 0 { // the side panel lists mentions as links too
		main = main[:i]
	}
	if n := strings.Count(main, `href="/skills/other"`); n != 1 {
		t.Errorf("%d links to other, want 1:\n%s", n, main)
	}
	lacks(t, main, "<b>raw</b>", "<script>alert", "<img src=x>")
	wantAll(t, main, "&lt;img src=x&gt;", "[[skill:other]]")
}

func TestReaderSeesPublishedText(t *testing.T) {
	s := newSite(t)
	s.mk("w", "other", "git", "# O\n")
	d := s.mk("w", "deploy", "git", "# Deploy\n\nPublished text with [[skill:other]].\n")
	s.publish("w", "other", 1, false)
	if _, err := s.e.Publish(t.Context(), s.who("w"), "deploy", skills.PublishInput{DraftRev: d.DraftRev}); err != nil {
		t.Fatal(err)
	}
	top := s.draft("deploy").Cards[0]
	edited := "DRAFT ONLY text."
	if _, err := s.e.UpdateCard(t.Context(), s.who("w"), top.ID, skills.CardPatch{Rev: top.Rev, Body: &edited}); err != nil {
		t.Fatal(err)
	}
	r := s.as("r")
	resp, page := r.get("/skills/deploy")
	wantStatus(t, resp, page, http.StatusOK)
	main := fullMain(page)
	wantAll(t, main, "Published text with", `href="/skills/other"`)
	lacks(t, main, "DRAFT ONLY", "<form", "<textarea", "csrf", "data-editor")
	// the writer sees the draft
	_, page = s.as("w").get("/skills/deploy")
	wantAll(t, fullMain(page), "DRAFT ONLY text.", "<form")
	// edit=1 gives a reader nothing to edit; posts are refused
	_, page = r.get("/skills/deploy?card=" + idStr(top) + "&edit=1")
	lacks(t, fullMain(page), "<textarea", "<form")
	resp, body := r.post("/cards/"+idStr(top)+"/save", url.Values{"rev": {revStr(top)}, "title": {"x"}, "body": {"hacked"}})
	wantStatus(t, resp, body, http.StatusForbidden)
	resp, body = r.post("/skills/deploy/cards", url.Values{"parent": {idStr(top)}, "title": {"x"}})
	wantStatus(t, resp, body, http.StatusForbidden)
	if strings.Contains(s.text("deploy"), "hacked") {
		t.Errorf("a reader changed the draft")
	}
	// a skill without a published version is not found for a reader
	s.mk("w", "unpub", "git", "# U\n")
	resp, body = r.get("/skills/unpub")
	wantStatus(t, resp, body, http.StatusNotFound)
	// no role at all
	resp, body = s.as("x").get("/skills/deploy")
	wantStatus(t, resp, body, http.StatusForbidden)
}

func TestSkillPageTenantsAndEscaping(t *testing.T) {
	s := newSite(t)
	s.seedDeploy()
	card := s.card("deploy", "Steps")
	wb := s.as("wb")
	resp, body := wb.get("/skills/deploy")
	wantStatus(t, resp, body, http.StatusNotFound)
	resp, body = wb.post("/cards/"+idStr(card)+"/save", url.Values{"rev": {revStr(card)}, "title": {"x"}, "body": {"stolen"}})
	wantStatus(t, resp, body, http.StatusNotFound)
	resp, body = wb.post("/skills/deploy/cards", url.Values{"parent": {idStr(card)}, "title": {"x"}})
	wantStatus(t, resp, body, http.StatusNotFound)
	// a title with markup is escaped in the page and in the form
	steps := s.card("deploy", "Steps")
	t1 := `<script>x</script> "q"`
	if _, err := s.e.UpdateCard(t.Context(), s.who("w"), steps.ID, skills.CardPatch{Rev: steps.Rev, Title: &t1}); err != nil {
		t.Fatal(err)
	}
	_, page := s.as("w").get("/skills/deploy?card=" + idStr(steps) + "&edit=1")
	lacks(t, fullMain(page), "<script>x", `"q"`)
	wantAll(t, fullMain(page), "&lt;script&gt;x&lt;/script&gt;")
	// missing card id stays 404
	resp, body = s.as("w").post("/cards/999999/save", url.Values{"rev": {"1"}, "title": {"x"}})
	wantStatus(t, resp, body, http.StatusNotFound)
	resp, body = s.as("w").post("/cards/abc/save", url.Values{"rev": {"1"}})
	wantStatus(t, resp, body, http.StatusNotFound)
}

func TestSplitOffsetCountsLineBreaksOnce(t *testing.T) {
	s := newSite(t)
	s.mk("w", "crlf", "git", "# T\r\n\r\nintro\r\n\r\n## C\r\n\r\nabc\r\ndef\r\nghi\r\n")
	c := s.card("crlf", "C")
	u := s.as("w")
	// the browser counts "abc\ndef" as 7 characters
	resp, body := u.post("/cards/"+idStr(c)+"/split", url.Values{"rev": {revStr(c)}, "at": {"7"}, "split_title": {"Rest"}})
	wantStatus(t, resp, body, http.StatusSeeOther)
	if rest := s.card("crlf", "Rest"); !strings.Contains(rest.Body, "ghi") || strings.Contains(rest.Body, "def") {
		t.Errorf("rest %q", rest.Body)
	}
	if first := s.card("crlf", "C"); !strings.HasSuffix(strings.TrimRight(first.Body, "\r\n"), "def") {
		t.Errorf("first %q", first.Body)
	}
	// the edit form's split saves what was typed first
	c = s.card("crlf", "C")
	resp, body = u.post("/cards/"+idStr(c)+"/split", url.Values{"rev": {revStr(c)}, "at": {"3"}, "split_title": {"Cut"}, "title": {"C"}, "body": {"xyz\r\nabc"}})
	wantStatus(t, resp, body, http.StatusSeeOther)
	if got := s.card("crlf", "C").Body; got != "xyz" {
		t.Errorf("first part %q", got)
	}
}

func TestSplitNeedsAnOffsetAndATitle(t *testing.T) {
	s := newSite(t)
	s.seedDeploy()
	u := s.as("w")
	_, page := u.get("/skills/deploy?edit=1&card=" + idStr(s.card("deploy", "Steps")))
	if !regexp.MustCompile(`<input type="number" name="at"[^>]*required`).MatchString(page) || regexp.MustCompile(`name="at"[^>]*value=`).MatchString(page) {
		t.Errorf("the offset field has a default or is not required:\n%s", mainOf(page))
	}
	wantAll(t, page, `name="split_title" maxlength="200" required`)
	c := s.card("deploy", "Steps")
	size := len([]rune(c.Body))
	for name, v := range map[string]url.Values{
		"empty":    {"at": {""}, "split_title": {"x"}},
		"zero":     {"at": {"0"}, "split_title": {"x"}},
		"past end": {"at": {strconv.Itoa(size + 5)}, "split_title": {"x"}},
		"at end":   {"at": {strconv.Itoa(size)}, "split_title": {"x"}},
		"no title": {"at": {"3"}, "split_title": {" "}},
	} {
		before := s.text("deploy")
		v.Set("rev", revStr(c))
		resp, body := u.post("/cards/"+idStr(c)+"/split", v)
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: status %d\n%s", name, resp.StatusCode, mainOf(body))
		}
		if s.text("deploy") != before {
			t.Errorf("%s: the text changed", name)
		}
	}
}

func TestRefusedSplitPutsTheCardBack(t *testing.T) {
	s := newSite(t)
	s.seedDeploy()
	c := s.card("deploy", "Steps") // "Do [[skill:other]] first."
	before := s.text("deploy")
	events := func() int {
		h, err := s.e.History(t.Context(), s.who("w"), skills.HistoryFilter{Skill: "deploy", Limit: 500})
		if err != nil {
			t.Fatal(err)
		}
		return len(h)
	}
	nEvents := events()
	u := s.as("w")
	typed := "Do [[skill:other]] first. Typed."
	resp, body := u.post("/cards/"+idStr(c)+"/split", url.Values{"rev": {revStr(c)}, "at": {"8"}, "split_title": {"Cut"}, "title": {"Steps"}, "body": {typed}})
	wantStatus(t, resp, body, http.StatusBadRequest)
	wantAll(t, html.UnescapeString(fullMain(body)), "inside a reference", typed, "data-editor")
	if s.text("deploy") != before {
		t.Errorf("a refused split left the typed text saved")
	}
	if got := s.card("deploy", "Steps"); got.Body != c.Body || got.Rev != c.Rev {
		t.Errorf("body %q rev %d, want rev %d", got.Body, got.Rev, c.Rev)
	}
	if n := events(); n != nEvents {
		t.Errorf("%d events, want %d", n, nEvents)
	}
}

func TestExplodeIgnoresHeadingsInCode(t *testing.T) {
	s := newSite(t)
	s.mk("w", "fence", "git", "# F\n\n## Code\n\n```\n# not a heading\n```\n\n## Real\n\ntext\n\n### Sub\n\nbody\n")
	s.mk("w", "fence2", "git", "# F\n\nA\n\n```\n# comment\n```\n")
	_, page := s.as("w").get("/skills/fence2")
	lacks(t, fullMain(page), "Explode headings")
	// a card whose text holds a heading offers explode
	c := s.draft("fence2").Cards[0]
	body := "A\n\n## Sub\n\nx\n"
	if _, err := s.e.UpdateCard(t.Context(), s.who("w"), c.ID, skills.CardPatch{Rev: c.Rev, Body: &body}); err != nil {
		t.Fatal(err)
	}
	_, page = s.as("w").get("/skills/fence2")
	wantAll(t, fullMain(page), "Explode headings")
}

// renderTime is how long the page of a skill with n cards takes.
func renderTime(t *testing.T, name string, n int) time.Duration {
	t.Helper()
	s := newSite(t)
	s.mk("w", name, "git", "# Big\n")
	top := s.draft(name).Cards[0]
	for done := 0; done < n; done += 500 {
		nodes := make([]skills.CardNode, min(500, n-done))
		for i := range nodes {
			nodes[i] = skills.CardNode{Title: "Card " + strconv.Itoa(done+i), Body: "text"}
		}
		if _, err := s.e.AddCardTree(t.Context(), s.who("w"), name, top.ID, nodes); err != nil {
			t.Fatal(err)
		}
	}
	u := s.as("w")
	start := time.Now()
	resp, body := u.get("/skills/" + name)
	d := time.Since(start)
	wantStatus(t, resp, body, http.StatusOK)
	return d
}

// TestBigSkillRendersLinearly proves the page costs O(n): ten times the cards
// take about ten times as long (a quadratic page would take about a hundred).
func TestBigSkillRendersLinearly(t *testing.T) {
	small, large := renderTime(t, "small", 300), renderTime(t, "large", 3000)
	if large > 60*time.Second {
		t.Errorf("3000 cards took %v", large)
	}
	if ratio := float64(large) / float64(max(small, 10*time.Millisecond)); ratio > 30 {
		t.Errorf("3000 cards took %v, 300 took %v: ratio %.0f", large, small, ratio)
	}
}

func TestImportedSkillPageIsReadOnly(t *testing.T) {
	s, _, _ := importSite(t)
	s.scanned()
	s.publishReal("w", "review")
	s.mk("w", "plain", "misc", "# P\n\n## Steps\n\nDo.\n")
	s.publishReal("w", "plain")
	u := s.as("w")
	controls := []string{`id="form-move"`, `outline.js`, `id="form-settings"`, `id="form-delete-skill"`, `id="form-upload"`, `id="form-import"`, `id="link-edit-`, `class="ol-ops"`}

	_, body := u.get("/skills/review")
	m := fullMain(body)
	wantAll(t, m, `<span class="badge">read-only</span>`, "example-org/skills", "<code>v1</code>", "<code>aaaaaaa</code>", `/skills/review/changes`)
	lacks(t, m, controls...)
	_, body = u.get("/skills/review/versions")
	wantAll(t, fullMain(body), "review")
	lacks(t, fullMain(body), "Restore")
	_, body = u.get("/skills/review/versions/1")
	lacks(t, fullMain(body), "Restore")

	_, body = u.get("/skills/plain")
	wantAll(t, fullMain(body), controls...)
	_, body = u.get("/skills/plain/versions")
	wantAll(t, fullMain(body), "Restore")
}
