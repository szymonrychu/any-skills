package web

import (
	"net/http"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// registerHome mounts the home page: who the caller is and what the caller may do.
func registerHome(page pageRegistrar) {
	page("GET /{$}", func(h *handler, p skills.Principal, w http.ResponseWriter, r *http.Request) error {
		roles, err := h.o.Service.Roles(r.Context(), p)
		if err != nil {
			return err
		}
		h.render(w, r, http.StatusOK, "home.html", map[string]any{"Title": "Home", "Subject": p.Subject, "Tenant": p.TenantID, "Roles": roles})
		return nil
	})
}
