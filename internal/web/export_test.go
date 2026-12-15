package web

import (
	"net/http"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// NewWithPostPage is New plus POST /_test/post, a page that exists only to
// exercise the CSRF guard and the resend after a session ends.
func NewWithPostPage(o Options) http.Handler {
	return build(o, registerHome, func(page pageRegistrar) {
		page("POST /_test/post", func(_ *handler, _ skills.Principal, w http.ResponseWriter, _ *http.Request) error {
			_, _ = w.Write([]byte("posted"))
			return nil
		})
		// POST /_test/seen answers what the handler sees of the resend field.
		page("POST /_test/seen", func(_ *handler, _ skills.Principal, w http.ResponseWriter, r *http.Request) error {
			_, _ = w.Write([]byte("seen:" + r.PostFormValue("_resend") + r.FormValue("_resend") + r.Header.Get("X")))
			return nil
		})
		// POST /_test/echo answers the exact bytes of the form field body_json.
		page("POST /_test/echo", func(_ *handler, _ skills.Principal, w http.ResponseWriter, r *http.Request) error {
			_, _ = w.Write([]byte(r.PostFormValue("body_json")))
			return nil
		})
	})
}

// PostRoutes lists the POST patterns New registers.
func PostRoutes(o Options) []string {
	_, posts := assemble(o, areas...)
	return posts
}
