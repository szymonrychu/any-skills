package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// call runs one service call for the authenticated principal and writes its
// result (status code) as JSON; a nil result writes 204.
type call func(p skills.Principal, r *http.Request) (any, error)

func (s *Server) routes() {
	h := func(pattern string, code int, c call) {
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
	svc := s.o.Service
	h("GET /api/v1/whoami", 200, func(p skills.Principal, r *http.Request) (any, error) {
		return svc.Whoami(r.Context(), p)
	})
	h("GET /api/v1/specs", 200, func(p skills.Principal, r *http.Request) (any, error) {
		q := r.URL.Query()
		v, err := svc.ListSpecs(r.Context(), p, skills.SpecFilter{Status: skills.SpecStatus(q.Get("status")), Label: q.Get("label"), ExternalRef: q.Get("external_ref")})
		return nonNil(v), err
	})
	h("POST /api/v1/specs", 201, func(p skills.Principal, r *http.Request) (any, error) {
		var in skills.SpecInput
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return svc.CreateSpec(r.Context(), p, in)
	})
	h("GET /api/v1/specs/{spec}", 200, func(p skills.Principal, r *http.Request) (any, error) {
		return svc.GetSpec(r.Context(), p, r.PathValue("spec"))
	})
	h("PATCH /api/v1/specs/{spec}", 200, func(p skills.Principal, r *http.Request) (any, error) {
		var in skills.SpecPatch
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return svc.UpdateSpec(r.Context(), p, r.PathValue("spec"), in)
	})
	h("GET /api/v1/specs/{spec}/docs/{kind}", 200, func(p skills.Principal, r *http.Request) (any, error) {
		v, err := intParam(r, "version")
		if err != nil {
			return nil, err
		}
		return svc.GetDoc(r.Context(), p, r.PathValue("spec"), skills.DocKind(r.PathValue("kind")), v)
	})
	h("GET /api/v1/specs/{spec}/docs/{kind}/versions", 200, func(p skills.Principal, r *http.Request) (any, error) {
		v, err := svc.ListDocs(r.Context(), p, r.PathValue("spec"), skills.DocKind(r.PathValue("kind")))
		return nonNil(v), err
	})
	h("POST /api/v1/specs/{spec}/docs/{kind}", 201, func(p skills.Principal, r *http.Request) (any, error) {
		var in skills.DocInput
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		in.Kind = skills.DocKind(r.PathValue("kind"))
		return svc.PutDoc(r.Context(), p, r.PathValue("spec"), in)
	})
	h("GET /api/v1/specs/{spec}/approvals", 200, func(p skills.Principal, r *http.Request) (any, error) {
		v, err := svc.ListApprovals(r.Context(), p, r.PathValue("spec"))
		return nonNil(v), err
	})
	h("POST /api/v1/specs/{spec}/approvals", 201, func(p skills.Principal, r *http.Request) (any, error) {
		var in skills.ApprovalInput
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return svc.Approve(r.Context(), p, r.PathValue("spec"), in)
	})
	h("GET /api/v1/specs/{spec}/graph", 200, func(p skills.Principal, r *http.Request) (any, error) {
		return svc.Graph(r.Context(), p, r.PathValue("spec"))
	})
	h("POST /api/v1/specs/{spec}/cards", 201, func(p skills.Principal, r *http.Request) (any, error) {
		var in skills.CardInput
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return svc.AddCard(r.Context(), p, r.PathValue("spec"), in)
	})
	h("POST /api/v1/specs/{spec}/cards/tree", 201, func(p skills.Principal, r *http.Request) (any, error) {
		var in struct {
			skills.CardKey
			Parent   int            `json:"parent"`
			Position int            `json:"position"`
			Nodes    []skills.CardNode `json:"nodes"`
		}
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		v, err := svc.AddCardTree(r.Context(), p, r.PathValue("spec"), in.CardKey, in.Parent, in.Position, in.Nodes)
		return nonNil(v), err
	})
	h("PATCH /api/v1/specs/{spec}/cards/{id}", 200, func(p skills.Principal, r *http.Request) (any, error) {
		id, err := cardID(r)
		if err != nil {
			return nil, err
		}
		var in skills.CardPatch
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return svc.UpdateCard(r.Context(), p, r.PathValue("spec"), id, in)
	})
	h("POST /api/v1/specs/{spec}/cards/{id}/move", 200, func(p skills.Principal, r *http.Request) (any, error) {
		id, err := cardID(r)
		if err != nil {
			return nil, err
		}
		var in struct {
			Parent   int `json:"parent"`
			Position int `json:"position"`
		}
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return svc.MoveCard(r.Context(), p, r.PathValue("spec"), id, in.Parent, in.Position)
	})
	h("DELETE /api/v1/specs/{spec}/cards/{id}", 0, func(p skills.Principal, r *http.Request) (any, error) {
		id, err := cardID(r)
		if err != nil {
			return nil, err
		}
		return nil, svc.DeleteCard(r.Context(), p, r.PathValue("spec"), id)
	})
	h("POST /api/v1/specs/{spec}/cards/{id}/split", 200, func(p skills.Principal, r *http.Request) (any, error) {
		id, err := cardID(r)
		if err != nil {
			return nil, err
		}
		var in struct {
			At    int    `json:"at"`
			Title string `json:"title"`
		}
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return svc.SplitCard(r.Context(), p, r.PathValue("spec"), id, in.At, in.Title)
	})
	h("POST /api/v1/specs/{spec}/cards/{id}/join", 200, func(p skills.Principal, r *http.Request) (any, error) {
		id, err := cardID(r)
		if err != nil {
			return nil, err
		}
		return svc.JoinCard(r.Context(), p, r.PathValue("spec"), id)
	})
	h("POST /api/v1/specs/{spec}/cards/{id}/explode", 200, func(p skills.Principal, r *http.Request) (any, error) {
		id, err := cardID(r)
		if err != nil {
			return nil, err
		}
		var in struct {
			SplitLevel int `json:"split_level"`
		}
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		v, err := svc.ExplodeCard(r.Context(), p, r.PathValue("spec"), id, in.SplitLevel)
		return nonNil(v), err
	})
	h("GET /api/v1/specs/{spec}/outline/{kind}", 200, func(p skills.Principal, r *http.Request) (any, error) {
		v, err := svc.Outline(r.Context(), p, r.PathValue("spec"), skills.CardKey{Kind: skills.DocKind(r.PathValue("kind")), Topic: r.URL.Query().Get("topic")})
		return nonNil(v), err
	})
	h("POST /api/v1/specs/{spec}/outline/{kind}/import", 201, func(p skills.Principal, r *http.Request) (any, error) {
		var in skills.OutlineImport
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		in.Kind = skills.DocKind(r.PathValue("kind"))
		v, err := svc.ImportOutline(r.Context(), p, r.PathValue("spec"), in)
		return nonNil(v), err
	})
	h("POST /api/v1/specs/{spec}/outline/{kind}/publish", 201, func(p skills.Principal, r *http.Request) (any, error) {
		var in struct {
			Topic    string        `json:"topic"`
			ImplPlan *skills.ImplPlan `json:"impl_plan"`
			Note     string        `json:"note"`
		}
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return svc.PublishOutline(r.Context(), p, r.PathValue("spec"), skills.CardKey{Kind: skills.DocKind(r.PathValue("kind")), Topic: in.Topic}, in.ImplPlan, in.Note)
	})
	h("GET /api/v1/tasks", 200, func(p skills.Principal, r *http.Request) (any, error) {
		q := r.URL.Query()
		f := skills.TaskFilter{Spec: q.Get("spec"), Status: skills.TaskStatus(q.Get("status")), Assignee: q.Get("assignee"), Label: q.Get("label")}
		if v := q.Get("blocked"); v != "" {
			b, err := strconv.ParseBool(v)
			if err != nil {
				return nil, badRequest{"blocked must be true or false"}
			}
			f.Blocked = &b
		}
		v, err := svc.ListTasks(r.Context(), p, f)
		return nonNil(v), err
	})
	h("POST /api/v1/tasks", 201, func(p skills.Principal, r *http.Request) (any, error) {
		var in skills.TaskInput
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return svc.CreateTask(r.Context(), p, in)
	})
	h("POST /api/v1/specs/{spec}/tasks/tree", 201, func(p skills.Principal, r *http.Request) (any, error) {
		var in struct {
			PartOf skills.TaskID     `json:"part_of"`
			Nodes  []skills.TaskNode `json:"nodes"`
		}
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		v, err := svc.CreateTaskTree(r.Context(), p, r.PathValue("spec"), in.PartOf, in.Nodes)
		return nonNil(v), err
	})
	h("GET /api/v1/tasks/{id}", 200, func(p skills.Principal, r *http.Request) (any, error) {
		id, err := taskID(r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		return svc.GetTask(r.Context(), p, id)
	})
	h("PATCH /api/v1/tasks/{id}", 200, func(p skills.Principal, r *http.Request) (any, error) {
		id, err := taskID(r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		var in skills.TaskPatch
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return svc.UpdateTask(r.Context(), p, id, in)
	})
	h("POST /api/v1/edges", 201, func(p skills.Principal, r *http.Request) (any, error) {
		var in skills.Edge
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return svc.AddEdge(r.Context(), p, in)
	})
	h("DELETE /api/v1/edges", 0, func(p skills.Principal, r *http.Request) (any, error) {
		q := r.URL.Query()
		e := skills.Edge{Relation: skills.Relation(q.Get("relation"))}
		var err1, err2 error
		e.From, err1 = skills.ParseRef(q.Get("from"))
		e.To, err2 = skills.ParseRef(q.Get("to"))
		if err := errors.Join(err1, err2); err != nil {
			return nil, err
		}
		return nil, svc.RemoveEdge(r.Context(), p, e)
	})
	h("POST /api/v1/comments", 201, func(p skills.Principal, r *http.Request) (any, error) {
		var in struct {
			Target string `json:"target"`
			Body   string `json:"body"`
		}
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return svc.AddComment(r.Context(), p, in.Target, in.Body)
	})
	h("GET /api/v1/comments", 200, func(p skills.Principal, r *http.Request) (any, error) {
		v, err := svc.ListComments(r.Context(), p, r.URL.Query().Get("target"))
		return nonNil(v), err
	})
	h("POST /api/v1/decisions", 201, func(p skills.Principal, r *http.Request) (any, error) {
		in := struct {
			Target string `json:"target"`
			skills.DecisionInput
		}{DecisionInput: skills.DecisionInput{Recommended: -1, Chosen: -1}}
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return svc.AddDecision(r.Context(), p, in.Target, in.DecisionInput)
	})
	h("POST /api/v1/decisions/{id}/decide", 200, func(p skills.Principal, r *http.Request) (any, error) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			return nil, badRequest{"decision id must be a number"}
		}
		var in skills.DecideInput
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return svc.Decide(r.Context(), p, id, in)
	})
	h("GET /api/v1/decisions", 200, func(p skills.Principal, r *http.Request) (any, error) {
		q := r.URL.Query()
		f := skills.DecisionFilter{Spec: q.Get("spec")}
		if v := q.Get("open"); v != "" {
			b, err := strconv.ParseBool(v)
			if err != nil {
				return nil, badRequest{"open must be true or false"}
			}
			f.Open = &b
		}
		v, err := svc.ListDecisions(r.Context(), p, f)
		return nonNil(v), err
	})
	h("GET /api/v1/history", 200, func(p skills.Principal, r *http.Request) (any, error) {
		f := skills.HistoryFilter{Spec: r.URL.Query().Get("spec")}
		after, err1 := intParam(r, "after")
		limit, err2 := intParam(r, "limit")
		var err3 error
		if v := r.URL.Query().Get("task"); v != "" {
			f.Task, err3 = taskID(v)
		}
		if err := errors.Join(err1, err2, err3); err != nil {
			return nil, err
		}
		f.After, f.Limit = int64(after), limit
		v, err := svc.History(r.Context(), p, f)
		return nonNil(v), err
	})
}

// cardID reads the {id} path value as a positive card id.
func cardID(r *http.Request) (int, error) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id <= 0 {
		return 0, badRequest{"bad card id"}
	}
	return id, nil
}

