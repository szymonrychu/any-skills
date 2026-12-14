package client_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/szymonrychu/any-skills/internal/client"
	"github.com/szymonrychu/any-skills/internal/skills"
)

func TestAddDecisionSendsCardOnlyWhenSet(t *testing.T) {
	var body string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":1}`))
	}))
	t.Cleanup(ts.Close)
	c, err := client.New(ts.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	in := skills.DecisionInput{Question: "Which?", Options: []string{"a", "b"}, Recommended: -1, Chosen: -1}
	if _, err := c.AddDecision(context.Background(), skills.Principal{}, "s", in); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(body, "card") {
		t.Errorf("body without a card carries one: %s", body)
	}
	in.Card = 7
	if _, err := c.AddDecision(context.Background(), skills.Principal{}, "s", in); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, `"card":7`) {
		t.Errorf("body = %s, want card 7", body)
	}
}

func TestDecideAndReplacesSendOnlySetFields(t *testing.T) {
	var path, body string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		path, body = r.URL.Path, string(b)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":4}`))
	}))
	t.Cleanup(ts.Close)
	c, err := client.New(ts.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	one := 1
	for _, tc := range []struct {
		name string
		in   skills.DecideInput
		want string
	}{
		{"choose", skills.DecideInput{Chosen: &one, Note: "n"}, `{"chosen":1,"note":"n"}`},
		{"replace", skills.DecideInput{ReplacedBy: 9}, `{"replaced_by":9}`},
		{"withdraw", skills.DecideInput{Withdraw: true}, `{"withdraw":true}`},
	} {
		if _, err := c.Decide(ctx, skills.Principal{}, 4, tc.in); err != nil {
			t.Fatal(err)
		}
		if path != "/api/v1/decisions/4/decide" || strings.TrimSpace(body) != tc.want {
			t.Errorf("%s: %s %s, want %s", tc.name, path, body, tc.want)
		}
	}
	in := skills.DecisionInput{Question: "Which?", Options: []string{"a", "b"}, Recommended: -1, Chosen: -1, Replaces: 11}
	if _, err := c.AddDecision(ctx, skills.Principal{}, "s", in); err != nil || !strings.Contains(body, `"replaces":11`) {
		t.Errorf("replaces not sent: %v %s", err, body)
	}
}
