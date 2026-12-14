package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/szymonrychu/any-sdd/internal/sdd"
)

// registerTasks adds the task and edge pages.
func registerTasks(page pageRegistrar) {
	page("GET /tasks", (*handler).taskList)
	page("GET /tasks/new", (*handler).taskNew)
	page("POST /tasks", (*handler).taskCreate)
	page("GET /tasks/{id}", (*handler).taskPage)
	page("GET /tasks/{id}/edit", (*handler).taskEdit)
	page("POST /tasks/{id}", (*handler).taskUpdate)
	page("POST /tasks/{id}/status", (*handler).taskStatus)
	page("POST /edges", (*handler).edgeAdd)
	page("POST /edges/delete", (*handler).edgeRemove)
}

var taskStatuses = []sdd.TaskStatus{sdd.TaskTodo, sdd.TaskInProgress, sdd.TaskReview, sdd.TaskDone, sdd.TaskDropped}

func badInput(format string, a ...any) error {
	return fmt.Errorf("%w: %s", sdd.ErrInvalid, fmt.Sprintf(format, a...))
}

func taskID(s string) (sdd.TaskID, error) {
	n, err := strconv.ParseInt(strings.TrimPrefix(strings.TrimSpace(s), "T-"), 10, 64)
	if err != nil || n <= 0 {
		return 0, badInput("bad task id %q", s)
	}
	return sdd.TaskID(n), nil
}

// back returns a same-site path from the form's "back" field, else def: a
// plain absolute path with no scheme, host, backslash or control character.
func back(r *http.Request, def string) string {
	b := r.PostFormValue("back")
	if !strings.HasPrefix(b, "/") || strings.HasPrefix(b, "//") || strings.ContainsFunc(b, func(c rune) bool { return c < 0x20 || c == 0x7f || c == '\\' }) {
		return def
	}
	u, err := url.Parse(b)
	if err != nil || u.Scheme != "" || u.Host != "" || u.Opaque != "" || strings.HasPrefix(u.Path, "//") {
		return def
	}
	return b
}

func (h *handler) taskList(p sdd.Principal, w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	f := sdd.TaskFilter{Spec: q.Get("spec"), Status: sdd.TaskStatus(q.Get("status")), Assignee: q.Get("assignee")}
	switch q.Get("blocked") {
	case "yes", "no":
		b := q.Get("blocked") == "yes"
		f.Blocked = &b
	}
	tasks, err := h.o.Service.ListTasks(r.Context(), p, f)
	if err != nil {
		return err
	}
	name := "tasks.html"
	if isHTMX(r) {
		name = "taskrows"
	}
	h.render(w, r, http.StatusOK, name, map[string]any{
		"Title": "Tasks", "Subject": p.Subject, "Tasks": tasks, "Filter": f,
		"Blocked": q.Get("blocked"), "Statuses": taskStatuses,
	})
	return nil
}

func (h *handler) taskNew(p sdd.Principal, w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	h.render(w, r, http.StatusOK, "taskform.html", map[string]any{
		"Title": "New task", "Subject": p.Subject, "Action": "/tasks",
		"Task": sdd.Task{Spec: q.Get("spec")}, "PartOf": q.Get("part_of"), "New": true,
	})
	return nil
}

func (h *handler) taskCreate(p sdd.Principal, w http.ResponseWriter, r *http.Request) error {
	in := sdd.TaskInput{
		Spec: r.PostFormValue("spec"), Title: r.PostFormValue("title"), Body: r.PostFormValue("body"),
		Kind: sdd.TaskKind(r.PostFormValue("kind")), Assignee: r.PostFormValue("assignee"),
	}
	if s := r.PostFormValue("part_of"); strings.TrimSpace(s) != "" {
		id, err := taskID(s)
		if err != nil {
			return err
		}
		in.PartOf = id
	}
	t, err := h.o.Service.CreateTask(r.Context(), p, in)
	if err != nil {
		return err
	}
	http.Redirect(w, r, taskURL(t.ID), http.StatusSeeOther)
	return nil
}

func taskURL(id sdd.TaskID) string { return "/tasks/" + strconv.FormatInt(int64(id), 10) }

