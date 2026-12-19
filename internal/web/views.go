package web

import (
	"log/slog"
	"net/http"

	"github.com/szymonrychu/any-skills/internal/skills"
)

type viewFunc func(*handler, skills.Principal, http.ResponseWriter, *http.Request) error

// NewViews builds the handler of the views listener: JSON data of the pages for
// the agents UI. It authenticates with o.Auth like every page, before routing,
// and reports every error through fail, which the API passes as its own error writer.
func NewViews(o Options, fail func(http.ResponseWriter, *http.Request, error)) http.Handler {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	h := &handler{o: o}
	mux := http.NewServeMux()
	view := func(pattern string, f viewFunc) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			p, err := o.Auth(r)
			if err == nil {
				err = f(h, p, w, r)
			}
			if err != nil {
				fail(w, r, err)
			}
		})
	}
	view("/", func(*handler, skills.Principal, http.ResponseWriter, *http.Request) error {
		return skills.NotFound("view")
	})
	return mux
}
