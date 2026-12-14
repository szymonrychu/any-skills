package skillstest_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/skills/skillstest"
)

func TestFakeHasAFuncFieldPerMethod(t *testing.T) {
	svc := reflect.TypeFor[skills.Service]()
	fake := reflect.TypeFor[skillstest.Fake]()
	for i := range svc.NumMethod() {
		name := svc.Method(i).Name
		f, ok := fake.FieldByName(name + "Func")
		if !ok || f.Type.Kind() != reflect.Func || f.Type.NumIn() != svc.Method(i).Type.NumIn() || f.Type.NumOut() != svc.Method(i).Type.NumOut() {
			t.Errorf("no matching %sFunc field", name)
		}
	}
}

func TestFakeCallsTheFuncOrIsNotImplemented(t *testing.T) {
	f := &skillstest.Fake{}
	if _, err := f.Categories(t.Context(), skills.Principal{}); !errors.Is(err, skills.ErrNotImplemented) {
		t.Fatalf("unset: %v", err)
	}
	f.CategoriesFunc = func(context.Context, skills.Principal) ([]skills.Category, error) {
		return []skills.Category{{Name: "git"}}, nil
	}
	got, err := f.Categories(t.Context(), skills.Principal{})
	if err != nil || len(got) != 1 || got[0].Name != "git" {
		t.Fatalf("set: %v %v", got, err)
	}
}
