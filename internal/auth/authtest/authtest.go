// Package authtest runs an in-test OIDC issuer (discovery, JWKS, an
// auto-approving authorization endpoint, the device authorization grant and a
// token endpoint for code, device and refresh grants) with a key generated per
// test, and mints tokens signed by it. Tests only.
package authtest

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/coreos/go-oidc/v3/oidc/oidctest"
)

// Audience is the audience Token sets unless the claims override it.
const Audience = "any-skills"

// Issuer is a running test issuer.
type Issuer struct {
	URL string

	mu  sync.Mutex
	srv *oidctest.Server
	key *rsa.PrivateKey
	kid string
	n   int

	login        map[string]any // extra claims of the ID tokens the code grant issues
	grants       map[string]grant
	refreshes    map[string]bool // valid refresh tokens
	badChallenge bool
	deviceChall  string // PKCE challenge of the pending device authorization
}

// grant is an authorization code the authorize endpoint issued.
type grant struct{ challenge, nonce, clientID, redirect string }

// New starts an issuer that serves until the test ends.
func New(t testing.TB) *Issuer {
	t.Helper()
	i := &Issuer{srv: &oidctest.Server{}, grants: map[string]grant{}, refreshes: map[string]bool{}}
	i.Rotate(t)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth":
			i.authorize(w, r)
			return
		case "/token":
			i.token(t, w, r)
			return
		case "/device":
			i.device(w, r)
			return
		case "/.well-known/openid-configuration":
			i.discovery(w, r)
			return
		}
		i.mu.Lock()
		defer i.mu.Unlock()
		i.srv.ServeHTTP(w, r)
	}))
	t.Cleanup(ts.Close)
	i.srv.SetIssuer(ts.URL)
	i.URL = ts.URL
	return i
}

// Rotate replaces the signing key with a new one under a new kid; the key set
// serves only the new key from then on.
func (i *Issuer) Rotate(t testing.TB) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	i.n++
	i.key, i.kid = key, fmt.Sprintf("k%d", i.n)
	i.srv.PublicKeys = []oidctest.PublicKey{{PublicKey: key.Public(), KeyID: i.kid, Algorithm: oidc.RS256}}
}

// Token signs RS256 claims: iss, aud (Audience), sub ("alice") and exp (one
// hour ahead) default, and claims overrides or adds; a nil value removes the
// claim.
func (i *Issuer) Token(t testing.TB, claims map[string]any) string {
	t.Helper()
	c := map[string]any{"iss": i.URL, "aud": Audience, "sub": "alice", "exp": time.Now().Add(time.Hour).Unix()}
	for k, v := range claims {
		if v == nil {
			delete(c, k)
		} else {
			c[k] = v
		}
	}
	b, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	return i.Sign(string(b))
}

// Sign signs payload as is (RS256, current key), for malformed claims.
func (i *Issuer) Sign(payload string) string {
	i.mu.Lock()
	defer i.mu.Unlock()
	return oidctest.SignIDToken(i.key, i.kid, oidc.RS256, payload)
}

// SetLogin sets extra claims (sub, groups, ...) for the ID tokens the token
// endpoint issues from then on; they override aud and nonce too.
func (i *Issuer) SetLogin(claims map[string]any) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.login = claims
}

// BadChallenge reports whether a code was redeemed with a PKCE verifier that
// did not match its challenge.
func (i *Issuer) BadChallenge() bool {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.badChallenge
}

// authorize is the authorization endpoint: it approves at once and redirects
// back with a one-time code (PKCE S256 only).
func (i *Issuer) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	back, err := url.Parse(q.Get("redirect_uri"))
	if err != nil || q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" || q.Get("state") == "" {
		http.Error(w, "bad authorization request", http.StatusBadRequest)
		return
	}
	code := rand.Text()
	i.mu.Lock()
	i.grants[code] = grant{q.Get("code_challenge"), q.Get("nonce"), q.Get("client_id"), q.Get("redirect_uri")}
	i.mu.Unlock()
	v := back.Query()
	v.Set("code", code)
	v.Set("state", q.Get("state"))
	back.RawQuery = v.Encode()
	http.Redirect(w, r, back.String(), http.StatusFound)
}

