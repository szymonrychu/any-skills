package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// MaxFileBody bounds one file body (C13).
const MaxFileBody = 16 << 20

// File metadata travels in these headers; the body is the raw bytes.
const (
	FilePathHeader       = "X-Any-Skills-File-Path"
	FileSHAHeader        = "X-Any-Skills-File-Sha256"
	FileSizeHeader       = "X-Any-Skills-File-Size"
	FileExecutableHeader = "X-Any-Skills-File-Executable"
)

// call runs one service call for the authenticated principal and writes its
// result (status code) as JSON; a nil result writes 204. A skills.File is
// written as its raw bytes.
type call func(p skills.Principal, r *http.Request) (any, error)

// handle registers pattern with the JSON body limit.
func (s *Server) handle(pattern string, code int, c call) { s.handleLimit(pattern, code, MaxBody, c) }

// handleLimit registers pattern: authenticate, bound the body to limit, run c, write the result.
func (s *Server) handleLimit(pattern string, code int, limit int64, c call) {
	s.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		p, err := s.o.Auth(r)
		if err != nil {
			s.fail(w, err)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		v, err := c(p, r)
		if err != nil {
			s.fail(w, err)
			return
		}
		switch v := v.(type) {
		case nil:
			w.WriteHeader(http.StatusNoContent)
		case skills.File:
			h := w.Header()
			h.Set("Content-Type", "application/octet-stream")
			h.Set(FilePathHeader, url.PathEscape(v.Path))
			h.Set(FileSHAHeader, v.SHA256)
			h.Set(FileSizeHeader, strconv.FormatInt(v.Size, 10))
			h.Set(FileExecutableHeader, strconv.FormatBool(v.Executable))
			w.WriteHeader(code)
			_, _ = w.Write(v.Content)
		default:
			writeJSON(w, code, v)
		}
	})
}

