package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// call runs one service call for the authenticated principal and writes its
// result (status code) as JSON; a nil result writes 204.
type call func(p skills.Principal, r *http.Request) (any, error)

// handle registers pattern: authenticate, bound the body, run c, write the result.
func (s *Server) handle(pattern string, code int, c call) {
	s.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		p, err := s.o.Auth(r)
		if err != nil {
			s.fail(w, err)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, MaxBody)
		v, err := c(p, r)
		if err != nil {
			s.fail(w, err)
			return
		}
		if v == nil {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		writeJSON(w, code, v)
	})
}

func (s *Server) routes() {
	svc := s.o.Service
	s.handle("GET /api/v1/whoami", http.StatusOK, func(p skills.Principal, r *http.Request) (any, error) {
		roles, err := svc.Roles(r.Context(), p)
		if err != nil {
			return nil, err
		}
		return skills.Whoami{Principal: p, Roles: nonNil(roles)}, nil
	})
}

// fail maps err to a status and a JSON error body. Only 400s carry the error
// text (skills messages are authored by the engine); other
// statuses carry a fixed message: store errors wrap ids and SQL text that must
// not reach clients, so the detail is only logged. The 409 bodies stay
// distinct, the remote client tells them apart.
func (s *Server) fail(w http.ResponseWriter, err error) { s.failFor(w, err, s.o.Resource) }

// failFor is fail with a 401 naming the metadata of res.
func (s *Server) failFor(w http.ResponseWriter, err error, res *ProtectedResource) {
	var tooBig *http.MaxBytesError
	var code int
	var msg string
	switch {
	case errors.Is(err, skills.ErrUnauthenticated):
		code, msg = http.StatusUnauthorized, "unauthenticated"
	case errors.Is(err, skills.ErrForbidden):
		code, msg = http.StatusForbidden, "forbidden"
	case errors.Is(err, skills.ErrNotFound):
		code, msg = http.StatusNotFound, "not found"
	case errors.Is(err, skills.ErrExists):
		code, msg = http.StatusConflict, "already exists"
	case errors.Is(err, skills.ErrConflict):
		code, msg = http.StatusConflict, "conflict"
	case errors.Is(err, skills.ErrInvalid):
		code, msg = http.StatusBadRequest, err.Error()
	case errors.Is(err, skills.ErrNotImplemented):
		code, msg = http.StatusNotImplemented, "not implemented"
	case errors.As(err, &tooBig):
		code, msg = http.StatusRequestEntityTooLarge, "request body too large"
	default:
		code, msg = http.StatusInternalServerError, "internal error"
	}
	switch code {
	case http.StatusUnauthorized:
		if res != nil {
			w.Header().Set("WWW-Authenticate", res.Challenge())
		}
		// Routine (every expired token) and the error text may carry token
		// or claim values: Debug, and only the fixed reason category.
		reason := "unauthenticated"
		var ue *skills.Unauthenticated
		if errors.As(err, &ue) {
			reason = ue.Reason
		}
		s.o.Log.Debug("request unauthenticated", "reason", reason)
	case http.StatusInternalServerError:
		s.o.Log.Error("request failed", "error", err)
	default:
		s.o.Log.Info("request rejected", "status", code, "error", err)
	}
	writeJSON(w, code, map[string]string{"error": msg})
}

// nonNil turns a nil slice into an empty one so it encodes as [] not null.
func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
