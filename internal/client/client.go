// Package client implements skills.Service by calling a remote any-skills instance
// over its /api/v1 HTTP API. The principal passed to every method is ignored:
// the remote derives the real one from the bearer token, so the client never
// decides authorization.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/szymonrychu/any-skills/internal/config"
	"github.com/szymonrychu/any-skills/internal/login"
	"github.com/szymonrychu/any-skills/internal/skills"
)

const (
	apiPrefix = "/api/v1"
	// maxJSON bounds one JSON response body.
	maxJSON = 64 << 20
	// connectTimeout bounds dialing and the TLS handshake; no overall
	// Client.Timeout is set.
	connectTimeout = 30 * time.Second
	headerTimeout  = 5 * time.Minute
)

// Service is an skills.Service backed by a remote instance.
type Service struct {
	base   string // base URL without a trailing slash
	token  string
	hc     *http.Client
	tenant string // sent as skills.TenantHeader; "" sends none
}

// Option customises New.
type Option func(*Service)

// WithHTTPClient replaces the HTTP client (tests, custom transports).
func WithHTTPClient(hc *http.Client) Option { return func(s *Service) { s.hc = hc } }

// WithTenant returns a copy that sends tenant as skills.TenantHeader on every
// request. It is a selection only: the remote validates it against the
// tenants the token grants.
func (s *Service) WithTenant(tenant string) skills.Service {
	c := *s
	c.tenant = tenant
	return &c
}

// New builds a client for the instance at rawURL. A non-empty token is sent
// as a bearer token; it is refused over cleartext http to a non-loopback host.
// Errors wrap config.ErrInvalid.
func New(rawURL, token string, opts ...Option) (*Service, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, fmt.Errorf("remote.url: want an http(s) URL with a host: %w", config.ErrInvalid)
	}
	if u.User != nil {
		return nil, fmt.Errorf("remote.url: userinfo is not allowed, use remote.token: %w", config.ErrInvalid)
	}
	if token != "" && u.Scheme == "http" && !config.Loopback(u.Hostname()) {
		return nil, fmt.Errorf("remote.token: refusing to send a token over cleartext http to %s, use https: %w", u.Hostname(), config.ErrInvalid)
	}
	s := &Service{base: strings.TrimSuffix(u.String(), "/"), token: token, hc: defaultHTTPClient()}
	for _, o := range opts {
		o(s)
	}
	// Never follow redirects: Go keeps Authorization on same-host redirects, so
	// an https remote redirecting to http would leak the token.
	hc := *s.hc
	hc.CheckRedirect = func(req *http.Request, _ []*http.Request) error {
		return fmt.Errorf("remote redirected to %s: redirects are refused", req.URL.Redacted())
	}
	s.hc = &hc
	return s, nil
}

func defaultHTTPClient() *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.DialContext = (&net.Dialer{Timeout: connectTimeout, KeepAlive: 30 * time.Second}).DialContext
	t.TLSHandshakeTimeout = connectTimeout
	t.ResponseHeaderTimeout = headerTimeout
	return &http.Client{Transport: t}
}

// Open is how the CLI turns a configured remote.url into a service. The
// returned principal is zero: the remote knows who the caller is.
func Open(cfg *config.Config) (skills.Service, skills.Principal, error) {
	token := cfg.Remote.Token
	if token == "" {
		var err error
		if token, err = cachedToken(cfg); err != nil {
			return nil, skills.Principal{}, err
		}
	}
	s, err := New(cfg.Remote.URL, token)
	if err != nil {
		return nil, skills.Principal{}, err
	}
	return s, skills.Principal{}, nil
}

