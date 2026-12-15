package web

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"

	"github.com/szymonrychu/any-skills/internal/skills"
)

const (
	historyPage  = 100
	historyChunk = 500
	historyWalk  = 200 // chunks read to reach the newest events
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
	"skill_undeleted": "brought back", "skill_published": "published", "skill_restored": "restored",
}

// history lists the events of the tenant, newest first, 100 to a page; ?page=N
// goes N pages back. The service lists oldest first, so the page is cut from the
// end of the whole list, read in chunks (a tenant with more than 100,000 events
// sees them cut at that, oldest first).
func (h *handler) history(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	c, err := h.capsOf(ctx, p)
	if err != nil {
		return err
	}
	q := r.URL.Query()
	skill := q.Get("skill")
	pageNo := 0
	if n, err := strconv.Atoi(q.Get("page")); err == nil && n > 0 {
		pageNo = min(n, historyWalk)
	}
	keep := (pageNo+1)*historyPage + 1 // one more than shown, to know whether older events exist
	var evs []skills.Event
	var cursor int64
	for range historyWalk {
		chunk, err := h.o.Service.History(ctx, p, skills.HistoryFilter{Skill: skill, After: cursor, Limit: historyChunk})
		if err != nil {
			return err
		}
		evs = append(evs, chunk...)
		if len(evs) > keep {
			evs = evs[len(evs)-keep:]
		}
		if len(chunk) < historyChunk {
			break
		}
		cursor = chunk[len(chunk)-1].Seq
	}
	older := len(evs) == keep
	if older {
		evs = evs[1:]
	}
	evs = evs[:max(0, len(evs)-pageNo*historyPage)]
	live := map[string]bool{}
	list, err := h.visible(ctx, p, c, "")
	if err != nil {
		return err
	}
	for _, s := range list {
		live[s.Name] = true
	}
	out := make([]event, 0, len(evs))
	for i := len(evs) - 1; i >= 0; i-- {
		e := evs[i]
		// A reader sees the events of published skills and of categories only.
		if !c.Write && e.Skill != "" && !live[e.Skill] {
			continue
		}
		what, ok := actionText[e.Action]
		if !ok {
			what = e.Action
		}
		out = append(out, event{Event: e, What: what, By: byOf(e), Detail: detailOf(e), Live: live[e.Skill]})
	}
	data := base(p, c, "History", "history")
	data["Events"], data["Skill"] = out, skill
	if older {
		data["Older"] = histLink(skill, pageNo+1)
	}
	if pageNo > 0 {
		data["Newer"] = histLink(skill, pageNo-1)
	}
	h.render(w, r, http.StatusOK, "history.html", data)
	return nil
}

func histLink(skill string, page int) string {
	v := url.Values{}
	if skill != "" {
		v.Set("skill", skill)
	}
	if page > 0 {
		v.Set("page", strconv.Itoa(page))
	}
	if len(v) == 0 {
		return "/history"
	}
	return "/history?" + v.Encode()
}
