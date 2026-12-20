package engine

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/pmezard/go-difflib/difflib"

	"github.com/szymonrychu/any-skills/internal/check"
	"github.com/szymonrychu/any-skills/internal/skillmd"
	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

// findings runs the publish check (C10) over the draft: SKILL.md in editing form,
// the description, the trigger line and every supporting file, valid UTF-8 or not.
func (e *Engine) findings(ctx context.Context, tx *store.Tx, t skills.TenantID, s store.Skill, text string, files []store.FileRef) ([]skills.Finding, error) {
	out := []skills.Finding{}
	out = append(out, check.Scan(skillFile, []byte(text))...)
	out = append(out, check.Scan("description", []byte(s.Description))...)
	out = append(out, check.Scan("trigger", []byte(s.Trigger))...)
	for _, f := range files {
		content, err := tx.GetBlob(ctx, t, f.SHA256)
		if err != nil {
			return nil, err
		}
		out = append(out, check.Scan(f.Path, content)...)
	}
	return out, nil
}

func versionOf(name string, v store.Version) skills.Version {
	out := skills.Version{Skill: name, Version: v.Version, Note: v.Note, By: byOf(v.Actor, v.ActorName, v.Agent), At: v.At, Override: v.Override, Artifact: v.Artifact, ArtifactPath: v.ArtifactPath}
	if v.Source != nil {
		out.Source = &skills.Source{Repo: v.Source.Repo, Path: v.Source.Path, Version: v.Source.Version, SHA: v.Source.SHA, Modified: v.SourceModified}
	}
	return out
}

// sameAsVersion reports whether the draft (header, body, trigger line and files)
// is what version v holds; the name in the header does not count.
func sameAsVersion(s store.Skill, body string, files []store.FileRef, v store.Version, vfiles []store.FileRef) bool {
	h, err := skillmd.ReadHeader(v.Header)
	if err != nil {
		return false
	}
	return h.WithName(s.Name) == s.Header && v.Body == body && v.Trigger == s.Trigger && v.Description == s.Description && sameFiles(files, vfiles)
}

// publishTx publishes the draft of the locked skill s as its next version, in the
// transaction of the caller, and updates s. The published text is exactly the
// compiled draft. A draft that equals the published version gives that version
// back and changes nothing. The caller has checked the draft revision and, for
// admin says whether the caller holds the admin role of the tenant; Override
// without it is refused here, so no caller can skip the gate.
func (e *Engine) publishTx(ctx context.Context, tx *store.Tx, p skills.Principal, s *store.Skill, in skills.PublishInput, admin bool) (skills.Version, error) {
	if in.Override && p.AgentClient {
		return skills.Version{}, skills.Refused(skills.ErrForbidden, "publishing over the check is done by an admin in the web UI")
	}
	if in.Override && !admin {
		return skills.Version{}, skills.Refused(skills.ErrForbidden, "only an admin can publish over the check")
	}
	t := p.TenantID
	doc, _, err := e.loadDoc(ctx, tx, t, *s)
	if err != nil {
		return skills.Version{}, err
	}
	text := doc.Compile()
	if !strings.HasPrefix(text, s.Header) {
		return skills.Version{}, fmt.Errorf("skill %d: compiled text does not start with its header", s.ID)
	}
	body := strings.TrimPrefix(text, s.Header)
	files, err := tx.ListDraftFiles(ctx, t, s.ID)
	if err != nil {
		return skills.Version{}, err
	}
	if s.PublishedVersion > 0 {
		cur, err := tx.GetVersion(ctx, t, s.ID, s.PublishedVersion)
		if err != nil {
			return skills.Version{}, err
		}
		vfiles, err := tx.VersionFiles(ctx, t, s.ID, cur.Version)
		if err != nil {
			return skills.Version{}, err
		}
		if sameAsVersion(*s, body, files, cur, vfiles) {
			if s.Changed {
				s.Changed = false
				if err := tx.UpdateSkillRow(ctx, t, *s); err != nil {
					return skills.Version{}, err
				}
			}
			return versionOf(s.Name, cur), nil
		}
	}
	if strings.TrimSpace(s.Description) == "" {
		return skills.Version{}, invalidf("not published: %s has no description; give it one first", s.Name)
	}
	if err := refuseGoneTools(ctx, tx, body); err != nil {
		return skills.Version{}, err
	}
	editing, err := e.editingText(ctx, tx, t, doc)
	if err != nil {
		return skills.Version{}, err
	}
	found, err := e.findings(ctx, tx, t, *s, editing, files)
	if err != nil {
		return skills.Version{}, err
	}
	override := false
	if len(found) > 0 {
		if !in.Override {
			return skills.Version{}, &skills.CheckError{Findings: found}
		}
		override = true
	}
	v := store.Version{Skill: s.ID, Version: s.PublishedVersion + 1, Name: s.Name, Category: s.Category, Description: s.Description, Trigger: s.Trigger,
		Header: s.Header, Body: body, ManualOnly: s.ManualOnly, Note: in.Note, Override: override,
		Actor: p.Subject, ActorName: p.Name, Agent: p.Agent}
	if s.Source != nil {
		src := *s.Source
		v.Source = &src
		v.SourceModified = doc.Digest(digestFiles(files)) != s.Source.Digest
	}
	if err := tx.InsertVersion(ctx, t, v, files); err != nil {
		return skills.Version{}, err
	}
	refs, err := skillmd.FindRefs(body)
	if err != nil {
		return skills.Version{}, public(err)
	}
	var ids []skills.SkillID
	for _, r := range refs {
		if r.ID != 0 {
			ids = append(ids, r.ID)
		}
	}
	live, err := tx.LockMentionTargets(ctx, t, ids)
	if err != nil {
		return skills.Version{}, err
	}
	links, err := e.importLinks(ctx, tx, t, *s)
	if err != nil {
		return skills.Version{}, err
	}
	if err := tx.SetPublishedMentions(ctx, t, s.ID, union(live, links.in(body)...)); err != nil {
		return skills.Version{}, err
	}
	toolIDs, err := toolIDsOf(body)
	if err != nil {
		return skills.Version{}, err
	}
	if err := tx.SetToolRefs(ctx, t, s.ID, true, toolIDs); err != nil {
		return skills.Version{}, err
	}
	s.PublishedVersion, s.Changed = v.Version, false
	if err := tx.UpdateSkillRow(ctx, t, *s); err != nil {
		return skills.Version{}, err
	}
	if err := e.event(ctx, tx, p, &s.ID, "published", map[string]any{"name": s.Name, "version": v.Version, "override": override}); err != nil {
		return skills.Version{}, err
	}
	got, err := tx.GetVersion(ctx, t, s.ID, v.Version)
	if err != nil {
		return skills.Version{}, err
	}
	return versionOf(s.Name, got), nil
}