// cachedToken is the token 'any-skills login' stored for remote.url, refreshed
// when it has expired; "" when none is cached.
func cachedToken(cfg *config.Config) (string, error) {
	c, err := login.DefaultCache()
	if err != nil {
		return "", nil // no user config dir, so no cache to read
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return login.Token(ctx, c, cfg.Remote.URL, login.Params{Issuer: cfg.Auth.OIDC.Issuer, ClientID: cfg.Auth.OIDC.ClientID})
}

// statusErr restores the skills sentinel a status code stood for.
func statusErr(code int, msg string) error {
	if msg == "" {
		msg = http.StatusText(code)
	}
	switch code {
	case http.StatusUnauthorized:
		return &skills.Unauthenticated{Reason: "the remote rejected the credentials (set remote.token or ANY_SKILLS_REMOTE__TOKEN)"}
	case http.StatusForbidden:
		return fmt.Errorf("%w: %s", skills.ErrForbidden, msg)
	case http.StatusNotFound:
		return fmt.Errorf("%w: %s", skills.ErrNotFound, msg)
	case http.StatusConflict:
		if msg == skills.ErrExists.Error() {
			return fmt.Errorf("%w: %s", skills.ErrExists, msg)
		}
		return fmt.Errorf("%w: %s", skills.ErrConflict, msg)
	case http.StatusBadRequest:
		return fmt.Errorf("%w: %s", skills.ErrInvalid, msg)
	case http.StatusNotImplemented:
		return fmt.Errorf("%w: %s", skills.ErrNotImplemented, msg)
	}
	return fmt.Errorf("remote returned %d: %s", code, msg)
}

// call sends a JSON (or empty) request and decodes a JSON answer into out
// (nil for none).
func (s *Service) call(ctx context.Context, method, path string, q url.Values, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	u := s.base + apiPrefix + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if s.token != "" {
		req.Header.Set("Authorization", "Bearer "+s.token)
	}
	if s.tenant != "" {
		req.Header.Set(skills.TenantHeader, s.tenant)
	}
	resp, err := s.hc.Do(req)
	if err != nil {
		return err // url.Error carries the URL only, never headers
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&e)
		return statusErr(resp.StatusCode, e.Error)
	}
	if out == nil || resp.StatusCode == http.StatusNoContent {
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, maxJSON)).Decode(out)
}

func specPath(spec string) string { return "/specs/" + url.PathEscape(spec) }

func docPath(spec string, kind skills.DocKind) string {
	return specPath(spec) + "/docs/" + url.PathEscape(string(kind))
}

func taskPath(id skills.TaskID) string { return "/tasks/" + strconv.FormatInt(int64(id), 10) }

func setIf(q url.Values, k, v string) {
	if v != "" {
		q.Set(k, v)
	}
}

func setN(q url.Values, k string, n int64) {
	if n != 0 {
		q.Set(k, strconv.FormatInt(n, 10))
	}
}

// Whoami implements skills.Service; the answer is the remote's view of the caller.
func (s *Service) Whoami(ctx context.Context, _ skills.Principal) (p skills.Principal, err error) {
	return p, s.call(ctx, http.MethodGet, "/whoami", nil, nil, &p)
}

// CreateSpec implements skills.Service.
func (s *Service) CreateSpec(ctx context.Context, _ skills.Principal, in skills.SpecInput) (v skills.Spec, err error) {
	return v, s.call(ctx, http.MethodPost, "/specs", nil, in, &v)
}

// ListSpecs implements skills.Service.
func (s *Service) ListSpecs(ctx context.Context, _ skills.Principal, f skills.SpecFilter) (v []skills.Spec, err error) {
	q := url.Values{}
	setIf(q, "status", string(f.Status))
	setIf(q, "label", f.Label)
	setIf(q, "external_ref", f.ExternalRef)
	return v, s.call(ctx, http.MethodGet, "/specs", q, nil, &v)
}

// GetSpec implements skills.Service.
func (s *Service) GetSpec(ctx context.Context, _ skills.Principal, spec string) (v skills.SpecView, err error) {
	return v, s.call(ctx, http.MethodGet, specPath(spec), nil, nil, &v)
}

// UpdateSpec implements skills.Service.
func (s *Service) UpdateSpec(ctx context.Context, _ skills.Principal, spec string, patch skills.SpecPatch) (v skills.Spec, err error) {
	return v, s.call(ctx, http.MethodPatch, specPath(spec), nil, patch, &v)
}

// PutDoc implements skills.Service.
func (s *Service) PutDoc(ctx context.Context, _ skills.Principal, spec string, in skills.DocInput) (v skills.Document, err error) {
	return v, s.call(ctx, http.MethodPost, docPath(spec, in.Kind), nil, in, &v)
}

// GetDoc implements skills.Service.
func (s *Service) GetDoc(ctx context.Context, _ skills.Principal, spec string, kind skills.DocKind, version int) (v skills.Document, err error) {
	q := url.Values{}
	setN(q, "version", int64(version))
	return v, s.call(ctx, http.MethodGet, docPath(spec, kind), q, nil, &v)
}

// ListDocs implements skills.Service.
func (s *Service) ListDocs(ctx context.Context, _ skills.Principal, spec string, kind skills.DocKind) (v []skills.DocMeta, err error) {
	return v, s.call(ctx, http.MethodGet, docPath(spec, kind)+"/versions", nil, nil, &v)
}

// Approve implements skills.Service.
func (s *Service) Approve(ctx context.Context, _ skills.Principal, spec string, in skills.ApprovalInput) (v skills.Approval, err error) {
	return v, s.call(ctx, http.MethodPost, specPath(spec)+"/approvals", nil, in, &v)
}

