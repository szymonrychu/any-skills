package ghskills

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/szymonrychu/any-skills/internal/skills"
)

const (
	apiHost      = "api.github.com"
	codeloadHost = "codeload.github.com"
	userAgent    = "any-skills"
	maxRedirects = 3
	fetchTimeout = 30 * time.Second
	resolveTime  = 15 * time.Second
	maxOnly      = 500
)

var errRedirect = errors.New("redirect refused")

// fetchSlot lets one archive be fetched at a time per process; others wait.
var fetchSlot = make(chan struct{}, 1)

// Client resolves versions and fetches archives. It is safe for concurrent use.
type Client struct {
	http    *http.Client
	timeout time.Duration // for Fetch
	resolve time.Duration // for Resolve
	lim     limits
}

// New returns a Client that sends its requests through rt. A nil rt means a
// transport of its own that never uses a proxy.
func New(rt http.RoundTripper) *Client {
	if rt == nil {
		rt = &http.Transport{
			Proxy:                 nil,
			DialContext:           (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: 20 * time.Second,
			ForceAttemptHTTP2:     true,
			DisableCompression:    true,
			MaxIdleConns:          2,
			IdleConnTimeout:       30 * time.Second,
			TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
		}
	}
	return &Client{
		http: &http.Client{
			Transport:     rt,
			Jar:           nil,
			CheckRedirect: checkRedirect,
		},
		timeout: fetchTimeout,
		resolve: resolveTime,
		lim:     defaultLimits,
	}
}

// checkRedirect follows at most 3 redirects, each over https and within the
// host of the first request.
func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) > maxRedirects {
		return fmt.Errorf("%w: more than %d redirects", errRedirect, maxRedirects)
	}
	if req.URL.Scheme != "https" {
		return fmt.Errorf("%w: not https", errRedirect)
	}
	if !strings.EqualFold(req.URL.Host, via[0].URL.Host) {
		return fmt.Errorf("%w: another host", errRedirect)
	}
	return nil
}

// get sends one GET to a fixed GitHub host. The URL is built here from checked
// parts only.
func (c *Client) get(ctx context.Context, host, path, accept string) (*http.Response, error) {
	u := url.URL{Scheme: "https", Host: host, Path: path}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, invalid("the request could not be made")
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", accept)
	req.Header.Set("Accept-Encoding", "identity")
	return c.http.Do(req)
}

// transportError turns a failure of Do or of reading a body into plain words.
// A cancelled parent context is returned as it is.
func transportError(parent, tctx context.Context, err error) error {
	if parent.Err() != nil {
		return parent.Err()
	}
	var ne net.Error
	switch {
	case errors.Is(err, errRedirect):
		return &Error{Msg: "GitHub redirected the request somewhere it may not go; refused"}
	case errors.Is(tctx.Err(), context.DeadlineExceeded), errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return &Error{Msg: "GitHub did not answer in time; try again"}
	default:
		return &Error{Msg: "GitHub could not be reached; try again later"}
	}
}

// statusError turns a bad status into plain words. missing is the text for 404.
func statusError(resp *http.Response, missing string) error {
	switch {
	case resp.StatusCode == http.StatusTooManyRequests,
		resp.StatusCode == http.StatusForbidden && (resp.Header.Get("X-RateLimit-Remaining") == "0" || resp.Header.Get("Retry-After") != ""):
		return &Error{Msg: rateLimitText(resp)}
	case resp.StatusCode == http.StatusNotFound:
		return &Error{Msg: missing, Kind: skills.ErrNotFound}
	default:
		return &Error{Msg: fmt.Sprintf("GitHub answered %d; try again later", resp.StatusCode)}
	}
}

func rateLimitText(resp *http.Response) string {
	if s := resp.Header.Get("X-RateLimit-Reset"); s != "" {
		if sec, err := strconv.ParseInt(s, 10, 64); err == nil && sec > 0 {
			return "GitHub allows no more requests from this address until " + time.Unix(sec, 0).UTC().Format("15:04") + " UTC"
		}
	}
	if s := resp.Header.Get("Retry-After"); s != "" {
		if sec, err := strconv.ParseInt(s, 10, 64); err == nil && sec >= 0 && sec < 86400 {
			return "GitHub allows no more requests from this address until " + time.Now().Add(time.Duration(sec)*time.Second).UTC().Format("15:04") + " UTC"
		}
	}
	return "GitHub allows no more requests from this address for now; try again later"
}

// Resolve gives the full commit sha of a tag, branch or commit of repo. A
// version that already is 40 hex digits is returned as it is, without a request.
func (c *Client) Resolve(ctx context.Context, repo, version string) (string, error) {
	repo, err := ParseRepo(repo)
	if err != nil {
		return "", err
	}
	if err := checkVersion(version); err != nil {
		return "", err
	}
	if v := strings.ToLower(version); shaRE.MatchString(v) {
		return v, nil
	}
	tctx, cancel := context.WithTimeout(ctx, c.resolve)
	defer cancel()
	resp, err := c.get(tctx, apiHost, "/repos/"+repo+"/commits/"+version, "application/vnd.github.sha")
	if err != nil {
		return "", transportError(ctx, tctx, err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnprocessableEntity:
		return "", &Error{Msg: fmt.Sprintf("%s has no tag, branch or commit %q", repo, version), Kind: skills.ErrNotFound}
	default:
		return "", statusError(resp, "GitHub has no public repository "+repo)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1024))
	if err != nil {
		return "", transportError(ctx, tctx, err)
	}
	sha := strings.ToLower(strings.TrimSpace(string(body)))
	if !shaRE.MatchString(sha) {
		return "", &Error{Msg: "GitHub answered something unexpected; try again later"}
	}
	return sha, nil
}

// Fetch downloads the archive of repo at the commit sha as a stream and groups
// it into skills. A folder, when given, limits the result to skills at or below
// it. A non-empty only limits it to the skills with these paths and keeps only
// their files in memory. Nothing is written to disk.
func (c *Client) Fetch(ctx context.Context, repo, sha, folder string, only []string) (Tree, error) {
	repo, err := ParseRepo(repo)
	if err != nil {
		return Tree{}, err
	}
	sha = strings.ToLower(sha)
	if !shaRE.MatchString(sha) {
		return Tree{}, invalid("the version must be given as a full 40 digit commit sha here")
	}
	if err := checkFolder(folder); err != nil {
		return Tree{}, err
	}
	if len(only) > maxOnly {
		return Tree{}, invalid("at most " + countText(maxOnly) + " skill paths can be asked for at once")
	}
	for _, p := range only {
		if p != "." && !skills.ValidFilePath(p) {
			return Tree{}, invalid("a skill path to import is not a clean relative path")
		}
	}
	select {
	case fetchSlot <- struct{}{}:
		defer func() { <-fetchSlot }()
	case <-ctx.Done():
		return Tree{}, ctx.Err()
	}
	tctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	resp, err := c.get(tctx, codeloadHost, "/"+repo+"/tar.gz/"+sha, "application/x-gzip")
	if err != nil {
		return Tree{}, transportError(ctx, tctx, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return Tree{}, statusError(resp, fmt.Sprintf("%s has no tag, branch or commit %q", repo, sha))
	}
	tree, err := readArchive(resp.Body, sha, folder, only, c.lim)
	if err != nil {
		var ge *Error
		if errors.As(err, &ge) && (!ge.cut || tctx.Err() == nil) {
			return Tree{}, err
		}
		return Tree{}, transportError(ctx, tctx, err)
	}
	return tree, nil
}