// Publish implements skills.Service. Publishing over a failed check needs an
// admin.
func (e *Engine) Publish(ctx context.Context, p skills.Principal, name string, in skills.PublishInput) (out skills.Version, err error) {
	err = e.write(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		if err := in.Validate(); err != nil {
			return err
		}
		t := p.TenantID
		s, err := e.lockedSkill(ctx, tx, t, name)
		if err != nil {
			return err
		}
		if s.DraftRev != in.DraftRev {
			return e.draftStale(ctx, tx, t, s, in.DraftRev)
		}
		out, err = e.publishTx(ctx, tx, p, &s, in, !p.AgentClient && e.access(t).Allows(p, skills.RoleAdmin))
		return err
	})
	return out, err
}

// PutSkill implements skills.Service: creates the skill or replaces the text of
// its draft, keeps its files, and publishes.
func (e *Engine) PutSkill(ctx context.Context, p skills.Principal, in skills.PutInput) (out skills.Version, err error) {
	err = e.write(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		if err := in.Validate(); err != nil {
			return err
		}
		t := p.TenantID
		s, err := tx.SkillByName(ctx, t, in.Name)
		if err != nil && !errorsIsNotFound(err) {
			return err
		}
		if errorsIsNotFound(err) {
			s, err = e.putNew(ctx, tx, p, in)
		} else {
			s, err = e.putExisting(ctx, tx, p, in)
		}
		if err != nil {
			return err
		}
		out, err = e.publishTx(ctx, tx, p, &s, skills.PublishInput{DraftRev: s.DraftRev, Note: in.Note}, false)
		return err
	})
	return out, err
}

func (e *Engine) putNew(ctx context.Context, tx *store.Tx, p skills.Principal, in skills.PutInput) (store.Skill, error) {
	t := p.TenantID
	switch {
	case in.Category == "":
		return store.Skill{}, invalidf("give a category: %s is a new skill", in.Name)
	case in.Description == "":
		return store.Skill{}, invalidf("give a description: %s is a new skill", in.Name)
	}
	cat, err := e.categoryFor(ctx, tx, p, in.Category)
	if err != nil {
		return store.Skill{}, err
	}
	s, err := tx.InsertSkill(ctx, t, store.Skill{Name: in.Name, Description: in.Description, Trigger: in.Trigger, CategoryID: cat.ID, CreatedBy: p.By()})
	if errorsIsExists(err) {
		return store.Skill{}, nameInUse(in.Name)
	}
	if err != nil {
		return store.Skill{}, err
	}
	if err := e.fillDraft(ctx, tx, t, &s, in.Markdown); err != nil {
		return store.Skill{}, err
	}
	if err := tx.UpdateSkillRow(ctx, t, s); err != nil {
		return store.Skill{}, err
	}
	if err := e.event(ctx, tx, p, &s.ID, "skill_created", map[string]any{"name": s.Name, "category": cat.Name}); err != nil {
		return store.Skill{}, err
	}
	return tx.SkillByID(ctx, t, s.ID)
}