// discovery serves the library's discovery document plus the device
// authorization endpoint.
func (i *Issuer) discovery(w http.ResponseWriter, r *http.Request) {
	rec := httptest.NewRecorder()
	i.mu.Lock()
	i.srv.ServeHTTP(rec, r)
	i.mu.Unlock()
	var doc map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		http.Error(w, "discovery", http.StatusInternalServerError)
		return
	}
	doc["device_authorization_endpoint"] = i.URL + "/device"
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(doc)
}

// device is the device authorization endpoint (RFC 8628). Like a client that
// requires PKCE, it refuses a request without an S256 challenge.
func (i *Issuer) device(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil || r.PostForm.Get("code_challenge_method") != "S256" || r.PostForm.Get("code_challenge") == "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_request","error_description":"Missing parameter: code_challenge_method"}`))
		return
	}
	i.mu.Lock()
	i.deviceChall = r.PostForm.Get("code_challenge")
	i.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"device_code": "dev-1", "user_code": "ABCD-EFGH", "verification_uri": "https://idp.example.com/device", "expires_in": 60, "interval": 1,
	})
}

// nextLocked returns a distinct token string; i.mu must be held.
func (i *Issuer) nextLocked(prefix string) string {
	i.n++
	return fmt.Sprintf("%s%d", prefix, i.n)
}

// token is the token endpoint for the code, device and refresh grants. A code
// is redeemed once, checking the PKCE verifier and redirect_uri; the code grant
// also returns an ID token whose aud is the client (SetLogin adds claims).
// Every grant returns an access token that expires in an hour and a refresh
// token.
func (i *Issuer) token(t testing.TB, w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, `{"error":"invalid_request"}`, http.StatusBadRequest)
		return
	}
	fail := func(code string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": code})
	}
	i.mu.Lock()
	body := map[string]any{"token_type": "Bearer", "expires_in": 3600}
	var idClaims map[string]any
	switch r.PostForm.Get("grant_type") {
	case "authorization_code":
		g, ok := i.grants[r.PostForm.Get("code")]
		delete(i.grants, r.PostForm.Get("code"))
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		if !ok || base64.RawURLEncoding.EncodeToString(sum[:]) != g.challenge || r.PostForm.Get("redirect_uri") != g.redirect {
			i.badChallenge = i.badChallenge || ok
			i.mu.Unlock()
			fail("invalid_grant")
			return
		}
		body["refresh_token"] = i.nextLocked("refresh-")
		idClaims = map[string]any{"aud": g.clientID, "nonce": g.nonce}
		for k, v := range i.login {
			idClaims[k] = v
		}
	case "urn:ietf:params:oauth:grant-type:device_code":
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		if r.PostForm.Get("device_code") != "dev-1" || i.deviceChall == "" || base64.RawURLEncoding.EncodeToString(sum[:]) != i.deviceChall {
			i.badChallenge = i.badChallenge || r.PostForm.Get("device_code") == "dev-1"
			i.mu.Unlock()
			fail("invalid_grant")
			return
		}
		body["refresh_token"] = i.nextLocked("refresh-")
	case "refresh_token":
		old := r.PostForm.Get("refresh_token")
		if !i.refreshes[old] {
			i.mu.Unlock()
			fail("invalid_grant")
			return
		}
		body["refresh_token"] = old
	default:
		i.mu.Unlock()
		fail("unsupported_grant_type")
		return
	}
	i.refreshes[body["refresh_token"].(string)] = true
	body["access_token"] = i.nextLocked("access-")
	i.mu.Unlock()
	if idClaims != nil {
		body["id_token"] = i.Token(t, idClaims)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(body)
}
