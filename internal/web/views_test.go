package web_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/szymonrychu/any-skills/internal/api"
	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/web"
)

func TestViewsRequireToken(t *testing.T) {
	auth := func(r *http.Request) (skills.Principal, error) {
		if r.Header.Get("Authorization") == "" {
			return skills.Principal{}, skills.ErrUnauthenticated
		}
		return skills.Principal{}, fmt.Errorf("%w: several tenants granted, select one with %s", skills.ErrForbidden, skills.TenantHeader)
	}
	srv := api.New(api.Options{Auth: auth})
	api1 := httptest.NewServer(srv.Handler())
	defer api1.Close()
	views := httptest.NewServer(web.NewViews(web.Options{Auth: auth}, srv.Fail))
	defer views.Close()
	for _, token := range []string{"", "Bearer two-tenants"} {
		get := func(url string) (int, string, string) {
			req, _ := http.NewRequest(http.MethodGet, url, nil)
			if token != "" {
				req.Header.Set("Authorization", token)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = resp.Body.Close() }()
			var b struct{ Error string }
			_ = json.NewDecoder(resp.Body).Decode(&b)
			return resp.StatusCode, resp.Header.Get("Content-Type"), b.Error
		}
		wantCode, wantType, wantErr := get(api1.URL + "/api/v1/skills")
		code, ct, msg := get(views.URL + "/views/graph")
		if code != wantCode || ct != wantType || msg != wantErr || wantErr == "" {
			t.Errorf("token %q: views gave %d %q %q, api gave %d %q %q", token, code, ct, msg, wantCode, wantType, wantErr)
		}
	}
}