func (s *Server) routes() {
	svc := s.o.Service
	const v1 = "/api/v1"
	get := func(pattern string, c call) { s.handle("GET "+v1+pattern, http.StatusOK, c) }
	ok := func(method, pattern string, c call) { s.handle(method+" "+v1+pattern, http.StatusOK, c) }
	created := func(method, pattern string, c call) { s.handle(method+" "+v1+pattern, http.StatusCreated, c) }

	get("/whoami", func(p skills.Principal, r *http.Request) (any, error) {
		roles, err := svc.Roles(r.Context(), p)
		if err != nil {
			return nil, err
		}
		return skills.Whoami{Principal: p, Roles: nonNil(roles)}, nil
	})

	// Categories.
	get("/categories", func(p skills.Principal, r *http.Request) (any, error) {
		v, err := svc.Categories(r.Context(), p)
		return nonNilOr(v, err), err
	})
	created("POST", "/categories", func(p skills.Principal, r *http.Request) (any, error) {
		var in struct {
			Name string `json:"name"`
		}
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return orNil(svc.CreateCategory(r.Context(), p, in.Name))
	})
	ok("PATCH", "/categories/{name}", func(p skills.Principal, r *http.Request) (any, error) {
		var in struct {
			Name string `json:"name"`
			Rev  int    `json:"rev"`
		}
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return orNil(svc.UpdateCategory(r.Context(), p, r.PathValue("name"), in.Name, in.Rev))
	})
	ok("DELETE", "/categories/{name}", func(p skills.Principal, r *http.Request) (any, error) {
		rev, err := intQuery(r, "rev")
		if err != nil {
			return nil, err
		}
		return nil, svc.DeleteCategory(r.Context(), p, r.PathValue("name"), rev)
	})

	// Skills.
	get("/skills", func(p skills.Principal, r *http.Request) (any, error) {
		q := r.URL.Query()
		if q.Has("q") {
			limit, err := intQuery(r, "limit")
			if err != nil {
				return nil, err
			}
			v, err := svc.SearchSkills(r.Context(), p, q.Get("q"), limit)
			return nonNilOr(v, err), err
		}
		drafts, err := boolQuery(r, "drafts")
		if err != nil {
			return nil, err
		}
		v, err := svc.Skills(r.Context(), p, skills.SkillFilter{Category: q.Get("category"), Drafts: drafts})
		return nonNilOr(v, err), err
	})
	created("POST", "/skills", func(p skills.Principal, r *http.Request) (any, error) {
		var in skills.SkillInput
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return orNil(svc.CreateSkill(r.Context(), p, in))
	})
	get("/skills/{name}", func(p skills.Principal, r *http.Request) (any, error) {
		version, err := intQuery(r, "version")
		if err != nil {
			return nil, err
		}
		return orNil(svc.GetSkill(r.Context(), p, r.PathValue("name"), version))
	})
	ok("PUT", "/skills/{name}", func(p skills.Principal, r *http.Request) (any, error) {
		var in skills.PutInput
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		if in.Name != "" && in.Name != r.PathValue("name") {
			return nil, badRequest{"the name in the body must be the name in the path"}
		}
		in.Name = r.PathValue("name")
		return orNil(svc.PutSkill(r.Context(), p, in))
	})
	ok("PATCH", "/skills/{name}", func(p skills.Principal, r *http.Request) (any, error) {
		var in skills.SkillPatch
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return orNil(svc.UpdateSkill(r.Context(), p, r.PathValue("name"), in))
	})
	ok("DELETE", "/skills/{name}", func(p skills.Principal, r *http.Request) (any, error) {
		rev, err := intQuery(r, "rev")
		if err != nil {
			return nil, err
		}
		return nil, svc.DeleteSkill(r.Context(), p, r.PathValue("name"), rev)
	})
	get("/skills/{name}/versions", func(p skills.Principal, r *http.Request) (any, error) {
		v, err := svc.Versions(r.Context(), p, r.PathValue("name"))
		return nonNilOr(v, err), err
	})
	s.handleLimit("GET "+v1+"/skills/{name}/files/{path...}", http.StatusOK, MaxBody, func(p skills.Principal, r *http.Request) (any, error) {
		version, err := intQuery(r, "version")
		if err != nil {
			return nil, err
		}
		return orNil(svc.GetFile(r.Context(), p, r.PathValue("name"), r.PathValue("path"), version))
	})
	get("/skills/{name}/draft", func(p skills.Principal, r *http.Request) (any, error) {
		return orNil(svc.GetDraft(r.Context(), p, r.PathValue("name")))
	})
	get("/skills/{name}/draft/changes", func(p skills.Principal, r *http.Request) (any, error) {
		return orNil(svc.Changes(r.Context(), p, r.PathValue("name")))
	})
	ok("PUT", "/skills/{name}/draft/outline", func(p skills.Principal, r *http.Request) (any, error) {
		var in struct {
			FileName string `json:"file_name"`
			Markdown string `json:"markdown"`
			DraftRev int    `json:"draft_rev"`
		}
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return orNil(svc.ImportOutline(r.Context(), p, r.PathValue("name"), in.FileName, in.Markdown, in.DraftRev))
	})
	created("POST", "/skills/{name}/publish", func(p skills.Principal, r *http.Request) (any, error) {
		var in skills.PublishInput
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return orNil(svc.Publish(r.Context(), p, r.PathValue("name"), in))
	})
	ok("POST", "/skills/{name}/restore", func(p skills.Principal, r *http.Request) (any, error) {
		var in struct {
			Version  int `json:"version"`
			DraftRev int `json:"draft_rev"`
		}
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return orNil(svc.Restore(r.Context(), p, r.PathValue("name"), in.Version, in.DraftRev))
	})

	// Draft files: the body is the raw bytes.
	s.handleLimit("GET "+v1+"/skills/{name}/draft/files/{path...}", http.StatusOK, MaxBody, func(p skills.Principal, r *http.Request) (any, error) {
		return orNil(svc.DraftFile(r.Context(), p, r.PathValue("name"), r.PathValue("path")))
	})
	s.handleLimit("PUT "+v1+"/skills/{name}/draft/files/{path...}", http.StatusOK, MaxFileBody, func(p skills.Principal, r *http.Request) (any, error) {
		rev, err := intQuery(r, "draft_rev")
		if err != nil {
			return nil, err
		}
		exec, err := boolQuery(r, "executable")
		if err != nil {
			return nil, err
		}
		content, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		return orNil(svc.PutFile(r.Context(), p, r.PathValue("name"),
			skills.FileInput{Path: r.PathValue("path"), Content: content, Executable: exec, DraftRev: rev}))
	})
	ok("DELETE", "/skills/{name}/draft/files/{path...}", func(p skills.Principal, r *http.Request) (any, error) {
		rev, err := intQuery(r, "draft_rev")
		if err != nil {
			return nil, err
		}
		return orNil(svc.DeleteFile(r.Context(), p, r.PathValue("name"), r.PathValue("path"), rev))
	})

	// Deleted skills (admin).
	get("/deleted", func(p skills.Principal, r *http.Request) (any, error) {
		v, err := svc.DeletedSkills(r.Context(), p)
		return nonNilOr(v, err), err
	})
	ok("POST", "/deleted/{id}/restore", func(p skills.Principal, r *http.Request) (any, error) {
		id, err := idPath(r, "id")
		if err != nil {
			return nil, err
		}
		var in skills.UndeleteInput
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return orNil(svc.UndeleteSkill(r.Context(), p, skills.SkillID(id), in))
	})

	// Cards.
	created("POST", "/skills/{name}/cards", func(p skills.Principal, r *http.Request) (any, error) {
		var in skills.CardInput
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return orNil(svc.AddCard(r.Context(), p, r.PathValue("name"), in))
	})
	created("POST", "/skills/{name}/cards/tree", func(p skills.Principal, r *http.Request) (any, error) {
		var in struct {
			Parent skills.CardID     `json:"parent"`
			Nodes  []skills.CardNode `json:"nodes"`
		}
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		v, err := svc.AddCardTree(r.Context(), p, r.PathValue("name"), in.Parent, in.Nodes)
		return nonNilOr(v, err), err
	})
	get("/cards/{id}", func(p skills.Principal, r *http.Request) (any, error) {
		id, err := idPath(r, "id")
		if err != nil {
			return nil, err
		}
		c, name, err := svc.GetCard(r.Context(), p, skills.CardID(id))
		if err != nil {
			return nil, err
		}
		return cardAnswer{Card: c, Skill: name}, nil
	})
	ok("PATCH", "/cards/{id}", func(p skills.Principal, r *http.Request) (any, error) {
		id, err := idPath(r, "id")
		if err != nil {
			return nil, err
		}
		var in skills.CardPatch
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return orNil(svc.UpdateCard(r.Context(), p, skills.CardID(id), in))
	})
	ok("DELETE", "/cards/{id}", func(p skills.Principal, r *http.Request) (any, error) {
		id, err := idPath(r, "id")
		if err != nil {
			return nil, err
		}
		rev, err := intQuery(r, "rev")
		if err != nil {
			return nil, err
		}
		return nil, svc.DeleteCard(r.Context(), p, skills.CardID(id), rev)
	})
	ok("POST", "/cards/{id}/move", func(p skills.Principal, r *http.Request) (any, error) {
		id, err := idPath(r, "id")
		if err != nil {
			return nil, err
		}
		var in skills.CardMove
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return orNil(svc.MoveCard(r.Context(), p, skills.CardID(id), in))
	})
	ok("POST", "/cards/{id}/split", func(p skills.Principal, r *http.Request) (any, error) {
		id, err := idPath(r, "id")
		if err != nil {
			return nil, err
		}
		var in struct {
			Rev    int    `json:"rev"`
			Offset int    `json:"offset"`
			Title  string `json:"title"`
		}
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		v, err := svc.SplitCard(r.Context(), p, skills.CardID(id), in.Rev, in.Offset, in.Title)
		return nonNilOr(v, err), err
	})
	ok("POST", "/cards/{id}/join", func(p skills.Principal, r *http.Request) (any, error) {
		id, err := idPath(r, "id")
		if err != nil {
			return nil, err
		}
		var in struct {
			Rev int `json:"rev"`
		}
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return orNil(svc.JoinCard(r.Context(), p, skills.CardID(id), in.Rev))
	})
	ok("POST", "/cards/{id}/explode", func(p skills.Principal, r *http.Request) (any, error) {
		id, err := idPath(r, "id")
		if err != nil {
			return nil, err
		}
		var in struct {
			Rev int `json:"rev"`
		}
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		v, err := svc.ExplodeCard(r.Context(), p, skills.CardID(id), in.Rev)
		return nonNilOr(v, err), err
	})

	// Graph and history.
	get("/graph", func(p skills.Principal, r *http.Request) (any, error) {
		drafts, err := boolQuery(r, "drafts")
		if err != nil {
			return nil, err
		}
		return orNil(svc.Graph(r.Context(), p, drafts))
	})
	get("/history", func(p skills.Principal, r *http.Request) (any, error) {
		f := skills.HistoryFilter{Skill: r.URL.Query().Get("skill")}
		var err error
		if f.Limit, err = intQuery(r, "limit"); err != nil {
			return nil, err
		}
		after, err := intQuery(r, "after")
		if err != nil {
			return nil, err
		}
		f.After = int64(after)
		v, err := svc.History(r.Context(), p, f)
		return nonNilOr(v, err), err
	})

	// Import from GitHub.
	ok("POST", "/repos/scan", func(p skills.Principal, r *http.Request) (any, error) {
		var in skills.RepoScanInput
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return orNil(svc.RepoScan(r.Context(), p, in))
	})
	ok("POST", "/repos/import", func(p skills.Principal, r *http.Request) (any, error) {
		var in skills.RepoImportInput
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return orNil(svc.RepoImport(r.Context(), p, in))
	})
}