// ListApprovals implements skills.Service.
func (s *Service) ListApprovals(ctx context.Context, _ skills.Principal, spec string) (v []skills.Approval, err error) {
	return v, s.call(ctx, http.MethodGet, specPath(spec)+"/approvals", nil, nil, &v)
}

// CreateTask implements skills.Service.
func (s *Service) CreateTask(ctx context.Context, _ skills.Principal, in skills.TaskInput) (v skills.Task, err error) {
	return v, s.call(ctx, http.MethodPost, "/tasks", nil, in, &v)
}

// CreateTaskTree implements skills.Service.
func (s *Service) CreateTaskTree(ctx context.Context, _ skills.Principal, spec string, partOf skills.TaskID, nodes []skills.TaskNode) (v []skills.Task, err error) {
	in := map[string]any{"part_of": partOf, "nodes": nodes}
	return v, s.call(ctx, http.MethodPost, specPath(spec)+"/tasks/tree", nil, in, &v)
}

// GetTask implements skills.Service.
func (s *Service) GetTask(ctx context.Context, _ skills.Principal, id skills.TaskID) (v skills.Task, err error) {
	return v, s.call(ctx, http.MethodGet, taskPath(id), nil, nil, &v)
}

// UpdateTask implements skills.Service.
func (s *Service) UpdateTask(ctx context.Context, _ skills.Principal, id skills.TaskID, patch skills.TaskPatch) (v skills.Task, err error) {
	return v, s.call(ctx, http.MethodPatch, taskPath(id), nil, patch, &v)
}

// ListTasks implements skills.Service.
func (s *Service) ListTasks(ctx context.Context, _ skills.Principal, f skills.TaskFilter) (v []skills.Task, err error) {
	q := url.Values{}
	setIf(q, "spec", f.Spec)
	setIf(q, "status", string(f.Status))
	setIf(q, "assignee", f.Assignee)
	setIf(q, "label", f.Label)
	if f.Blocked != nil {
		q.Set("blocked", strconv.FormatBool(*f.Blocked))
	}
	return v, s.call(ctx, http.MethodGet, "/tasks", q, nil, &v)
}

// AddEdge implements skills.Service.
func (s *Service) AddEdge(ctx context.Context, _ skills.Principal, e skills.Edge) (v skills.Edge, err error) {
	return v, s.call(ctx, http.MethodPost, "/edges", nil, e, &v)
}

// RemoveEdge implements skills.Service.
func (s *Service) RemoveEdge(ctx context.Context, _ skills.Principal, e skills.Edge) error {
	q := url.Values{"from": {e.From.String()}, "relation": {string(e.Relation)}, "to": {e.To.String()}}
	return s.call(ctx, http.MethodDelete, "/edges", q, nil, nil)
}

// Graph implements skills.Service.
func (s *Service) Graph(ctx context.Context, _ skills.Principal, spec string) (v skills.Graph, err error) {
	return v, s.call(ctx, http.MethodGet, specPath(spec)+"/graph", nil, nil, &v)
}

func cardsPath(spec string) string { return specPath(spec) + "/cards" }

func cardPath(spec string, id int) string { return cardsPath(spec) + "/" + strconv.Itoa(id) }

func outlinePath(spec string, kind skills.DocKind) string {
	return specPath(spec) + "/outline/" + url.PathEscape(string(kind))
}

// AddCard implements skills.Service.
func (s *Service) AddCard(ctx context.Context, _ skills.Principal, spec string, in skills.CardInput) (v skills.Card, err error) {
	return v, s.call(ctx, http.MethodPost, cardsPath(spec), nil, in, &v)
}

// UpdateCard implements skills.Service.
func (s *Service) UpdateCard(ctx context.Context, _ skills.Principal, spec string, id int, patch skills.CardPatch) (v skills.Card, err error) {
	return v, s.call(ctx, http.MethodPatch, cardPath(spec, id), nil, patch, &v)
}

// MoveCard implements skills.Service.
func (s *Service) MoveCard(ctx context.Context, _ skills.Principal, spec string, id, parent, position int) (v skills.Card, err error) {
	in := map[string]int{"parent": parent, "position": position}
	return v, s.call(ctx, http.MethodPost, cardPath(spec, id)+"/move", nil, in, &v)
}

// DeleteCard implements skills.Service.
func (s *Service) DeleteCard(ctx context.Context, _ skills.Principal, spec string, id int) error {
	return s.call(ctx, http.MethodDelete, cardPath(spec, id), nil, nil, nil)
}

// SplitCard implements skills.Service.
func (s *Service) SplitCard(ctx context.Context, _ skills.Principal, spec string, id, at int, title string) (v skills.Card, err error) {
	in := map[string]any{"at": at, "title": title}
	return v, s.call(ctx, http.MethodPost, cardPath(spec, id)+"/split", nil, in, &v)
}

