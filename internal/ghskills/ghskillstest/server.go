// Package ghskillstest is a fake GitHub for tests: a local TLS server and a
// RoundTripper that sends api.github.com and codeload.github.com to it, so the
// host rules of ghskills are tested with the real addresses. Nothing here
// touches the network.
package ghskillstest

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
)

// Entry is one file of a fake archive. Path is relative to the repository root
// and gets the archive folder in front, unless Raw is set. Type is the tar type
// flag, tar.TypeReg when zero; Link is the target of a link.
type Entry struct {
	Path    string
	Content []byte
	Mode    int64
	Type    byte
	Link    string
	Raw     bool
}

// Request is one request the fake saw.
type Request struct {
	Method, Host, Path string
	Header             http.Header
}

// Fake is the fake GitHub. It is a http.RoundTripper.
type Fake struct {
	// Override, when set, sees each request first and answers it when it returns
	// true. Tests use it for redirects, errors and delays.
	Override func(w http.ResponseWriter, r *http.Request) bool
	// Raw serves these bytes as the archive of a sha instead of a built one.
	Raw map[string][]byte

	repo     string
	refs     map[string]string
	archives map[string][]Entry
	srv      *httptest.Server
	rt       http.RoundTripper

	mu   sync.Mutex
	reqs []Request
}

// TB is what Server needs of a test; *testing.T and *testing.B satisfy it, and
// so can a stand-in outside a test.
type TB interface {
	Helper()
	Cleanup(func())
	Fatalf(format string, args ...any)
	Errorf(format string, args ...any)
}

// Server starts the fake for one repository (owner/name, lower case). refs
// maps a tag, branch or short sha to a full sha; archives maps a full sha to
// the files of that commit.
func Server(t TB, repo string, refs map[string]string, archives map[string][]Entry) *Fake {
	t.Helper()
	f := &Fake{repo: strings.ToLower(repo), refs: refs, archives: archives, Raw: map[string][]byte{}}
	f.srv = httptest.NewTLSServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	pool := x509.NewCertPool()
	pool.AddCert(f.srv.Certificate())
	addr := f.srv.Listener.Addr().String()
	f.rt = &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		},
		TLSClientConfig:   &tls.Config{RootCAs: pool, ServerName: "example.com", MinVersion: tls.VersionTLS12},
		DisableKeepAlives: true,
	}
	return f
}

// RoundTrip sends the request to the fake server whatever its host is.
func (f *Fake) RoundTrip(r *http.Request) (*http.Response, error) { return f.rt.RoundTrip(r) }

// Requests returns the requests seen so far.
func (f *Fake) Requests() []Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Request(nil), f.reqs...)
}

func (f *Fake) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.reqs = append(f.reqs, Request{Method: r.Method, Host: r.Host, Path: r.URL.Path, Header: r.Header.Clone()})
	f.mu.Unlock()
	if f.Override != nil && f.Override(w, r) {
		return
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	switch r.Host {
	case "api.github.com":
		// repos/{owner}/{name}/commits/{ref...}
		if len(parts) < 5 || parts[0] != "repos" || strings.ToLower(parts[1]+"/"+parts[2]) != f.repo || parts[3] != "commits" {
			http.NotFound(w, r)
			return
		}
		sha, ok := f.refs[strings.Join(parts[4:], "/")]
		if !ok {
			http.Error(w, `{"message":"No commit found"}`, http.StatusUnprocessableEntity)
			return
		}
		_, _ = w.Write([]byte(sha))
	case "codeload.github.com":
		// {owner}/{name}/tar.gz/{sha}
		if len(parts) != 4 || strings.ToLower(parts[0]+"/"+parts[1]) != f.repo || parts[2] != "tar.gz" {
			http.NotFound(w, r)
			return
		}
		if raw, ok := f.Raw[parts[3]]; ok {
			_, _ = w.Write(raw)
			return
		}
		entries, ok := f.archives[parts[3]]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(Archive(parts[3], entries))
	default:
		http.NotFound(w, r)
	}
}

// Archive builds a tar.gz like GitHub's: a global header with the sha as its
// comment, then the entries under a folder named owner-name-sha.
func Archive(sha string, entries []Entry) []byte {
	return GzipTar(Tar(sha, entries))
}

// Tar is Archive without the compression.
func Tar(sha string, entries []Entry) []byte {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	_ = tw.WriteHeader(&tar.Header{Typeflag: tar.TypeXGlobalHeader, Name: "pax_global_header", PAXRecords: map[string]string{"comment": sha}})
	root := "owner-name-" + sha[:7]
	_ = tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: root + "/", Mode: 0o755})
	for _, e := range entries {
		name := e.Path
		if !e.Raw {
			name = root + "/" + e.Path
		}
		typ := e.Type
		if typ == 0 {
			typ = tar.TypeReg
		}
		mode := e.Mode
		if mode == 0 {
			mode = 0o644
		}
		h := &tar.Header{Typeflag: typ, Name: name, Mode: mode, Linkname: e.Link}
		if typ == tar.TypeReg {
			h.Size = int64(len(e.Content))
		}
		if err := tw.WriteHeader(h); err != nil {
			panic(err)
		}
		if typ == tar.TypeReg {
			_, _ = tw.Write(e.Content)
		}
	}
	_ = tw.Close()
	return buf.Bytes()
}

// GzipTar compresses a tar stream.
func GzipTar(b []byte) []byte {
	var out bytes.Buffer
	zw := gzip.NewWriter(&out)
	_, _ = zw.Write(b)
	_ = zw.Close()
	return out.Bytes()
}
