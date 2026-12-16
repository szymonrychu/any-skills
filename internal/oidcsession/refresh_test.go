package oidcsession_test

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/szymonrychu/any-skills/internal/oidcsession"
)

// shortStage makes a stage of a refresh 300 ms, so that a slow issuer needs no real seconds.
func shortStage(r *rig) {
	for _, m := range r.mgrs {
		oidcsession.SetStage(m, 300*time.Millisecond)
	}
}

// keysDoc is the key set the issuer serves now.
func keysDoc(t *testing.T, r *rig) []byte {
	t.Helper()
	resp, err := http.Get(r.iss.URL + "/keys")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return b
}

func (r *rig) ended() bool {
	rec, _, _ := r.store.Get(r.t.Context(), idOf(r.t, r))
	return !rec.EndedAt.IsZero()
}

func TestAKeysEndpointThatFailsInAnyWayIsTransient(t *testing.T) {
	for name, h := range map[string]http.HandlerFunc{
		"slower than the budget": func(w http.ResponseWriter, req *http.Request) {
			select {
			case <-time.After(500 * time.Millisecond):
			case <-req.Context().Done():
			}
			http.Error(w, "late", http.StatusServiceUnavailable)
		},
		"200 with a proxy page": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("<html><body>please sign in to the proxy</body></html>"))
		},
		"200 with a cut off body": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "1000")
			_, _ = w.Write([]byte(`{"keys":[{"kty":"RSA"`))
			w.(http.Flusher).Flush() // the headers are out, so the break is in the body
			panic(http.ErrAbortHandler)
		},
		"200 whose body stalls": func(w http.ResponseWriter, req *http.Request) {
			w.Header().Set("Content-Length", "1000")
			_, _ = w.Write([]byte(`{"keys":[`))
			w.(http.Flusher).Flush()
			select {
			case <-time.After(500 * time.Millisecond):
			case <-req.Context().Done():
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			shortStage(r)
			r.login("/")
			first := r.want(200, "/who")
			r.iss.Rotate(t) // a new kid the managers have not cached
			r.iss.SetKeysHandler(h)
			r.clock.Add(50 * time.Second)
			r.want(200, "/who") // the old identity, no end
			if r.ended() {
				t.Fatal("the session was ended")
			}
			r.iss.SetKeysHandler(nil)
			time.Sleep(600 * time.Millisecond) // the fetch that was in flight is over
			r.clock.Add(6 * time.Second)
			if body := r.want(200, "/who"); body == first {
				t.Errorf("the identity was not renewed: %q", body)
			}
			if r.iss.Refreshes() != 2 { // the first refresh token was spent and its successor saved
				t.Errorf("refreshes = %d, want 2", r.iss.Refreshes())
			}
		})
	}
}

func TestVerifyHasItsOwnTimeBudget(t *testing.T) {
	r := newRig(t)
	for _, m := range r.mgrs {
		oidcsession.SetStage(m, 500*time.Millisecond)
	}
	r.login("/")
	first := r.want(200, "/who")
	r.iss.Rotate(t)
	doc := keysDoc(t, r)
	r.iss.SetKeysHandler(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(300 * time.Millisecond)
		_, _ = w.Write(doc)
	})
	r.iss.SetTokenDelay(300 * time.Millisecond) // together longer than one budget, each within it
	r.clock.Add(50 * time.Second)
	if body := r.want(200, "/who"); body == first {
		t.Errorf("the identity was not renewed: %q", body)
	}
	if r.iss.Refreshes() != 1 || r.ended() {
		t.Errorf("refreshes = %d, ended = %v", r.iss.Refreshes(), r.ended())
	}
	if strings.Contains(r.logs.String(), "could not be verified") {
		t.Error("the verification ran out of time")
	}
}

func TestBadSignatureWithHealthyKeysEndsTheSession(t *testing.T) {
	r := newRig(t)
	r.login("/")
	r.iss.SignWithWrongKey(t, true)
	r.clock.Add(50 * time.Second)
	r.want(401, "/who")
	if !r.ended() {
		t.Error("the row is not ended")
	}
}
