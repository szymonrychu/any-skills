package client_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/szymonrychu/any-skills/internal/api"
	"github.com/szymonrychu/any-skills/internal/client"
	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/skills/skillstest"
)

var (
	errType = reflect.TypeFor[error]()
	rawType = reflect.TypeFor[json.RawMessage]()
	timeTy  = reflect.TypeFor[time.Time]()
	princ   = skills.Principal{Subject: "caller", Name: "Caller", TenantID: "t1", Groups: []string{"g"}, Admin: true}
)

// filler makes deterministic non-zero values of any type.
type filler struct{ n int }

func (f *filler) fill(t reflect.Type, depth int) reflect.Value {
	f.n++
	v := reflect.New(t).Elem()
	switch {
	case t == timeTy:
		v.Set(reflect.ValueOf(time.Date(2026, 1, 2, 3, 4, f.n%60, 0, time.UTC)))
	case t == rawType:
		v.Set(reflect.ValueOf(json.RawMessage(fmt.Sprintf(`{"n":%d}`, f.n))))
	case t.Kind() == reflect.String:
		v.SetString(fmt.Sprintf("s%d", f.n))
	case t.Kind() == reflect.Bool:
		v.SetBool(true)
	case t.Kind() >= reflect.Int && t.Kind() <= reflect.Int64:
		v.SetInt(int64(f.n))
	case t.Kind() == reflect.Pointer:
		p := reflect.New(t.Elem())
		p.Elem().Set(f.fill(t.Elem(), depth))
		v.Set(p)
	case t.Kind() == reflect.Slice && t.Elem().Kind() == reflect.Uint8:
		v.SetBytes([]byte{byte(f.n), 0, 255})
	case t.Kind() == reflect.Slice:
		if depth > 2 {
			break
		}
		for range 2 {
			v.Set(reflect.Append(v, f.fill(t.Elem(), depth+1)))
		}
	case t.Kind() == reflect.Struct:
		for i := range t.NumField() {
			if t.Field(i).IsExported() && t.Field(i).Tag.Get("json") != "-" {
				v.Field(i).Set(f.fill(t.Field(i).Type, depth))
			}
		}
	default:
		panic("cannot fill " + t.String())
	}
	return v
}

