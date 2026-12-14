package web

import (
	"net/http"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// NewWithPostPage is New plus POST /_test/post, a page that exists only to
// exercise the CSRF guard.
func NewWithPostPage(o Options) http.Handler {
	return build(o, registerSpecs, func(page pageRegistrar) {
		page("POST /_test/post", func(_ *handler, _ skills.Principal, w http.ResponseWriter, _ *http.Request) error {
			_, _ = w.Write([]byte("posted"))
			return nil
		})
	})
}

// Back exposes back for tests.
var Back = back
