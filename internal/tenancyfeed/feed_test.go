package tenancyfeed_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/szymonrychu/any-skills/internal/auth"
	"github.com/szymonrychu/any-skills/internal/auth/authtest"
	"github.com/szymonrychu/any-skills/internal/config"
	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/tenancyfeed"
)

type fakeFeed struct {
	mu     sync.Mutex
	status int
	body   string
	auth   string
}

func (f *fakeFeed) set(status int, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status, f.body = status, body
}

func (f *fakeFeed) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.auth = r.Header.Get("Authorization")
	w.WriteHeader(f.status)
	_, _ = w.Write([]byte(f.body))
}

type rig struct {
	feed  *fakeFeed
	f     *tenancyfeed.Follower
	v     *auth.Verifier
	clock *time.Time
}

func newRig(t *testing.T) *rig {
	t.Helper()
	feed := &fakeFeed{}
	feed.set(http.StatusOK, `{"projects":{}}`)
	srv := httptest.NewServer(feed)
	t.Cleanup(srv.Close)
	tok := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(tok, []byte("tok-1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	declared := []config.TenantConfig{{Name: "acme", Groups: []string{"acme-users"}}}
	ten := config.Tenancy{DefaultTenant: "default", Tenants: declared}
	iss := authtest.New(t)
	v, err := auth.New(context.Background(), config.Auth{OIDC: config.OIDC{Issuer: iss.URL, Audience: authtest.Audience}}, ten, func(p skills.Principal) skills.Principal { return p })
	if err != nil {
		t.Fatal(err)
	}
	clock := time.Unix(1000, 0)
	f := tenancyfeed.New(tenancyfeed.Options{
		URL: srv.URL + "/projects", TokenFile: tok, Every: 30 * time.Second, Stale: 5 * time.Minute,
		Groups: []string{"skills-users"}, Reserved: []string{"kept"}, Declared: declared,
		Swap: v.SetTenants, Now: func() time.Time { return clock },
	})
	return &rig{feed: feed, f: f, v: v, clock: &clock}
}

func (r *rig) granted() []skills.TenantID { return r.v.Tenants([]string{"skills-users", "acme-users"}) }

func (r *rig) selects(tenant string) error {
	_, err := r.v.Select(skills.Principal{Groups: []string{"skills-users"}}, tenant)
	return err
}

func TestNewIdIsSelectableAndSentWithTheToken(t *testing.T) {
	r := newRig(t)
	if err := r.selects("p1"); !errors.Is(err, skills.ErrForbidden) {
		t.Fatalf("before the poll: %v, want ErrForbidden", err)
	}
	r.feed.set(http.StatusOK, `{"projects":{"p1":{"title":"One"}}}`)
	r.f.Poll(context.Background())
	if err := r.selects("p1"); err != nil {
		t.Fatalf("after the poll: %v", err)
	}
	if r.feed.auth != "Bearer tok-1" {
		t.Fatalf("Authorization = %q", r.feed.auth)
	}
}

func TestDeclaredReservedAndInvalidIdsAreNotAdded(t *testing.T) {
	r := newRig(t)
	r.feed.set(http.StatusOK, `{"projects":{"acme":{},"kept":{},"Bad Id":{},"p1":{}}}`)
	r.f.Poll(context.Background())
	if got := r.granted(); !slices.Equal(got, []skills.TenantID{"acme", "p1"}) {
		t.Fatalf("granted = %v, want [acme p1]", got)
	}
	if err := r.selects("kept"); !errors.Is(err, skills.ErrForbidden) {
		t.Fatalf("reserved id selectable: %v", err)
	}
}

func TestRemovedIdIsRefusedAfterTheNextPoll(t *testing.T) {
	r := newRig(t)
	r.feed.set(http.StatusOK, `{"projects":{"p1":{}}}`)
	r.f.Poll(context.Background())
	r.feed.set(http.StatusOK, `{"projects":{}}`)
	r.f.Poll(context.Background())
	if err := r.selects("p1"); !errors.Is(err, skills.ErrForbidden) {
		t.Fatalf("removed id: %v, want ErrForbidden", err)
	}
}

func TestFeedTenantsDropAfterStaleAndDeclaredStay(t *testing.T) {
	r := newRig(t)
	r.feed.set(http.StatusOK, `{"projects":{"p1":{}}}`)
	r.f.Poll(context.Background())
	r.feed.set(http.StatusServiceUnavailable, `{}`)
	*r.clock = r.clock.Add(4 * time.Minute)
	r.f.Poll(context.Background())
	if err := r.selects("p1"); err != nil {
		t.Fatalf("within stale: %v", err)
	}
	*r.clock = r.clock.Add(2 * time.Minute)
	r.f.Poll(context.Background())
	if err := r.selects("p1"); !errors.Is(err, skills.ErrForbidden) {
		t.Fatalf("after stale: %v, want ErrForbidden", err)
	}
	if got := r.granted(); !slices.Equal(got, []skills.TenantID{"acme"}) {
		t.Fatalf("granted = %v, want [acme]", got)
	}
}

func TestUnparsableBodyIsAFailedPoll(t *testing.T) {
	r := newRig(t)
	r.feed.set(http.StatusOK, `{"projects":{"p1":{}}}`)
	r.f.Poll(context.Background())
	r.feed.set(http.StatusOK, `not json`)
	*r.clock = r.clock.Add(6 * time.Minute)
	r.f.Poll(context.Background())
	if err := r.selects("p1"); !errors.Is(err, skills.ErrForbidden) {
		t.Fatalf("after a bad body past stale: %v, want ErrForbidden", err)
	}
}
