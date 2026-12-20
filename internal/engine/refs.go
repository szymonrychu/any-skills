package engine

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/szymonrychu/any-skills/internal/skillmd"
	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

func errorsIsNotFound(err error) bool { return errors.Is(err, skills.ErrNotFound) }

// joinAnd joins items with ", " and a last " and ".
func joinAnd(items []string) string {
	if len(items) < 2 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}

// public turns an invalid-input error of skillmd, whose text is written for the
// caller, into a refusal that shows that text. Anything else is returned as it
// is.
func public(err error) error {
	var r *skills.Refusal
	if err == nil || errors.As(err, &r) || !errors.Is(err, skills.ErrInvalid) {
		return err
	}
	return skills.Refused(skills.ErrInvalid, strings.TrimPrefix(err.Error(), skills.ErrInvalid.Error()+": "))
}

// liveNames lists the names of the tenant's live skills; with published only the
// ones that have a published version.
func liveNames(ctx context.Context, tx *store.Tx, t skills.TenantID, published bool) ([]string, error) {
	list, err := tx.ListSkills(ctx, t, store.SkillFilter{PublishedOnly: published})
	if err != nil {
		return nil, err
	}
	names := make([]string, len(list))
	for i, s := range list {
		names[i] = s.Name
	}
	return names, nil
}

// unknownSkill is the refusal for a name that is not a live skill (and, when
// published is set, not a published one) of the tenant.
func unknownSkill(ctx context.Context, tx *store.Tx, t skills.TenantID, name string, published bool) error {
	valid, err := liveNames(ctx, tx, t, published)
	if err != nil {
		return err
	}
	return &skills.UnknownSkillError{Name: name, Valid: valid}
}

// skillNamed returns the live skill called name; with published set only when it
// has a published version, else it is an unknown skill to the caller.
func skillNamed(ctx context.Context, tx *store.Tx, t skills.TenantID, name string, published bool) (store.Skill, error) {
	s, err := tx.SkillByName(ctx, t, name)
	if err == nil && (!published || s.PublishedVersion > 0) {
		return s, nil
	}
	if err != nil && !errorsIsNotFound(err) {
		return store.Skill{}, err
	}
	return store.Skill{}, unknownSkill(ctx, tx, t, name, published)
}

// storedForms turns texts written by a person or an agent into the stored form
// ([[skill:@ID]], C6) and returns the skills each one mentions, in order of
// appearance. Every name must be a live skill of the tenant (UnknownSkillError
// otherwise); the skills are locked against deletion until the transaction ends,
// so a delete that is racing this write either sees the mention or is seen by
// it.
func (e *Engine) storedForms(ctx context.Context, tx *store.Tx, t skills.TenantID, texts []string) ([]string, [][]skills.SkillID, error) {
	refs := make([][]skillmd.Ref, len(texts))
	var names []string
	for i, text := range texts {
		r, err := skillmd.FindUserRefs(text)
		if err != nil {
			return nil, nil, public(err)
		}
		refs[i] = r
		for _, ref := range r {
			if !ref.Tool && !slices.Contains(names, ref.Name) {
				names = append(names, ref.Name)
			}
		}
	}
	ids := map[string]skills.SkillID{}
	var all []skills.SkillID
	for _, name := range names {
		s, err := tx.SkillByName(ctx, t, name)
		if errorsIsNotFound(err) {
			return nil, nil, unknownSkill(ctx, tx, t, name, false)
		}
		if err != nil {
			return nil, nil, err
		}
		ids[name] = s.ID
		all = append(all, s.ID)
	}
	if len(all) > 0 {
		locked, err := tx.LockMentionTargets(ctx, t, all)
		if err != nil {
			return nil, nil, err
		}
		for _, name := range names {
			if !slices.Contains(locked, ids[name]) {
				return nil, nil, unknownSkill(ctx, tx, t, name, false)
			}
		}
	}
	toolIDs, err := liveToolIDs(ctx, tx, refs)
	if err != nil {
		return nil, nil, err
	}
	out := make([]string, len(texts))
	mentions := make([][]skills.SkillID, len(texts))
	for i, text := range texts {
		var err error
		out[i], err = skillmd.ReplaceRefs(text, func(r skillmd.Ref) string {
			if r.Tool {
				return fmt.Sprintf("[[tool:@%d]]", toolIDs[r.ToolServer+"/"+r.ToolName])
			}
			return fmt.Sprintf("[[skill:@%d]]", ids[r.Name])
		})
		if err != nil {
			return nil, nil, public(err)
		}
		for _, r := range refs[i] {
			if !r.Tool && !slices.Contains(mentions[i], ids[r.Name]) {
				mentions[i] = append(mentions[i], ids[r.Name])
			}
		}
	}
	return out, mentions, nil
}