// JoinCard implements skills.Service.
func (s *Service) JoinCard(ctx context.Context, _ skills.Principal, spec string, id int) (v skills.Card, err error) {
	return v, s.call(ctx, http.MethodPost, cardPath(spec, id)+"/join", nil, nil, &v)
}

// ExplodeCard implements skills.Service.
func (s *Service) ExplodeCard(ctx context.Context, _ skills.Principal, spec string, id, splitLevel int) (v []skills.Card, err error) {
	return v, s.call(ctx, http.MethodPost, cardPath(spec, id)+"/explode", nil, map[string]any{"split_level": splitLevel}, &v)
}

// AddCardTree implements skills.Service.
func (s *Service) AddCardTree(ctx context.Context, _ skills.Principal, spec string, key skills.CardKey, parent, position int, nodes []skills.CardNode) (v []skills.Card, err error) {
	in := map[string]any{"kind": key.Kind, "topic": key.Topic, "parent": parent, "position": position, "nodes": nodes}
	return v, s.call(ctx, http.MethodPost, cardsPath(spec)+"/tree", nil, in, &v)
}

// ImportOutline implements skills.Service.
func (s *Service) ImportOutline(ctx context.Context, _ skills.Principal, spec string, in skills.OutlineImport) (v []skills.Card, err error) {
	return v, s.call(ctx, http.MethodPost, outlinePath(spec, in.Kind)+"/import", nil, in, &v)
}

// Outline implements skills.Service.
func (s *Service) Outline(ctx context.Context, _ skills.Principal, spec string, key skills.CardKey) (v []skills.OutlineNode, err error) {
	q := url.Values{}
	setIf(q, "topic", key.Topic)
	return v, s.call(ctx, http.MethodGet, outlinePath(spec, key.Kind), q, nil, &v)
}

// PublishOutline implements skills.Service.
func (s *Service) PublishOutline(ctx context.Context, _ skills.Principal, spec string, key skills.CardKey, header *skills.ImplPlan, note string) (v skills.Document, err error) {
	in := map[string]any{"topic": key.Topic, "impl_plan": header, "note": note}
	return v, s.call(ctx, http.MethodPost, outlinePath(spec, key.Kind)+"/publish", nil, in, &v)
}

// AddComment implements skills.Service.
func (s *Service) AddComment(ctx context.Context, _ skills.Principal, target, body string) (v skills.Comment, err error) {
	return v, s.call(ctx, http.MethodPost, "/comments", nil, map[string]any{"target": target, "body": body}, &v)
}

// ListComments implements skills.Service.
func (s *Service) ListComments(ctx context.Context, _ skills.Principal, target string) (v []skills.Comment, err error) {
	return v, s.call(ctx, http.MethodGet, "/comments", url.Values{"target": {target}}, nil, &v)
}

// AddDecision implements skills.Service.
func (s *Service) AddDecision(ctx context.Context, _ skills.Principal, target string, in skills.DecisionInput) (v skills.Decision, err error) {
	body := map[string]any{"target": target, "question": in.Question, "options": in.Options,
		"recommended": in.Recommended, "chosen": in.Chosen, "note": in.Note}
	if in.Card != 0 { // an older server rejects unknown fields
		body["card"] = in.Card
	}
	if in.Replaces != 0 {
		body["replaces"] = in.Replaces
	}
	return v, s.call(ctx, http.MethodPost, "/decisions", nil, body, &v)
}

// Decide implements skills.Service.
func (s *Service) Decide(ctx context.Context, _ skills.Principal, id int64, in skills.DecideInput) (v skills.Decision, err error) {
	path := "/decisions/" + strconv.FormatInt(id, 10) + "/decide"
	return v, s.call(ctx, http.MethodPost, path, nil, in, &v)
}

// ListDecisions implements skills.Service.
func (s *Service) ListDecisions(ctx context.Context, _ skills.Principal, f skills.DecisionFilter) (v []skills.Decision, err error) {
	q := url.Values{"spec": {f.Spec}}
	if f.Open != nil {
		q.Set("open", strconv.FormatBool(*f.Open))
	}
	return v, s.call(ctx, http.MethodGet, "/decisions", q, nil, &v)
}

// History implements skills.Service.
func (s *Service) History(ctx context.Context, _ skills.Principal, f skills.HistoryFilter) (v []skills.Event, err error) {
	q := url.Values{}
	setIf(q, "spec", f.Spec)
	setN(q, "task", int64(f.Task))
	setN(q, "after", f.After)
	setN(q, "limit", int64(f.Limit))
	return v, s.call(ctx, http.MethodGet, "/history", q, nil, &v)
}