// TestEveryMethodRoundTrips calls every Service method on the client against
// the real API over a fake whose every function records its arguments and
// answers a filled result: arguments arrive equal, results come back equal.
func TestEveryMethodRoundTrips(t *testing.T) {
	svcType := reflect.TypeFor[skills.Service]()
	fake := &skillstest.Fake{}
	fv := reflect.ValueOf(fake).Elem()
	var mu sync.Mutex
	got := map[string][]any{}
	want := map[string][]reflect.Value{}
	ff := &filler{}
	for i := range svcType.NumMethod() {
		m := svcType.Method(i)
		field := fv.FieldByName(m.Name + "Func")
		if !field.IsValid() {
			t.Fatalf("skillstest.Fake has no %sFunc", m.Name)
		}
		results := make([]reflect.Value, 0, m.Type.NumOut())
		for j := 0; j < m.Type.NumOut()-1; j++ {
			results = append(results, ff.fill(m.Type.Out(j), 0))
		}
		want[m.Name] = results
		name := m.Name
		field.Set(reflect.MakeFunc(field.Type(), func(args []reflect.Value) []reflect.Value {
			rec := make([]any, 0, len(args)-1)
			for _, a := range args[1:] {
				rec = append(rec, a.Interface())
			}
			mu.Lock()
			got[name] = rec
			mu.Unlock()
			return append(append([]reflect.Value{}, want[name]...), reflect.Zero(errType))
		}))
	}
	ts := httptest.NewServer(api.New(api.Options{Service: fake, Auth: api.Local(princ)}).Handler())
	defer ts.Close()
	c, err := client.New(ts.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	cv := reflect.ValueOf(c)
	for i := range svcType.NumMethod() {
		m := svcType.Method(i)
		t.Run(m.Name, func(t *testing.T) {
			in := []reflect.Value{reflect.ValueOf(t.Context()), reflect.ValueOf(skills.Principal{Subject: "ignored"})}
			var args []any
			for j := 2; j < m.Type.NumIn(); j++ {
				a := ff.fill(m.Type.In(j), 0)
				in = append(in, a)
				args = append(args, a.Interface())
			}
			out := cv.MethodByName(m.Name).Call(in)
			if e := out[len(out)-1]; !e.IsNil() {
				t.Fatalf("error: %v", e.Interface())
			}
			if rec := got[m.Name]; !reflect.DeepEqual(append([]any{princ}, args...), rec) {
				t.Errorf("arguments arrived as %#v, want %#v", rec, append([]any{princ}, args...))
			}
			if m.Name == "Roles" {
				return // answered by whoami: the roles of the caller
			}
			for j, w := range want[m.Name] {
				if g := out[j].Interface(); !reflect.DeepEqual(g, w.Interface()) {
					t.Errorf("result %d = %#v, want %#v", j, g, w.Interface())
				}
			}
		})
	}
}

func TestTypedErrorsSurvive(t *testing.T) {
	for _, want := range []error{
		&skills.StaleError{What: "card 41", Got: 3, Now: 5, Title: "Steps", Text: "body"},
		&skills.StaleError{What: "the draft of release", Got: 7, Now: 9, Text: "---\nname: release\n---\n"},
		&skills.MentionedError{Skill: "git-workflow", By: []skills.Mention{{Skill: "release", Version: 4}, {Skill: "code-review", Card: 3, CardTitle: "Before you start"}}},
		&skills.UnknownSkillError{Name: "git-workflw", Valid: []string{"code-review", "git-workflow"}},
		&skills.UnknownSkillError{Name: "x"},
		&skills.CheckError{Findings: []skills.Finding{{File: "SKILL.md", Line: 14, Kind: "GitHub token"}}},
	} {
		f := &skillstest.Fake{DeleteSkillFunc: func(context.Context, skills.Principal, string, int) error { return fmt.Errorf("wrapped: %w", want) }}
		ts := httptest.NewServer(api.New(api.Options{Service: f, Auth: api.Local(princ)}).Handler())
		c, _ := client.New(ts.URL, "")
		err := c.DeleteSkill(t.Context(), princ, "x", 1)
		target := reflect.New(reflect.TypeOf(want))
		if !errors.As(err, target.Interface()) || !reflect.DeepEqual(target.Elem().Interface(), want) || err.Error() != want.Error() {
			t.Errorf("%T came back as %#v (%v), want %#v", want, err, err, want)
		}
		ts.Close()
	}
}

func TestFileBody(t *testing.T) {
	var gotPath string
	var gotLen int
	f := &skillstest.Fake{
		PutFileFunc: func(_ context.Context, _ skills.Principal, _ string, in skills.FileInput) (skills.Draft, error) {
			gotPath, gotLen = in.Path, len(in.Content)
			return skills.Draft{Rev: 1}, nil
		},
		DraftFileFunc: func(_ context.Context, _ skills.Principal, _, p string) (skills.File, error) {
			return skills.File{FileInfo: skills.FileInfo{Path: p, Size: 16 << 20}, Content: bytes.Repeat([]byte{0xff, 0}, 8<<20)}, nil
		},
	}
	ts := httptest.NewServer(api.New(api.Options{Service: f, Auth: api.Local(princ)}).Handler())
	defer ts.Close()
	c, _ := client.New(ts.URL, "")
	big := bytes.Repeat([]byte{0, 1, 2, 255}, 4<<20)
	if _, err := c.PutFile(t.Context(), princ, "tdd", skills.FileInput{Path: "dir/my file a%2Fb.bin", Content: big}); err != nil || gotLen != len(big) || gotPath != "dir/my file a%2Fb.bin" {
		t.Fatalf("16 MiB put: %v, %d bytes at %q", err, gotLen, gotPath)
	}
	file, err := c.DraftFile(t.Context(), princ, "tdd", "dir/my file.bin")
	if err != nil || len(file.Content) != 16<<20 || file.Path != "dir/my file.bin" || file.Content[0] != 0xff {
		t.Fatalf("16 MiB read: %v, %d bytes at %q", err, len(file.Content), file.Path)
	}
	// raw requests: an encoded slash is one path, one byte over the limit is 413
	put := func(path string, n int) int {
		req, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/skills/tdd/draft/files/"+path, bytes.NewReader(make([]byte, n)))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	if code := put("a%2Fb%20c.txt", 3); code != 200 || gotPath != "a/b c.txt" {
		t.Errorf("encoded path = %d %q", code, gotPath)
	}
	if code := put("big.bin", 16<<20); code != 200 {
		t.Errorf("16 MiB = %d", code)
	}
	if code := put("big.bin", 16<<20+1); code != 413 {
		t.Errorf("16 MiB + 1 = %d, want 413", code)
	}
}

func TestDeletedRoutes(t *testing.T) {
	var gotID skills.SkillID
	var gotIn skills.UndeleteInput
	var err error
	f := &skillstest.Fake{
		DeletedSkillsFunc: func(context.Context, skills.Principal) ([]skills.DeletedSkill, error) {
			return []skills.DeletedSkill{{ID: 4, Name: "tdd"}}, err
		},
		UndeleteSkillFunc: func(_ context.Context, _ skills.Principal, id skills.SkillID, in skills.UndeleteInput) (skills.Draft, error) {
			gotID, gotIn = id, in
			return skills.Draft{}, err
		},
	}
	ts := httptest.NewServer(api.New(api.Options{Service: f, Auth: api.Local(princ)}).Handler())
	defer ts.Close()
	c, _ := client.New(ts.URL, "")
	if l, e := c.DeletedSkills(t.Context(), princ); e != nil || len(l) != 1 || l[0].ID != 4 {
		t.Fatalf("deleted = %v (%v)", l, e)
	}
	if _, e := c.UndeleteSkill(t.Context(), princ, 4, skills.UndeleteInput{Name: "tdd-2", Category: "dev"}); e != nil || gotID != 4 || gotIn != (skills.UndeleteInput{Name: "tdd-2", Category: "dev"}) {
		t.Fatalf("undelete = %v, %d %+v", e, gotID, gotIn)
	}
	err = fmt.Errorf("%w: only an admin can bring back a deleted skill", skills.ErrForbidden)
	resp, _ := http.Post(ts.URL+"/api/v1/deleted/4/restore", "application/json", strings.NewReader("{}"))
	_ = resp.Body.Close()
	if resp.StatusCode != 403 {
		t.Errorf("forbidden = %d, want 403", resp.StatusCode)
	}
	const text = `release cannot be brought back: a skill named "release" exists; give another name`
	err = &named{text, skills.ErrExists}
	_, e := c.UndeleteSkill(t.Context(), princ, 4, skills.UndeleteInput{})
	if !errors.Is(e, skills.ErrExists) || e.Error() != text {
		t.Errorf("name in use = %v, want ErrExists with the C7 text", e)
	}
	resp, _ = http.Post(ts.URL+"/api/v1/deleted/4/restore", "application/json", strings.NewReader("{}"))
	_ = resp.Body.Close()
	if resp.StatusCode != 409 {
		t.Errorf("name in use = %d, want 409", resp.StatusCode)
	}
}

type named struct {
	msg  string
	kind error
}

func (n *named) Error() string        { return n.msg }
func (n *named) Is(target error) bool { return target == n.kind }

func TestJSONBodyLimit(t *testing.T) {
	ts := httptest.NewServer(api.New(api.Options{Service: &skillstest.Fake{}, Auth: api.Local(princ)}).Handler())
	defer ts.Close()
	body := `{"name":"x","markdown":"` + strings.Repeat("a", api.MaxBody) + `"}`
	resp, err := http.Post(ts.URL+"/api/v1/skills", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != 413 {
		t.Errorf("over 2 MiB = %d, want 413", resp.StatusCode)
	}
}