// liveToolIDs maps server/name to the id of the live tool for every tool
// reference in refs; a tool that is not live is an UnknownToolError.
func liveToolIDs(ctx context.Context, tx *store.Tx, refs [][]skillmd.Ref) (map[string]skills.ToolID, error) {
	var wanted []skillmd.Ref
	for _, rs := range refs {
		for _, r := range rs {
			if r.Tool {
				wanted = append(wanted, r)
			}
		}
	}
	if len(wanted) == 0 {
		return nil, nil
	}
	list, err := tx.ListTools(ctx, "", "")
	if err != nil {
		return nil, err
	}
	live := map[string]skills.ToolID{}
	for _, tl := range list {
		if tl.GoneAt.IsZero() {
			live[tl.Server+"/"+tl.Name] = tl.ID
		}
	}
	for _, r := range wanted {
		if _, ok := live[r.ToolServer+"/"+r.ToolName]; ok {
			continue
		}
		var valid []string
		for _, tl := range list {
			if tl.Server == r.ToolServer && tl.GoneAt.IsZero() {
				valid = append(valid, tl.Name)
			}
		}
		return nil, &skills.UnknownToolError{Server: r.ToolServer, Name: r.ToolName, Valid: valid}
	}
	return live, nil
}

// toolIDsOf returns the tools that texts in stored form name, without repeats.
func toolIDsOf(texts ...string) ([]skills.ToolID, error) {
	var ids []skills.ToolID
	for _, text := range texts {
		refs, err := skillmd.FindRefs(text)
		if err != nil {
			return nil, public(err)
		}
		for _, r := range refs {
			if r.Tool && r.ToolID != 0 && !slices.Contains(ids, r.ToolID) {
				ids = append(ids, r.ToolID)
			}
		}
	}
	return ids, nil
}

// syncDraftToolRefs makes the draft tool references of the skill match its cards.
func syncDraftToolRefs(ctx context.Context, tx *store.Tx, t skills.TenantID, skill skills.SkillID) error {
	cards, err := tx.ListCards(ctx, t, skill)
	if err != nil {
		return err
	}
	var texts []string
	for _, c := range cards {
		texts = append(texts, c.Title, c.Body)
		if c.Heading != nil {
			texts = append(texts, *c.Heading)
		}
	}
	ids, err := toolIDsOf(texts...)
	if err != nil {
		return err
	}
	return tx.SetToolRefs(ctx, t, skill, false, ids)
}

// toolsOf finds the tools that texts in stored form refer to.
func toolsOf(ctx context.Context, tx *store.Tx, texts []string) (map[skills.ToolID]store.Tool, error) {
	ids, err := toolIDsOf(texts...)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	list, err := tx.ListTools(ctx, "", "")
	if err != nil {
		return nil, err
	}
	found := map[skills.ToolID]store.Tool{}
	for _, tl := range list {
		if slices.Contains(ids, tl.ID) {
			found[tl.ID] = tl
		}
	}
	return found, nil
}

// toStored is storedForms for one text.
func (e *Engine) toStored(ctx context.Context, tx *store.Tx, t skills.TenantID, text string) (string, []skills.SkillID, error) {
	out, ids, err := e.storedForms(ctx, tx, t, []string{text})
	if err != nil {
		return "", nil, err
	}
	return out[0], ids[0], nil
}

// skillsOf finds the skills (live or deleted) that texts in stored form refer to.
func skillsOf(ctx context.Context, tx *store.Tx, t skills.TenantID, texts []string) (map[skills.SkillID]store.Skill, error) {
	found := map[skills.SkillID]store.Skill{}
	for _, text := range texts {
		refs, err := skillmd.FindRefs(text)
		if err != nil {
			return nil, public(err)
		}
		for _, r := range refs {
			if _, ok := found[r.ID]; ok || r.ID == 0 {
				continue
			}
			s, err := tx.AnySkillByID(ctx, t, r.ID)
			if err != nil && !errorsIsNotFound(err) {
				return nil, err
			}
			found[r.ID] = s // the zero value, with no name, when the skill is not there
		}
	}
	return found, nil
}

// convert rewrites the stored references of texts: to the editing form
// ([[skill:name]], [[tool:server/name]]) or the reading form. In a mermaid fence
// a reference that is not an editing token becomes the bare name, for a label.
func convert(ctx context.Context, tx *store.Tx, t skills.TenantID, texts []string, editing bool) ([]string, error) {
	found, err := skillsOf(ctx, tx, t, texts)
	if err != nil {
		return nil, err
	}
	tools, err := toolsOf(ctx, tx, texts)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(texts))
	for i, text := range texts {
		out[i], err = skillmd.ReplaceRefs(text, func(r skillmd.Ref) string {
			if r.Tool && r.ToolID != 0 {
				return toolText(tools[r.ToolID], editing, r.Mermaid)
			}
			if r.ID == 0 {
				return text[r.Start:r.Stop]
			}
			return skillText(found[r.ID], editing, r.Mermaid)
		})
		if err != nil {
			return nil, public(err)
		}
	}
	return out, nil
}