// cardAnswer is the body of GET /cards/{id}.
type cardAnswer struct {
	Card  skills.Card `json:"card"`
	Skill string      `json:"skill"`
}

// orNil is the result of a call as a call result: the value, or nothing on error.
func orNil[T any](v T, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return v, nil
}

// nonNilOr is a list result that encodes as [] rather than null.
func nonNilOr[T any](v []T, err error) any {
	if err != nil {
		return nil
	}
	return nonNil(v)
}

// errorBody is the JSON of every failure (C13). Kind is stale, mentioned,
// unknown_skill, check, exists or empty; Detail carries the typed error.
type errorBody struct {
	Error  string `json:"error"`
	Kind   string `json:"kind"`
	Detail any    `json:"detail,omitempty"`
}

// fail maps err to a status and a JSON error body. The 4xx bodies carry the
// text of the error (skills messages are authored by the engine, C7); a 5xx
// carries a fixed message: store errors wrap ids and SQL text that must not
// reach clients, so the detail is only logged.
func (s *Server) fail(w http.ResponseWriter, err error) { s.failFor(w, err, s.o.Resource) }

// failFor is fail with a 401 naming the metadata of res.
func (s *Server) failFor(w http.ResponseWriter, err error, res *ProtectedResource) {
	var (
		tooBig  *http.MaxBytesError
		stale   *skills.StaleError
		ment    *skills.MentionedError
		unknown *skills.UnknownSkillError
		check   *skills.CheckError
	)
	body := errorBody{Error: err.Error()}
	var code int
	switch {
	case errors.As(err, &tooBig):
		code, body.Error = http.StatusRequestEntityTooLarge, "request body too large"
	case errors.Is(err, skills.ErrUnauthenticated):
		code, body.Error = http.StatusUnauthorized, "unauthenticated"
	case errors.Is(err, skills.ErrForbidden):
		code = http.StatusForbidden
	case errors.As(err, &unknown):
		code, body.Kind, body.Detail = http.StatusNotFound, "unknown_skill", unknown
	case errors.Is(err, skills.ErrNotFound):
		code = http.StatusNotFound
	case errors.Is(err, skills.ErrExists):
		code, body.Kind = http.StatusConflict, "exists"
	case errors.As(err, &stale):
		code, body.Kind, body.Detail = http.StatusConflict, "stale", stale
	case errors.As(err, &ment):
		code, body.Kind, body.Detail = http.StatusConflict, "mentioned", ment
	case errors.Is(err, skills.ErrConflict):
		code = http.StatusConflict
	case errors.As(err, &check):
		code, body.Kind, body.Detail = http.StatusBadRequest, "check", check
	case errors.Is(err, skills.ErrInvalid):
		code = http.StatusBadRequest
	case errors.Is(err, skills.ErrNotImplemented):
		code, body.Error = http.StatusNotImplemented, "not implemented"
	default:
		code, body.Error = http.StatusInternalServerError, "internal error"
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
	writeJSON(w, code, body)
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
