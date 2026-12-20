package engine_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/skills"
)

func TestClosureOrdersDependenciesFirst(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		mk(t, e, "c", "git", "# C\r\n\r\nLeaf.\r\n")
		publish(t, e, w, "c", 1)
		mk(t, e, "b", "git", "# B\r\n\r\nNeeds [[skill:c]].\r\n")
		publish(t, e, w, "b", 1)
		mk(t, e, "a", "git", "# A\r\n\r\nNeeds [[skill:b]].\r\n")
		publish(t, e, w, "a", 1)
		ok(t, e.SetArtifact(ctx, tenantA, "c", 1, "reg/c@sha256:c", "c"))

		got := must(e.Closure(ctx, reader(), []string{"a"}))
		var names []string
		for _, s := range got.Skills {
			names = append(names, s.Name)
		}
		if !slices.Equal(names, []string{"c", "b", "a"}) {
			t.Fatalf("order = %v", names)
		}
		c, b, a := got.Skills[0], got.Skills[1], got.Skills[2]
		if !a.Requested || b.Requested || c.Requested {
			t.Errorf("requested = %v %v %v", a.Requested, b.Requested, c.Requested)
		}
		if !slices.Equal(b.RequiredBy, []string{"a"}) || !slices.Equal(c.RequiredBy, []string{"b"}) || len(a.RequiredBy) != 0 {
			t.Errorf("required by = %v %v %v", a.RequiredBy, b.RequiredBy, c.RequiredBy)
		}
		if c.Artifact != "reg/c@sha256:c" || c.ArtifactPath != "c" || c.Version != 1 || c.Category != "git" {
			t.Errorf("c = %+v", c)
		}
	})
}

func TestClosureRefusesUnpublishedMember(t *testing.T) {
	defer guard(t)
	onBoth(t, func(t *testing.T, e *engine.Engine) {
		ctx, w := t.Context(), writer()
		mk(t, e, "c", "git", "# C\r\n\r\nLeaf.\r\n")
		mk(t, e, "b", "git", "# B\r\n\r\nNeeds [[skill:c]].\r\n")
		publish(t, e, w, "b", 1)

		_, err := e.Closure(ctx, reader(), []string{"b"})
		var u *skills.UnpublishedDependencyError
		if !errors.As(err, &u) || !slices.Equal(u.Names, []string{"c"}) {
			t.Fatalf("err = %v", err)
		}
		wantErr(t, err, skills.ErrInvalid)
		wantErr(t, errOf(e.Closure(ctx, reader(), []string{"ghost"})), skills.ErrNotFound)
	})
}