func skillText(s store.Skill, editing, mermaid bool) string {
	live := s.Name != "" && s.DeletedAt.IsZero()
	switch {
	case editing && live:
		return "[[skill:" + s.Name + "]]"
	case mermaid && s.Name == "":
		return "unknown"
	case mermaid:
		return s.Name
	}
	return plainName(s)
}

func toolText(tl store.Tool, editing, mermaid bool) string {
	switch {
	case tl.Name == "" || !tl.GoneAt.IsZero():
		return goneTool(tl)
	case editing:
		return "[[tool:" + tl.Server + "/" + tl.Name + "]]"
	case mermaid:
		return tl.Name
	}
	return "`" + tl.Name + "` (" + tl.Server + ")"
}

func plainName(s store.Skill) string {
	if s.Name == "" {
		return "`unknown`"
	}
	return "`" + s.Name + "`"
}

// toEditing turns stored texts into the editing form: [[skill:name]] for a live
// skill and the last name in backticks for a deleted one.
func (e *Engine) toEditing(ctx context.Context, tx *store.Tx, t skills.TenantID, texts ...string) ([]string, error) {
	return convert(ctx, tx, t, texts, true)
}

// toPlain turns stored texts into the reading form: the current name, or the last
// one of a deleted skill, in backticks; the reference nodes of mermaid fences
// are shaped as tools and skills.
func (e *Engine) toPlain(ctx context.Context, tx *store.Tx, t skills.TenantID, texts ...string) ([]string, error) {
	styled := make([]string, len(texts))
	for i, text := range texts {
		var err error
		if styled[i], err = skillmd.StyleMermaid(text); err != nil {
			return nil, public(err)
		}
	}
	return convert(ctx, tx, t, styled, false)
}

// editingTool is the editing form of a stored tool reference.
func editingTool(tl store.Tool) string {
	if tl.Name == "" || !tl.GoneAt.IsZero() {
		return goneTool(tl)
	}
	return "[[tool:" + tl.Server + "/" + tl.Name + "]]"
}

func goneTool(tl store.Tool) string {
	if tl.Name == "" {
		return "unknown (gone)"
	}
	return tl.Name + " (gone)"
}

// mentionNames lists the names of the skills a stored text mentions, in order of
// appearance, without repeats.
func mentionNames(found map[skills.SkillID]store.Skill, texts ...string) []string {
	var out []string
	for _, text := range texts {
		refs, _ := skillmd.FindRefs(text)
		for _, r := range refs {
			if n := found[r.ID].Name; r.ID != 0 && n != "" && !slices.Contains(out, n) {
				out = append(out, n)
			}
		}
	}
	return out
}

func errorsIsExists(err error) bool { return errors.Is(err, skills.ErrExists) }

// importLinks resolves what the upstream text of an imported skill mentions:
// the other live skills imported from the same repository, by the name of
// their upstream directory, so a skill picked under another name still counts.
// The zero value, for a skill that is not imported, mentions nothing.
type importLinks struct {
	byDir map[string]skills.SkillID
	self  skills.SkillID
}

// importLinksOf builds the links of the skill self out of the live skills of
// its repository, which are locked against deletion until the transaction ends.
func importLinksOf(ctx context.Context, tx *store.Tx, t skills.TenantID, repo []store.Skill, self skills.SkillID) (importLinks, error) {
	ids := make([]skills.SkillID, len(repo))
	for i, s := range repo {
		ids[i] = s.ID
	}
	live, err := tx.LockMentionTargets(ctx, t, ids)
	if err != nil {
		return importLinks{}, err
	}
	l := importLinks{byDir: map[string]skills.SkillID{}, self: self}
	for _, s := range repo {
		if slices.Contains(live, s.ID) {
			l.byDir[path.Base(s.Source.Path)] = s.ID
		}
	}
	return l, nil
}

func (e *Engine) importLinks(ctx context.Context, tx *store.Tx, t skills.TenantID, s store.Skill) (importLinks, error) {
	if s.Source == nil {
		return importLinks{}, nil
	}
	repo, err := tx.SkillsBySourceRepo(ctx, t, s.Source.Repo)
	if err != nil {
		return importLinks{}, err
	}
	return importLinksOf(ctx, tx, t, repo, s.ID)
}

// in returns the skills text mentions, never the skill itself.
func (l importLinks) in(text string) []skills.SkillID {
	var out []skills.SkillID
	for _, name := range skillmd.FindImportRefs(text) {
		if id, ok := l.byDir[name]; ok && id != l.self && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// union appends to ids the ids of extra that it does not hold.
func union(ids []skills.SkillID, extra ...skills.SkillID) []skills.SkillID {
	for _, id := range extra {
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}
