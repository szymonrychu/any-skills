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
	skills.Unimplemented // until the client implements every method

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

// Whoami asks the remote who it takes the caller to be and which roles that
// caller holds.
func (s *Service) Whoami(ctx context.Context) (w skills.Whoami, err error) {
	return w, s.call(ctx, http.MethodGet, "/whoami", nil, nil, &w)
}

// Roles implements skills.Service; the principal passed in is ignored, the
// answer is the remote's view of the caller.
func (s *Service) Roles(ctx context.Context, _ skills.Principal) ([]skills.Role, error) {
	w, err := s.Whoami(ctx)
	return w.Roles, err
}
