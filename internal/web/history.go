package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"

	"github.com/szymonrychu/any-skills/internal/skills"
)

const (
	historyPage = 100
)

// registerHistory adds the history page.
func registerHistory(page pageRegistrar) {
	page("GET /history", (*handler).history)
}

// event is one line of the history page.
type event struct {
	skills.Event
	What   string // the action in words
	By     string // who did it, as Principal.By writes it
	Detail string // what changed, from the event's data
	Live   bool   // the skill still exists and the caller may open it
}

// detailOf reads the few fields of an event's data that the page shows.
func detailOf(e skills.Event) string {
	var d map[string]any
	if json.Unmarshal(e.Data, &d) != nil {
		return ""
	}
	str := func(k string) string { s, _ := d[k].(string); return s }
	switch e.Action {
	case "skill_renamed", "category_renamed":
		return "from " + str("from") + " to " + str("to")
	case "skill_created":
		return "in " + str("category")
	case "category_created", "category_deleted":
		return str("name")
	case "published":
		v, _ := d["version"].(float64)
		return "version " + strconv.Itoa(int(v))
	case "file_put", "file_deleted":
		return str("path")
	}
	return ""
}

func byOf(e skills.Event) string {
	by := e.ActorName
	if by == "" {
		by = e.Actor
	}
	if e.Agent != "" {
		by += " (" + e.Agent + ")"
	}
	return by
}

var actionText = map[string]string{
	"category_created": "created a category", "category_renamed": "renamed a category", "category_deleted": "deleted a category",
	"skill_created": "created", "skill_renamed": "renamed", "skill_updated": "changed the settings of", "skill_deleted": "deleted",
	"skill_undeleted": "brought back", "published": "published", "restored": "restored from a version",
	"file_put": "saved a file of", "file_deleted": "deleted a file of", "outline_imported": "imported a markdown file into",
}

// history lists the events of the tenant, newest first, 100 to a page (?limit=
// from 1 to 100 changes that). ?before=N shows the events below seq N, so a page
// stays the same while new events arrive. One more event than the page is read
// to know whether an older page exists. The service decides what a reader sees.
func (h *handler) history(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	c, err := h.capsOf(ctx, p)
	if err != nil {
		return err
	}
	q := r.URL.Query()
	skill := q.Get("skill")
	size := historyPage
	if n, err := strconv.Atoi(q.Get("limit")); err == nil && n > 0 {
		size = min(n, historyPage)
	}
	before, _ := strconv.ParseInt(q.Get("before"), 10, 64)
	out, older, err := h.events(ctx, p, c, skill, size, before)
	if err != nil {
		return err
	}
	data := base(p, c, "History", "history")
	data["Events"], data["Skill"] = out, skill
	if older {
		data["Older"] = histLink(skill, size, out[len(out)-1].Seq)
	}
	if before > 0 {
		data["Newest"] = histLink(skill, size, 0)
	}
	h.render(w, r, http.StatusOK, "history.html", data)
	return nil
}

// events reads one page of size events below seq before (0: the newest), and
// whether older ones exist. One more event than the page is read to know that.
func (h *handler) events(ctx context.Context, p skills.Principal, c caps, skill string, size int, before int64) ([]event, bool, error) {
	evs, err := h.o.Service.History(ctx, p, skills.HistoryFilter{Skill: skill, Before: max(before, 0), Limit: size + 1})
	if err != nil {
		return nil, false, err
	}
	older := len(evs) > size
	if older {
		evs = evs[:size]
	}
	live := map[string]bool{}
	list, err := h.visible(ctx, p, c, "")
	if err != nil {
		return nil, false, err
	}
	for _, s := range list {
		live[s.Name] = true
	}
	out := make([]event, 0, len(evs))
	for _, e := range evs {
		what, ok := actionText[e.Action]
		if !ok {
			what = e.Action
		}
		if over(e) {
			what = "published over the check"
		}
		out = append(out, event{Event: e, What: what, By: byOf(e), Detail: detailOf(e), Live: live[e.Skill]})
	}
	return out, older, nil
}

func histLink(skill string, size int, before int64) string {
	v := url.Values{}
	if skill != "" {
		v.Set("skill", skill)
	}
	if size != historyPage {
		v.Set("limit", strconv.Itoa(size))
	}
	if before > 0 {
		v.Set("before", strconv.FormatInt(before, 10))
	}
	if len(v) == 0 {
		return "/history"
	}
	return "/history?" + v.Encode()
}

// over reports whether a publish went past the check (an admin's override).
func over(e skills.Event) bool {
	var d struct {
		Override bool `json:"override"`
	}
	return e.Action == "published" && json.Unmarshal(e.Data, &d) == nil && d.Override
}
