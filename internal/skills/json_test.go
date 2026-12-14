package skills

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

// wireTypes collects every type of this package that Service takes or returns,
// the typed errors and everything reachable from them.
func wireTypes() map[reflect.Type]bool {
	seen := map[reflect.Type]bool{}
	var walk func(reflect.Type)
	walk = func(t reflect.Type) {
		switch t.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array:
			walk(t.Elem())
		case reflect.Struct:
			if t.PkgPath() != reflect.TypeFor[Principal]().PkgPath() || seen[t] {
				return
			}
			seen[t] = true
			for f := range t.Fields() {
				if f.IsExported() {
					walk(f.Type)
				}
			}
		}
	}
	svc := reflect.TypeFor[Service]()
	for m := range svc.Methods() {
		for i := range m.Type.NumIn() {
			walk(m.Type.In(i))
		}
		for i := range m.Type.NumOut() {
			walk(m.Type.Out(i))
		}
	}
	for _, e := range []any{MentionedError{}, StaleError{}, UnknownSkillError{}, CheckError{}, Whoami{}} {
		walk(reflect.TypeOf(e))
	}
	return seen
}

var timeType = reflect.TypeFor[time.Time]()

// fill sets v and everything in it to non-zero values; n varies them. Slices
// nest at most a few levels.
func fill(v reflect.Value, n *int, depth int) {
	*n++
	switch v.Kind() {
	case reflect.String:
		v.SetString("s" + strings.Repeat("x", *n%5))
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(int64(*n) + 1)
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		fill(v.Elem(), n, depth+1)
	case reflect.Slice:
		if v.Type().Elem().Kind() == reflect.Uint8 {
			if v.Type() == reflect.TypeFor[json.RawMessage]() {
				v.SetBytes([]byte(`{"a":1}`))
			} else {
				v.SetBytes([]byte{0, 1, 0xff})
			}
			return
		}
		if depth > 6 { // recursive types such as CardNode.Children
			return
		}
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		fill(v.Index(0), n, depth+1)
	case reflect.Struct:
		if v.Type() == timeType {
			v.Set(reflect.ValueOf(time.Date(2026, 12, 15, 10, 0, *n, 0, time.UTC)))
			return
		}
		for i := range v.NumField() {
			if f := v.Type().Field(i); f.IsExported() && f.Tag.Get("json") != "-" {
				fill(v.Field(i), n, depth+1)
			}
		}
	}
}

func TestEveryWireFieldHasAJSONTag(t *testing.T) {
	types := wireTypes()
	if len(types) < 40 {
		t.Fatalf("only %d types reached: the walk is broken", len(types))
	}
	for typ := range types {
		for f := range typ.Fields() {
			if !f.IsExported() {
				continue
			}
			if _, ok := f.Tag.Lookup("json"); !ok {
				t.Errorf("%s.%s has no json tag", typ.Name(), f.Name)
			}
		}
	}
}

func TestWireTypesSurviveJSON(t *testing.T) {
	for typ := range wireTypes() {
		t.Run(typ.Name(), func(t *testing.T) {
			in := reflect.New(typ)
			n := 0
			fill(in.Elem(), &n, 0)
			data, err := json.Marshal(in.Interface())
			if err != nil {
				t.Fatal(err)
			}
			out := reflect.New(typ)
			if err := json.Unmarshal(data, out.Interface()); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(in.Interface(), out.Interface()) {
				t.Errorf("changed by JSON:\n in  %+v\n out %+v\n json %s", in.Elem(), out.Elem(), data)
			}
		})
	}
}

func TestJSONNames(t *testing.T) {
	check := func(v any, keys ...string) {
		t.Helper()
		data, _ := json.Marshal(v)
		var m map[string]json.RawMessage
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatal(err)
		}
		for _, k := range keys {
			if _, ok := m[k]; !ok {
				t.Errorf("%T: no key %q in %s", v, k, data)
			}
		}
	}
	check(SkillSummary{}, "name", "description", "trigger", "category", "version", "manual_only", "published_by")
	check(Draft{}, "name", "rev", "draft_rev", "header", "cards", "files", "mentions", "mentioned_by", "trigger")
	check(SkillDoc{}, "markdown", "files", "mentions", "note", "name")
	check(File{}, "path", "size", "executable", "content")
	check(PutInput{}, "name", "markdown", "draft_rev", "note")
	check(RepoImportInput{}, "repo", "version", "sha", "skills", "publish")
	check(Source{Repo: "o/r", SHA: "abc", Path: "p"}, "repo", "path", "version", "sha", "modified", "url")
	if data, _ := json.Marshal(SkillSummary{}); strings.Contains(string(data), `"source"`) {
		t.Errorf("an absent source is written: %s", data)
	}
	data, _ := json.Marshal(Source{Repo: "o/r", SHA: "abc", Path: "p"})
	if !strings.Contains(string(data), `"url":"https://github.com/o/r/tree/abc/p"`) {
		t.Errorf("source json: %s", data)
	}
}

func TestSubjectErrorKeepsItsKindThroughJSON(t *testing.T) {
	for _, tc := range []struct {
		err  error
		kind string
	}{{NotFound("skill x"), "not_found"}, {Exists("skill y"), "exists"}} {
		data, err := json.Marshal(tc.err)
		if err != nil || !strings.Contains(string(data), `"kind":"`+tc.kind+`"`) {
			t.Fatalf("%s (%v)", data, err)
		}
		var got SubjectError
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatal(err)
		}
		sentinel := ErrNotFound
		if tc.kind == "exists" {
			sentinel = ErrExists
		}
		if !errors.Is(&got, sentinel) || got.Error() != tc.err.Error() {
			t.Errorf("decoded %q, is %v: %v", got.Error(), sentinel, errors.Is(&got, sentinel))
		}
	}
}

func TestSubjectErrorWithoutSentinelIsSafe(t *testing.T) {
	if got := (&SubjectError{Subject: "skill x"}).Error(); got != "skill x" {
		t.Errorf("Error() = %q", got)
	}
	var e SubjectError
	if err := json.Unmarshal([]byte(`{"kind":"other","subject":"s"}`), &e); err != nil || e.Error() != "s" || e.Unwrap() != nil {
		t.Errorf("decoded %v (%v)", e, err)
	}
}

func TestSourceURLEscapesSegments(t *testing.T) {
	got := Source{Repo: "o/r", SHA: "abc", Path: "my skills/a#b?c%d"}.URL()
	if want := "https://github.com/o/r/tree/abc/my%20skills/a%23b%3Fc%25d"; got != want {
		t.Errorf("URL() = %q, want %q", got, want)
	}
}

func TestZeroPublishedAtIsLeftOut(t *testing.T) {
	if data, _ := json.Marshal(SkillSummary{}); strings.Contains(string(data), "published_at") {
		t.Errorf("zero time written: %s", data)
	}
}
