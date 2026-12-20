package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/wire"
)

// call runs one service call for the authenticated principal and writes its
// result (status code) as JSON; a nil result writes 204. A skills.File is
// written as its raw bytes.
type call func(p skills.Principal, r *http.Request) (any, error)

// handle registers pattern with the JSON body limit.
func (s *Server) handle(pattern string, code int, c call) { s.handleLimit(pattern, code, MaxBody, c) }

// handleLimit registers pattern: authenticate, bound the body to limit, run c, write the result.
func (s *Server) handleLimit(pattern string, code int, limit int64, c call) {
	s.handleAs(s.o.Auth, pattern, code, limit, c)
}

func (s *Server) handleAs(auth Authenticator, pattern string, code int, limit int64, c call) {
	s.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		// A web page must not drive the API with the user's loopback or cookie
		// access: refuse cross-origin writes, whatever their body.
		if err := cop.Check(r); err != nil {
			s.fail(w, r, errCrossOrigin)
			return
		}
		p, err := auth(r)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		v, err := c(p, r)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		switch v := v.(type) {
		case nil:
			w.WriteHeader(http.StatusNoContent)
		case skills.File:
			h := w.Header()
			h.Set("Content-Type", "application/octet-stream")
			h.Set(wire.FilePathHeader, url.PathEscape(v.Path))
			h.Set(wire.FileSHAHeader, v.SHA256)
			h.Set(wire.FileSizeHeader, strconv.FormatInt(v.Size, 10))
			h.Set(wire.FileExecutableHeader, strconv.FormatBool(v.Executable))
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

	identify := s.o.Identify
	if identify == nil {
		identify = s.o.Auth
	}
	s.handleAs(identify, "GET "+v1+"/tenants", http.StatusOK, MaxBody, func(p skills.Principal, _ *http.Request) (any, error) {
		granted, def := []skills.TenantID{}, skills.TenantID("")
		switch {
		case s.o.Tenants != nil:
			granted, def = s.o.Tenants(p)
		case p.TenantID != "":
			granted = []skills.TenantID{p.TenantID}
		}
		return struct {
			Tenants []skills.TenantID `json:"tenants"`
			Default skills.TenantID   `json:"default"`
		}{granted, def}, nil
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
		if err := notNegative("rev", in.Rev); err != nil {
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
		f := skills.SkillFilter{Category: q.Get("category"), Drafts: drafts}
		if err := f.Validate(); err != nil {
			return nil, err
		}
		v, err := svc.Skills(r.Context(), p, f)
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
		if err := decodeNoCheck(r, &in); err != nil {
			return nil, err
		}
		if in.Name != "" && in.Name != r.PathValue("name") {
			return nil, badRequest("the name in the body must be the name in the path")
		}
		in.Name = r.PathValue("name")
		if err := in.Validate(); err != nil {
			return nil, err
		}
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
		if err := validFile(r.PathValue("path")); err != nil {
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
		if err := notNegative("draft_rev", in.DraftRev); err != nil {
			return nil, err
		}
		return orNil(svc.ImportOutline(r.Context(), p, r.PathValue("name"), in.FileName, in.Markdown, in.DraftRev))
	})
	created("POST", "/skills/{name}/publish", func(p skills.Principal, r *http.Request) (any, error) {
		var in skills.PublishInput
		if err := decodeOptional(r, &in); err != nil {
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
		if err := errors.Join(notNegative("version", in.Version), notNegative("draft_rev", in.DraftRev)); err != nil {
			return nil, badRequest("version and draft_rev cannot be negative")
		}
		return orNil(svc.Restore(r.Context(), p, r.PathValue("name"), in.Version, in.DraftRev))
	})

	// Draft files: the body is the raw bytes.
	s.handleLimit("GET "+v1+"/skills/{name}/draft/files/{path...}", http.StatusOK, MaxBody, func(p skills.Principal, r *http.Request) (any, error) {
		if err := validFile(r.PathValue("path")); err != nil {
			return nil, err
		}
		return orNil(svc.DraftFile(r.Context(), p, r.PathValue("name"), r.PathValue("path")))
	})
	s.handleLimit("PUT "+v1+"/skills/{name}/draft/files/{path...}", http.StatusOK, wire.MaxFileBody, func(p skills.Principal, r *http.Request) (any, error) {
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
		in := skills.FileInput{Path: r.PathValue("path"), Content: content, Executable: exec, DraftRev: rev}
		if err := in.Validate(); err != nil {
			return nil, err
		}
		return orNil(svc.PutFile(r.Context(), p, r.PathValue("name"), in))
	})
	ok("DELETE", "/skills/{name}/draft/files/{path...}", func(p skills.Principal, r *http.Request) (any, error) {
		rev, err := intQuery(r, "draft_rev")
		if err != nil {
			return nil, err
		}
		if err := validFile(r.PathValue("path")); err != nil {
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
		if err := decodeOptional(r, &in); err != nil {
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
		if in.Parent < 0 {
			return nil, badRequest("parent cannot be negative")
		}
		if err := skills.ValidateTree(in.Nodes); err != nil {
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
		if err := errors.Join(notNegative("rev", in.Rev), notNegative("offset", in.Offset)); err != nil {
			return nil, badRequest("rev and offset cannot be negative")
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
		if err := notNegative("rev", in.Rev); err != nil {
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
		if err := notNegative("rev", in.Rev); err != nil {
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
	get("/closure", func(p skills.Principal, r *http.Request) (any, error) {
		names := r.URL.Query()["skill"]
		if len(names) == 0 {
			return nil, badRequest("give at least one skill")
		}
		return orNil(svc.Closure(r.Context(), p, names))
	})
	get("/tools", func(p skills.Principal, r *http.Request) (any, error) {
		list, err := svc.ToolList(r.Context(), p, r.URL.Query().Get("server"))
		return nonNilOr(list, err), err
	})
	ok("PUT", "/tools/{server}", func(p skills.Principal, r *http.Request) (any, error) {
		var in struct {
			Tools []skills.ToolIn `json:"tools"`
		}
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return nil, svc.ToolSync(r.Context(), p, r.PathValue("server"), in.Tools)
	})
	ok("POST", "/tools/{server}/{name}/rename", func(p skills.Principal, r *http.Request) (any, error) {
		var in struct {
			To string `json:"to"`
		}
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return nil, svc.ToolRename(r.Context(), p, r.PathValue("server"), r.PathValue("name"), in.To)
	})
	// History: newest first; with after (and no before) oldest first, to poll forward without gaps.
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
		before, err := intQuery(r, "before")
		if err != nil {
			return nil, err
		}
		f.Before = int64(before)
		if err := f.Validate(); err != nil {
			return nil, err
		}
		v, err := svc.History(r.Context(), p, f)
		return nonNilOr(v, err), err
	})

	// Import from GitHub.
	ok("POST", "/repos/scan", func(p skills.Principal, r *http.Request) (any, error) {
		var in skills.RepoScanInput
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		scan, err := svc.RepoScan(r.Context(), p, in)
		if err != nil {
			return nil, err
		}
		scan.Skills, scan.Problems = nonNil(scan.Skills), nonNil(scan.Problems)
		for i := range scan.Skills {
			scan.Skills[i].Files, scan.Skills[i].Problems = nonNil(scan.Skills[i].Files), nonNil(scan.Skills[i].Problems)
		}
		return scan, nil
	})
	ok("POST", "/repos/import", func(p skills.Principal, r *http.Request) (any, error) {
		var in skills.RepoImportInput
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		res, err := svc.RepoImport(r.Context(), p, in)
		if err != nil {
			return nil, err
		}
		res.Results = nonNil(res.Results)
		for i := range res.Results {
			res.Results[i].Problems = nonNil(res.Results[i].Problems)
		}
		return res, nil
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

// fail maps err to a status and a JSON error body. The text of an answer is
// shown only when it is authored for the caller: the typed errors StaleError,
// MentionedError, UnknownSkillError, CheckError, SubjectError and Refusal
// (their own text, never that of a wrapper around them). Every other answer
// carries a fixed text, 400 included: errors from the store and drivers wrap ids and SQL text that must
// not reach clients, so the detail is only logged.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	s.failFor(w, r, err, s.o.Resource)
}

// failFor is fail with a 401 naming the metadata of res.
func (s *Server) failFor(w http.ResponseWriter, r *http.Request, err error, res *ProtectedResource) {
	var (
		tooBig  *http.MaxBytesError
		stale   *skills.StaleError
		ment    *skills.MentionedError
		unknown *skills.UnknownSkillError
		check   *skills.CheckError
		unpub   *skills.UnpublishedDependencyError
		subject *skills.SubjectError
		media   unsupportedMedia
		refusal *skills.Refusal
	)
	body := errorBody{}
	var code int
	switch {
	case errors.As(err, &tooBig):
		code, body.Error = http.StatusRequestEntityTooLarge, "request body too large"
	case errors.Is(err, skills.ErrUnauthenticated):
		code, body.Error = http.StatusUnauthorized, "unauthenticated"
	case errors.As(err, &media):
		code, body.Error = http.StatusUnsupportedMediaType, media.Error()
	case errors.As(err, &stale):
		code, body.Error, body.Kind, body.Detail = http.StatusConflict, stale.Error(), "stale", stale
	case errors.As(err, &ment):
		code, body.Error, body.Kind, body.Detail = http.StatusConflict, ment.Error(), "mentioned", ment
	case errors.As(err, &unknown):
		code, body.Error, body.Kind, body.Detail = http.StatusNotFound, unknown.Error(), "unknown_skill", unknown
	case errors.As(err, &check):
		code, body.Error, body.Kind, body.Detail = http.StatusBadRequest, check.Error(), "check", check
	case errors.As(err, &unpub):
		code, body.Error, body.Kind, body.Detail = http.StatusUnprocessableEntity, unpub.Error(), "unpublished", unpub
	case errors.As(err, &refusal) && refusal.Kind != nil:
		code, body.Error, body.Kind, body.Detail = refusalStatus(refusal.Kind), refusal.Text, "refused", refusal
	case errors.As(err, &subject) && (errors.Is(subject, skills.ErrNotFound) || errors.Is(subject, skills.ErrExists)):
		code, body.Error, body.Kind, body.Detail = http.StatusNotFound, subject.Error(), "subject", subject
		if errors.Is(subject, skills.ErrExists) {
			code = http.StatusConflict
		}
	case errors.Is(err, skills.ErrForbidden):
		code, body.Error = http.StatusForbidden, "forbidden"
	case errors.Is(err, skills.ErrNotFound):
		code, body.Error = http.StatusNotFound, "not found"
	case errors.Is(err, skills.ErrExists):
		code, body.Error, body.Kind = http.StatusConflict, "already exists", "exists"
	case errors.Is(err, skills.ErrConflict):
		code, body.Error = http.StatusConflict, "conflict"
	case errors.Is(err, skills.ErrInvalid):
		code, body.Error = http.StatusBadRequest, "invalid input"
	case errors.Is(err, skills.ErrNotImplemented):
		code, body.Error = http.StatusNotImplemented, "not implemented"
	default:
		code, body.Error = http.StatusInternalServerError, "internal error"
	}
	switch code {
	case http.StatusUnauthorized:
		if res != nil {
			w.Header().Set("WWW-Authenticate", res.ChallengeFor(r))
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

// refusalStatus is the HTTP status of a Refusal's kind.
func refusalStatus(kind error) int {
	switch {
	case errors.Is(kind, skills.ErrForbidden):
		return http.StatusForbidden
	case errors.Is(kind, skills.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(kind, skills.ErrExists), errors.Is(kind, skills.ErrConflict):
		return http.StatusConflict
	case errors.Is(kind, skills.ErrUnavailable):
		return http.StatusBadGateway
	}
	return http.StatusBadRequest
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
