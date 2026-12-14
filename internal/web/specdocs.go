package web

import (
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/szymonrychu/any-sdd/internal/sdd"
)

// docRow is one document of the spec page: a kind (and research topic) with
// its latest published version, if any.
type docRow struct {
	Kind  sdd.DocKind
	Topic string
	Meta  *sdd.DocMeta
}

// Query is the outline query of the row's tree.
func (d docRow) Query() string {
	if d.Topic == "" {
		return ""
	}
	return "?topic=" + url.QueryEscape(d.Topic)
}

// docRows lists plan, impl_plan and retro always, then every research topic
// and custom kind that has a published version or a card tree.
func docRows(v sdd.SpecView) []docRow {
	rows := []docRow{{Kind: sdd.DocPlan}, {Kind: sdd.DocImplPlan}, {Kind: sdd.DocRetro}}
	at := func(k sdd.CardKey) int {
		i := slices.IndexFunc(rows, func(d docRow) bool { return d.Kind == k.Kind && d.Topic == k.Topic })
		if i < 0 {
			rows = append(rows, docRow{Kind: k.Kind, Topic: k.Topic})
			i = len(rows) - 1
		}
		return i
	}
	for i := range v.Docs {
		rows[at(sdd.CardKey{Kind: v.Docs[i].Kind, Topic: v.Docs[i].Topic})].Meta = &v.Docs[i]
	}
	for _, k := range v.Trees {
		at(k)
	}
	fixed := rows[:3]
	rest := rows[3:]
	slices.SortStableFunc(rest, func(a, b docRow) int {
		// research first, then custom kinds by name, then topic
		ra, rb := a.Kind == sdd.DocResearch, b.Kind == sdd.DocResearch
		switch {
		case ra != rb && ra:
			return -1
		case ra != rb:
			return 1
		}
		return strings.Compare(string(a.Kind)+"\x00"+a.Topic, string(b.Kind)+"\x00"+b.Topic)
	})
	return append(fixed, rest...)
}

// newDocument opens the card editor of the kind (and topic) named in the
// spec page's "new document" form; the editor starts an empty tree.
func (h *handler) newDocument(_ sdd.Principal, w http.ResponseWriter, r *http.Request) error {
	k := sdd.DocKind(strings.TrimSpace(r.FormValue("kind")))
	topic := strings.TrimSpace(r.FormValue("topic"))
	if err := (sdd.CardKey{Kind: k, Topic: topic}).Validate(); err != nil {
		return err
	}
	q := ""
	if topic != "" {
		q = "?topic=" + url.QueryEscape(topic)
	}
	http.Redirect(w, r, specURL(r.PathValue("spec"))+"/outline/"+url.PathEscape(string(k))+q, http.StatusSeeOther)
	return nil
}