func (e *Engine) putExisting(ctx context.Context, tx *store.Tx, p skills.Principal, in skills.PutInput) (store.Skill, error) {
	t := p.TenantID
	s, err := e.editableSkill(ctx, tx, t, in.Name)
	if err != nil {
		return store.Skill{}, err
	}
	if in.DraftRev == 0 {
		return store.Skill{}, skills.Refused(skills.ErrConflict, in.Name+" exists: pass draft_rev (now "+strconv.Itoa(s.DraftRev)+") to replace its draft")
	}
	if in.DraftRev != s.DraftRev {
		return store.Skill{}, e.draftStale(ctx, tx, t, s, in.DraftRev)
	}
	fields := false
	if in.Description != "" && in.Description != s.Description {
		s.Description, fields = in.Description, true
	}
	if in.Trigger != "" && in.Trigger != s.Trigger {
		s.Trigger, fields = in.Trigger, true
	}
	if in.Category != "" && in.Category != s.Category {
		cat, err := e.categoryFor(ctx, tx, p, in.Category)
		if err != nil {
			return store.Skill{}, err
		}
		s.CategoryID, s.Category, fields = cat.ID, cat.Name, true
	}
	if err := e.fillDraft(ctx, tx, t, &s, in.Markdown); err != nil {
		return store.Skill{}, err
	}
	if fields {
		s.Rev++
	}
	s.DraftRev++
	s.Changed = true
	if err := tx.UpdateSkillRow(ctx, t, s); err != nil {
		return store.Skill{}, err
	}
	if fields {
		if err := e.event(ctx, tx, p, &s.ID, "skill_updated", map[string]any{"name": s.Name, "rev": s.Rev, "category": s.Category}); err != nil {
			return store.Skill{}, err
		}
	}
	return s, nil
}

// Changes implements skills.Service: what publishing the draft now would change.
func (e *Engine) Changes(ctx context.Context, p skills.Principal, name string) (out skills.Changes, err error) {
	err = e.read(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		t := p.TenantID
		s, err := skillNamed(ctx, tx, t, name, false)
		if err != nil {
			return err
		}
		doc, _, err := e.loadDoc(ctx, tx, t, s)
		if err != nil {
			return err
		}
		draft, err := e.editingText(ctx, tx, t, doc)
		if err != nil {
			return err
		}
		files, err := tx.ListDraftFiles(ctx, t, s.ID)
		if err != nil {
			return err
		}
		out = skills.Changes{Version: s.PublishedVersion, Added: []string{}, Removed: []string{}, Edited: []string{},
			Fields: []skills.FieldChange{}, Unpublished: []string{}}
		published, pubDesc, pubTrigger := "", "", ""
		var vfiles []store.FileRef
		if s.PublishedVersion > 0 {
			v, err := tx.GetVersion(ctx, t, s.ID, s.PublishedVersion)
			if err != nil {
				return err
			}
			h, err := skillmd.ReadHeader(v.Header)
			if err != nil {
				return public(err)
			}
			ed, err := e.toEditing(ctx, tx, t, v.Body)
			if err != nil {
				return err
			}
			published, pubDesc, pubTrigger = h.WithName(s.Name)+ed[0], v.Description, v.Trigger
			if vfiles, err = tx.VersionFiles(ctx, t, s.ID, v.Version); err != nil {
				return err
			}
		}
		if published != draft {
			out.Diff, err = difflib.GetUnifiedDiffString(difflib.UnifiedDiff{
				A: difflib.SplitLines(published), B: difflib.SplitLines(draft),
				FromFile: "published", ToFile: "draft", Context: 3})
			if err != nil {
				return err
			}
		}
		old := map[string]store.FileRef{}
		for _, f := range vfiles {
			old[f.Path] = f
		}
		for _, f := range files {
			o, had := old[f.Path]
			switch {
			case !had:
				out.Added = append(out.Added, f.Path)
			case o.SHA256 != f.SHA256 || o.Executable != f.Executable:
				out.Edited = append(out.Edited, f.Path)
			}
			delete(old, f.Path)
		}
		for _, f := range vfiles {
			if _, gone := old[f.Path]; gone {
				out.Removed = append(out.Removed, f.Path)
			}
		}
		if s.PublishedVersion == 0 || pubDesc != s.Description {
			out.Fields = append(out.Fields, skills.FieldChange{Field: "description", From: pubDesc, To: s.Description})
		}
		if pubTrigger != s.Trigger {
			out.Fields = append(out.Fields, skills.FieldChange{Field: "trigger", From: pubTrigger, To: s.Trigger})
		}
		if out.Findings, err = e.findings(ctx, tx, t, s, draft, files); err != nil {
			return err
		}
		cards, err := tx.ListCards(ctx, t, s.ID)
		if err != nil {
			return err
		}
		texts := make([]string, 0, 2*len(cards))
		for _, c := range cards {
			texts = append(texts, c.Title, c.Body)
		}
		found, err := skillsOf(ctx, tx, t, texts)
		if err != nil {
			return err
		}
		for _, m := range mentionNames(found, texts...) {
			if m == s.Name {
				continue
			}
			target, err := tx.SkillByName(ctx, t, m)
			if errorsIsNotFound(err) {
				continue
			}
			if err != nil {
				return err
			}
			if target.PublishedVersion == 0 {
				out.Unpublished = append(out.Unpublished, m)
			}
		}
		slices.Sort(out.Unpublished)
		return nil
	})
	return out, err
}