// taskPage shows a task with its neighbours, read from the spec graph.
func (h *handler) taskPage(p sdd.Principal, w http.ResponseWriter, r *http.Request) error {
	id, err := taskID(r.PathValue("id"))
	if err != nil {
		return err
	}
	t, err := h.o.Service.GetTask(r.Context(), p, id)
	if err != nil {
		return err
	}
	g, err := h.o.Service.Graph(r.Context(), p, t.Spec)
	if err != nil {
		return err
	}
	titles := map[sdd.Ref]sdd.Node{}
	for _, n := range g.Nodes {
		titles[n.Ref] = n
	}
	type link struct {
		Edge  sdd.Edge
		Other sdd.Node
		Href  string
	}
	mk := func(e sdd.Edge, o sdd.Ref) link {
		href := "/specs/" + o.String()
		if o.Type == sdd.NodeTask {
			href = taskURL(sdd.TaskID(o.ID))
		}
		return link{e, titles[o], href}
	}
	status := map[sdd.Ref]string{}
	for _, n := range g.Nodes {
		status[n.Ref] = n.Status
	}
	unmet := map[sdd.Ref]bool{}
	for _, r := range sdd.BlockedBy(g.Edges, status)[t.Ref()] {
		unmet[r] = true
	}
	var blockedBy, dependsOn, requiredBy, partOf, children []link
	for _, e := range g.Edges {
		switch {
		case e.From == t.Ref() && e.Relation == sdd.RelDependsOn && unmet[e.To]:
			blockedBy = append(blockedBy, mk(e, e.To))
		case e.From == t.Ref() && e.Relation == sdd.RelDependsOn:
			dependsOn = append(dependsOn, mk(e, e.To))
		case e.To == t.Ref() && e.Relation == sdd.RelDependsOn:
			requiredBy = append(requiredBy, mk(e, e.From))
		case e.From == t.Ref() && e.Relation == sdd.RelPartOf:
			partOf = append(partOf, mk(e, e.To))
		case e.To == t.Ref() && e.Relation == sdd.RelPartOf:
			children = append(children, mk(e, e.From))
		}
	}
	var next []sdd.TaskStatus
	for _, s := range taskStatuses {
		if sdd.TaskTransition(t.Status, s) == nil {
			next = append(next, s)
		}
	}
	h.render(w, r, http.StatusOK, "task.html", map[string]any{
		"Title": "T-" + strconv.FormatInt(int64(t.ID), 10), "Subject": p.Subject, "Task": t,
		"BlockedBy": blockedBy, "DependsOn_": dependsOn, "RequiredBy": requiredBy, "PartOfEdges": partOf, "Children": children, "Next": next, "Back": taskURL(t.ID),
		"PartOf": sdd.RelPartOf, "DependsOn": sdd.RelDependsOn,
	})
	return nil
}

func (h *handler) taskEdit(p sdd.Principal, w http.ResponseWriter, r *http.Request) error {
	id, err := taskID(r.PathValue("id"))
	if err != nil {
		return err
	}
	t, err := h.o.Service.GetTask(r.Context(), p, id)
	if err != nil {
		return err
	}
	h.render(w, r, http.StatusOK, "taskform.html", map[string]any{
		"Title": "Edit T-" + strconv.FormatInt(int64(t.ID), 10), "Subject": p.Subject,
		"Action": taskURL(t.ID), "Task": t,
	})
	return nil
}

func (h *handler) taskUpdate(p sdd.Principal, w http.ResponseWriter, r *http.Request) error {
	id, err := taskID(r.PathValue("id"))
	if err != nil {
		return err
	}
	title, body, assignee := r.PostFormValue("title"), r.PostFormValue("body"), r.PostFormValue("assignee")
	if _, err := h.o.Service.UpdateTask(r.Context(), p, id, sdd.TaskPatch{Title: &title, Body: &body, Assignee: &assignee}); err != nil {
		return err
	}
	http.Redirect(w, r, taskURL(id), http.StatusSeeOther)
	return nil
}

func (h *handler) taskStatus(p sdd.Principal, w http.ResponseWriter, r *http.Request) error {
	id, err := taskID(r.PathValue("id"))
	if err != nil {
		return err
	}
	st := sdd.TaskStatus(r.PostFormValue("status"))
	if _, err := h.o.Service.UpdateTask(r.Context(), p, id, sdd.TaskPatch{Status: &st}); err != nil {
		return err
	}
	http.Redirect(w, r, back(r, taskURL(id)), http.StatusSeeOther)
	return nil
}

func formEdge(r *http.Request) (sdd.Edge, error) {
	from, err := sdd.ParseRef(r.PostFormValue("from"))
	if err != nil {
		return sdd.Edge{}, err
	}
	to, err := sdd.ParseRef(r.PostFormValue("to"))
	if err != nil {
		return sdd.Edge{}, err
	}
	return sdd.Edge{From: from, Relation: sdd.Relation(r.PostFormValue("relation")), To: to}, nil
}

func (h *handler) edgeAdd(p sdd.Principal, w http.ResponseWriter, r *http.Request) error {
	return h.edgeChange(w, r, func(e sdd.Edge) error { _, err := h.o.Service.AddEdge(r.Context(), p, e); return err })
}

func (h *handler) edgeRemove(p sdd.Principal, w http.ResponseWriter, r *http.Request) error {
	return h.edgeChange(w, r, func(e sdd.Edge) error { return h.o.Service.RemoveEdge(r.Context(), p, e) })
}

func (h *handler) edgeChange(w http.ResponseWriter, r *http.Request, do func(sdd.Edge) error) error {
	e, err := formEdge(r)
	if err != nil {
		return err
	}
	if err := do(e); err != nil {
		return err
	}
	http.Redirect(w, r, back(r, "/specs"), http.StatusSeeOther)
	return nil
}