type badRequest struct{ msg string }

func (e badRequest) Error() string { return e.msg }

// taskID reads "T-34" or "34".
func taskID(s string) (skills.TaskID, error) {
	if n, err := strconv.ParseInt(s, 10, 64); err == nil && n > 0 {
		return skills.TaskID(n), nil
	}
	ref, err := skills.ParseRef(s)
	if err != nil || ref.Type != skills.NodeTask {
		return 0, badRequest{fmt.Sprintf("bad task id %q", s)}
	}
	return skills.TaskID(ref.ID), nil
}

// intParam reads an optional non-negative integer query parameter (0 when absent).
func intParam(r *http.Request, name string) (int, error) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return 0, badRequest{name + " must be a non-negative integer"}
	}
	return n, nil
}

// fail maps err to a status and a JSON error body. Only 400s carry the error
// text (skills and request-validation messages are authored by the engine); other
// statuses carry a fixed message: store errors wrap ids and SQL text that must
// not reach clients, so the detail is only logged. The 409 bodies stay
// distinct, the remote client tells them apart.
func (s *Server) fail(w http.ResponseWriter, err error) { s.failFor(w, err, s.o.Resource) }

// failFor is fail with a 401 naming the metadata of res.
func (s *Server) failFor(w http.ResponseWriter, err error, res *ProtectedResource) {
	var br badRequest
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
	case errors.As(err, &br):
		code, msg = http.StatusBadRequest, br.msg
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

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return err
		}
		return badRequest{"invalid JSON body: " + err.Error()}
	}
	return nil
}
