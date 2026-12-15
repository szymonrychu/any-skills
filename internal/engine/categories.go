package engine

import (
	"context"
	"fmt"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

const categoryNameHelp = "use lowercase letters, digits and single hyphens, 1 to 64 characters"

// invalidf is a refusal of kind ErrInvalid in the wording of skills.Validate.
func invalidf(format string, a ...any) error {
	return skills.Refused(skills.ErrInvalid, skills.ErrInvalid.Error()+": "+fmt.Sprintf(format, a...))
}

func checkCategoryName(name string) error {
	if !skills.ValidName(name) {
		return invalidf("%q is not a category name: %s", name, categoryNameHelp)
	}
	return nil
}

func checkRevision(rev int) error {
	if rev < 1 {
		return invalidf("pass the revision the change is based on (revisions start at 1)")
	}
	return nil
}

func categoryOf(c store.Category) skills.Category {
	return skills.Category{Name: c.Name, Rev: c.Rev, Skills: c.Skills}
}

// staleCategory is the refusal of a change based on an old revision of c.
func staleCategory(c store.Category, got int) error {
	return &skills.StaleError{What: c.Name, Got: got, Now: c.Rev, Text: fmt.Sprintf("name %q", c.Name)}
}

// Categories implements skills.Service.
func (e *Engine) Categories(ctx context.Context, p skills.Principal) ([]skills.Category, error) {
	out := []skills.Category{}
	err := e.read(ctx, p, skills.RoleRead, func(tx *store.Tx) error {
		list, err := tx.ListCategories(ctx, p.TenantID)
		for _, c := range list {
			out = append(out, categoryOf(c))
		}
		return err
	})
	return out, err
}

// CreateCategory implements skills.Service.
func (e *Engine) CreateCategory(ctx context.Context, p skills.Principal, name string) (out skills.Category, err error) {
	err = e.write(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		if err := checkCategoryName(name); err != nil {
			return err
		}
		c, err := e.newCategory(ctx, tx, p, name)
		out = categoryOf(c)
		return err
	})
	return out, err
}

// newCategory adds the category and records it.
func (e *Engine) newCategory(ctx context.Context, tx *store.Tx, p skills.Principal, name string) (store.Category, error) {
	c, err := tx.InsertCategory(ctx, p.TenantID, name)
	if err != nil {
		return c, err
	}
	return c, e.event(ctx, tx, p, nil, "category_created", map[string]any{"name": name})
}

// categoryFor returns the category called name, made when it does not exist.
func (e *Engine) categoryFor(ctx context.Context, tx *store.Tx, p skills.Principal, name string) (store.Category, error) {
	c, err := tx.CategoryByName(ctx, p.TenantID, name)
	if err == nil {
		return c, nil
	}
	if !errorsIsNotFound(err) {
		return c, err
	}
	return e.newCategory(ctx, tx, p, name)
}

// UpdateCategory implements skills.Service.
func (e *Engine) UpdateCategory(ctx context.Context, p skills.Principal, name, newName string, rev int) (out skills.Category, err error) {
	err = e.write(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		for _, check := range []error{checkCategoryName(name), checkCategoryName(newName), checkRevision(rev)} {
			if check != nil {
				return check
			}
		}
		c, err := tx.CategoryByName(ctx, p.TenantID, name)
		if err != nil {
			return err
		}
		if c.Rev != rev {
			return staleCategory(c, rev)
		}
		ok, err := tx.RenameCategory(ctx, p.TenantID, c.ID, rev, newName)
		if err != nil {
			return err
		}
		if !ok {
			// Another writer got in between: report what the category is now.
			now, err := tx.CategoryByID(ctx, p.TenantID, c.ID)
			if err != nil {
				return err
			}
			return staleCategory(now, rev)
		}
		if err := e.event(ctx, tx, p, nil, "category_renamed", map[string]any{"from": name, "to": newName, "rev": rev + 1}); err != nil {
			return err
		}
		c, err = tx.CategoryByID(ctx, p.TenantID, c.ID)
		out = categoryOf(c)
		return err
	})
	return out, err
}

// DeleteCategory implements skills.Service.
func (e *Engine) DeleteCategory(ctx context.Context, p skills.Principal, name string, rev int) error {
	return e.write(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		if err := checkCategoryName(name); err != nil {
			return err
		}
		if err := checkRevision(rev); err != nil {
			return err
		}
		c, err := tx.CategoryByName(ctx, p.TenantID, name)
		if err != nil {
			return err
		}
		if c.Rev != rev {
			return staleCategory(c, rev)
		}
		ok, err := tx.DeleteCategory(ctx, p.TenantID, c.ID, rev)
		if err != nil {
			return err
		}
		if !ok {
			return e.categoryRefusal(ctx, tx, p, c, rev)
		}
		return e.event(ctx, tx, p, nil, "category_deleted", map[string]any{"name": name, "rev": rev})
	})
}

// categoryRefusal says why the category could not be deleted: skills hold it, or
// it changed in the meantime.
func (e *Engine) categoryRefusal(ctx context.Context, tx *store.Tx, p skills.Principal, c store.Category, rev int) error {
	held, err := tx.ListSkills(ctx, p.TenantID, store.SkillFilter{Category: c.Name})
	if err != nil {
		return err
	}
	if len(held) == 0 {
		now, err := tx.CategoryByID(ctx, p.TenantID, c.ID)
		if err != nil {
			return err
		}
		return staleCategory(now, rev)
	}
	names := make([]string, len(held))
	for i, s := range held {
		names[i] = s.Name
	}
	return skills.Refused(skills.ErrConflict, fmt.Sprintf("%s cannot be deleted: it holds %s", c.Name, joinAnd(names)))
}
