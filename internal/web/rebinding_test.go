package web_test

import (
	"net/http"
	"testing"
)

func TestLocalWebUIRefusesAForeignHost(t *testing.T) {
	base := start(t, &fakeService{}, local())
	for host, want := range map[string]int{"evil.example": 403, "evil.example:7878": 403, "127.0.0.1": 200, "localhost:7878": 200} {
		req, _ := http.NewRequest(http.MethodGet, base+"/", nil)
		req.Host = host
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("Host %q = %d, want %d", host, resp.StatusCode, want)
		}
	}
}
