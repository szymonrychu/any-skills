package api

import (
	"fmt"
	"net/http"
	"net/url"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// TenantMCPPath is MCPPath for one tenant, for clients that cannot send
// skills.TenantHeader (claude.ai connectors).
const TenantMCPPath = "/t/{tenant}" + MCPPath

// tenantResource is the RFC 9728 metadata of the TenantMCPPath endpoint r is
// about, nil without token authentication.
func (s *Server) tenantResource(r *http.Request) *ProtectedResource {
	if s.o.Resource == nil {
		return nil
	}
	return s.o.Resource.ForPath("/t/" + url.PathEscape(r.PathValue("tenant")) + MCPPath)
}

// mountTenantMCP serves MCP at TenantMCPPath: the tenant of the path is set as
// skills.TenantHeader, so Auth applies the same grant check as on MCPPath. A
// header naming another tenant is forbidden.
func (s *Server) mountTenantMCP() {
	if s.o.Resource != nil {
		s.mux.HandleFunc("GET "+metadataPath+TenantMCPPath, func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, s.tenantResource(r))
		})
	}
	s.mux.HandleFunc(TenantMCPPath, func(w http.ResponseWriter, r *http.Request) {
		tenant, res := r.PathValue("tenant"), s.tenantResource(r)
		for _, h := range r.Header.Values(skills.TenantHeader) {
			if h != "" && h != tenant {
				s.failFor(w, r, fmt.Errorf("%w: %s names another tenant than the path", skills.ErrForbidden, skills.TenantHeader), res)
				return
			}
		}
		r = r.Clone(r.Context())
		r.Header.Set(skills.TenantHeader, tenant)
		s.authenticated(s.o.MCP, res).ServeHTTP(w, r)
	})
}
