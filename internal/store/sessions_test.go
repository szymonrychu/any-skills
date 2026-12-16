package store_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/szymonrychu/any-skills/internal/auth/authtest"
	"github.com/szymonrychu/any-skills/internal/oidcsession"
	"github.com/szymonrychu/any-skills/internal/oidcsession/storetest"
	"github.com/szymonrychu/any-skills/internal/store"
)

func sessionsOf(open func(*testing.T) *store.Store) func(*testing.T) oidcsession.Store {
	return func(t *testing.T) oidcsession.Store { return open(t).Sessions() }
}

func TestSessionsSQLiteKeepTheContract(t *testing.T)   { storetest.Run(t, sessionsOf(openSQLite)) }
func TestSessionsPostgresKeepTheContract(t *testing.T) { storetest.Run(t, sessionsOf(openPostgres)) }

func TestSessionsAreOutsideBackupsAndTenantPurge(t *testing.T) {
	for _, tb := range store.BackupTableNames() {
		if tb == "ui_sessions" {
			t.Fatal("ui_sessions is in the backup tables")
		}
	}
}

func TestSessionsSQLiteRefreshSurvivesTheBrowserGoingAway(t *testing.T) {
	browserGoesAwayDuringTheTokenCall(t, openSQLite)
}

func TestSessionsPostgresRefreshSurvivesTheBrowserGoingAway(t *testing.T) {
	browserGoesAwayDuringTheTokenCall(t, openPostgres)
}

// browserGoesAwayDuringTheTokenCall ends the request context while the issuer
// is slow to answer a refresh (rotation on): the new refresh token must still
// reach the database, so the next refresh does not use the spent one.
func browserGoesAwayDuringTheTokenCall(t *testing.T, open func(*testing.T) *store.Store) {
	t.Helper()
	var mu sync.Mutex
	now := time.Now()
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	advance := func(d time.Duration) { mu.Lock(); now = now.Add(d); mu.Unlock() }
	iss := authtest.New(t)
	iss.SetClock(clock)
	iss.SetLifetimes(time.Minute, 10*time.Minute)
	iss.SetRotation(true)
	iss.SetLogin(map[string]any{"sub": "alice"})
	srv := httptest.NewUnstartedServer(nil)
	m, err := oidcsession.New(t.Context(), oidcsession.Config{
		Issuer: iss.URL, ClientID: "app", RedirectURL: "http://" + srv.Listener.Addr().String() + "/callback",
		Key: strings.Repeat("k", 32), Name: "app", Store: open(t).Sessions(), Now: clock,
		Map: func(map[string]any, string) (json.RawMessage, error) { return json.RawMessage(`{}`), nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /login", func(w http.ResponseWriter, r *http.Request) { m.Start(w, r, "/") })
	mux.HandleFunc("GET /callback", func(w http.ResponseWriter, r *http.Request) {
		if _, err := m.Callback(w, r); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
		}
	})
	srv.Config.Handler = mux
	srv.Start()
	t.Cleanup(srv.Close)
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, CheckRedirect: func(req *http.Request, _ []*http.Request) error {
		if req.URL.Path == "/" {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	if resp, err := client.Get(srv.URL + "/login"); err != nil {
		t.Fatal(err)
	} else {
		_ = resp.Body.Close()
	}
	request := func(ctx context.Context) *http.Request {
		req := httptest.NewRequest(http.MethodGet, "/who", nil).WithContext(ctx)
		for _, c := range jar.Cookies(httptest.NewRequest(http.MethodGet, srv.URL, nil).URL) {
			req.AddCookie(c)
		}
		return req
	}
	if _, err := m.Current(request(t.Context())); err != nil {
		t.Fatalf("after the login: %v", err)
	}
	advance(50 * time.Second) // a refresh is due
	iss.SetTokenDelay(400 * time.Millisecond)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		for iss.Refreshes() == 0 { // the issuer has spent the refresh token and is slow to answer
			time.Sleep(5 * time.Millisecond)
		}
		cancel() // the browser goes away
	}()
	if _, err := m.Current(request(ctx)); err != nil {
		t.Fatalf("Current = %v", err)
	}
	iss.SetTokenDelay(0)
	advance(50 * time.Second) // due again: the saved refresh token is used, not the spent one
	if _, err := m.Current(request(t.Context())); err != nil {
		t.Fatalf("second refresh: %v", err)
	}
	if iss.Refreshes() != 2 {
		t.Errorf("refreshes = %d, want 2", iss.Refreshes())
	}
}
