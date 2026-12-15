package login_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/szymonrychu/any-skills/internal/auth/authtest"
	"github.com/szymonrychu/any-skills/internal/login"
)

const remote = "https://skills.example.com"

func params(iss *authtest.Issuer) login.Params {
	return login.Params{Issuer: iss.URL, ClientID: "any-skills-cli"}
}

func newCache(t *testing.T) *login.Cache {
	t.Helper()
	return login.NewCache(filepath.Join(t.TempDir(), "any-skills", "tokens.json"))
}

// follow plays the browser: it requests the authorization URL and follows the
// redirect to the loopback callback.
func follow(url string) error {
	resp, err := http.Get(url)
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

func TestBrowserLoginCachesToken(t *testing.T) {
	iss := authtest.New(t)
	var out bytes.Buffer
	e, err := login.Browser(context.Background(), params(iss), &out, func(u string) error { go func() { _ = follow(u) }(); return nil })
	if err != nil {
		t.Fatal(err)
	}
	if e.AccessToken == "" || e.RefreshToken == "" || e.Issuer != iss.URL {
		t.Fatalf("entry %+v", e)
	}
	if !strings.Contains(out.String(), iss.URL) || strings.Contains(out.String(), e.AccessToken) {
		t.Fatalf("output %q", out.String())
	}
	c := newCache(t)
	if err := c.Save(remote+"/", e); err != nil {
		t.Fatal(err)
	}
	got, ok, err := c.Load(remote)
	if err != nil || !ok || got.AccessToken != e.AccessToken {
		t.Fatalf("load %+v %v %v", got, ok, err)
	}
}

func TestDeviceLoginCachesToken(t *testing.T) {
	iss := authtest.New(t)
	var out bytes.Buffer
	e, err := login.Device(context.Background(), params(iss), &out)
	if err != nil {
		t.Fatal(err)
	}
	if e.AccessToken == "" || !strings.Contains(out.String(), "ABCD-EFGH") {
		t.Fatalf("entry %+v output %q", e, out.String())
	}
	if iss.BadChallenge() {
		t.Fatal("device token request carried a verifier that does not match the challenge")
	}
}

func TestExpiredTokenRefreshes(t *testing.T) {
	iss := authtest.New(t)
	e, err := login.Device(context.Background(), params(iss), &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	c := newCache(t)
	old := e.AccessToken
	e.Expiry = time.Now().Add(-time.Minute)
	if err := c.Save(remote, e); err != nil {
		t.Fatal(err)
	}
	tok, err := login.Token(context.Background(), c, remote, params(iss))
	if err != nil || tok == "" || tok == old {
		t.Fatalf("token %q err %v", tok, err)
	}
	if got, _, _ := c.Load(remote); got.AccessToken != tok || got.RefreshToken != e.RefreshToken {
		t.Fatalf("cache not updated: %+v", got)
	}
	if empty, err := login.Token(context.Background(), c, "https://other.example.com", params(iss)); err != nil || empty != "" {
		t.Fatalf("uncached remote gave %q %v", empty, err)
	}
}

func TestCacheFileIsPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file modes carry no meaning on Windows")
	}
	path := filepath.Join(t.TempDir(), "any-skills", "tokens.json")
	if err := login.NewCache(path).Save(remote, login.Entry{AccessToken: "a"}); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]os.FileMode{path: 0o600, filepath.Dir(path): 0o700} {
		if st, err := os.Stat(p); err != nil || st.Mode().Perm() != want {
			t.Fatalf("%s: %v %v", p, st, err)
		}
	}
}

func TestBrowserCallbackRejectsWrongState(t *testing.T) {
	iss := authtest.New(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	status := make(chan int, 1)
	// The browser stand-in swaps the state on the redirect to the callback.
	opener := func(authURL string) error {
		go func() {
			c := &http.Client{CheckRedirect: func(r *http.Request, _ []*http.Request) error {
				q := r.URL.Query()
				q.Set("state", "forged")
				r.URL.RawQuery = q.Encode()
				return nil
			}}
			resp, err := c.Get(authURL)
			if err != nil {
				status <- 0
				return
			}
			_ = resp.Body.Close()
			status <- resp.StatusCode
		}()
		return nil
	}
	_, err := login.Browser(ctx, params(iss), &bytes.Buffer{}, opener)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("forged state must not complete the login: %v", err)
	}
	if got := <-status; got != http.StatusBadRequest {
		t.Fatalf("callback status %d, want 400", got)
	}
}

func TestRefreshRefusedForOtherIssuer(t *testing.T) {
	iss := authtest.New(t)
	other := authtest.New(t)
	e, err := login.Device(context.Background(), params(iss), &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	c := newCache(t)
	e.Expiry = time.Now().Add(-time.Minute)
	if err := c.Save(remote, e); err != nil {
		t.Fatal(err)
	}
	_, err = login.Token(context.Background(), c, remote, params(other))
	if !errors.Is(err, login.ErrLoginRequired) {
		t.Fatalf("want ErrLoginRequired, got %v", err)
	}
}
