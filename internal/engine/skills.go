package engine

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/szymonrychu/any-skills/internal/skillmd"
	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

// Limits of the calls that return lists.
const (
	searchDefault  = 20
	searchMax      = 100
	searchMaxText  = 256
	historyDefault = 100
	historyMax     = 500
)

func nameInUse(name string) error {
	return skills.Refused(skills.ErrExists, fmt.Sprintf("a skill named %q already exists", name))
}

// staleSkill is the refusal of a change based on an old revision of s.
func staleSkill(s store.Skill, got int) error {
	return &skills.StaleError{What: s.Name, Got: got, Now: s.Rev,
		Text: fmt.Sprintf("name %q, category %q, trigger %q, description %q", s.Name, s.Category, s.Trigger, s.Description)}
}

// summaryOf is the list form of s. With published set (and a published version)
// the description, trigger line and manual-only flag are those of the published
// version, which is all a reader may see; otherwise those of the draft.
func summaryOf(ctx context.Context, tx *store.Tx, t skills.TenantID, s store.Skill, published bool) (skills.SkillSummary, error) {
	out := skills.SkillSummary{
		Name: s.Name, Description: s.Description, Trigger: s.Trigger, Category: s.Category,
		Version: s.PublishedVersion, Changed: s.Changed, ManualOnly: s.ManualOnly,
	}
	if s.PublishedVersion > 0 {
		out.PublishedAt = s.PublishedAt
		out.PublishedBy = byOf(s.PublishedActor, s.PublishedActorName, s.PublishedAgent)
		if out.Artifact = s.PublishedArtifact; out.Artifact != "" {
			out.ArtifactPath = s.Name
		}
		if published {
			v, err := tx.GetVersion(ctx, t, s.ID, s.PublishedVersion)
			if err != nil {
				return out, err
			}
			out.Description, out.Trigger, out.ManualOnly = v.Description, v.Trigger, v.ManualOnly
		}
	}
	if s.Source != nil {
		out.Source = &skills.Source{Repo: s.Source.Repo, Path: s.Source.Path, Version: s.Source.Version, SHA: s.Source.SHA, Modified: s.SourceModified}
	}
	return out, nil
}

func summariesOf(ctx context.Context, tx *store.Tx, t skills.TenantID, list []store.Skill, published bool) ([]skills.SkillSummary, error) {
	out := make([]skills.SkillSummary, 0, len(list))
	for _, s := range list {
		sm, err := summaryOf(ctx, tx, t, s, published)
		if err != nil {
			return nil, err
		}
		out = append(out, sm)
	}
	return out, nil
}

// Skills implements skills.Service.
func (e *Engine) Skills(ctx context.Context, p skills.Principal, f skills.SkillFilter) (out []skills.SkillSummary, err error) {
	role := skills.RoleRead
	if f.Drafts {
		role = skills.RoleWrite
	}
	err = e.read(ctx, p, role, func(tx *store.Tx) error {
		if err := f.Validate(); err != nil {
			return err
		}
		list, err := tx.ListSkills(ctx, p.TenantID, store.SkillFilter{Category: f.Category, PublishedOnly: !f.Drafts})
		if err != nil {
			return err
		}
		out, err = summariesOf(ctx, tx, p.TenantID, list, !f.Drafts)
		return err
	})
	return out, err
}

// SearchSkills implements skills.Service. A search finds what a reader would
// read: the name, the published description, trigger line and text, where a
// mention is the name of the skill in backticks. A reader sees published skills
// only, a writer every live skill by name.
func (e *Engine) SearchSkills(ctx context.Context, p skills.Principal, query string, limit int) (out []skills.SkillSummary, err error) {
	err = e.read(ctx, p, skills.RoleRead, func(tx *store.Tx) error {
		query = strings.TrimSpace(query)
		switch {
		case limit < 0:
			return invalidf("the limit cannot be negative")
		case query == "":
			return invalidf("give something to search for")
		case len([]rune(query)) > searchMaxText:
			return invalidf("the search text is over %d characters", searchMaxText)
		}
		limit = min(max(limit, 0), searchMax)
		if limit == 0 {
			limit = searchDefault
		}
		writer := e.access(p.TenantID).Allows(p, skills.RoleWrite)
		t := p.TenantID
		// Four queries find the candidates, whatever their number; only a
		// candidate that does not match by name is read further, and only until
		// the limit is reached.
		found, err := tx.SearchSkills(ctx, t, query, 0, !writer)
		if err != nil {
			return err
		}
		q := strings.ToLower(query)
		all, err := tx.ListSkills(ctx, t, store.SkillFilter{PublishedOnly: !writer})
		if err != nil {
			return err
		}
		byName := map[string]store.Skill{}
		for _, s := range all {
			byName[s.Name] = s
		}
		// The store searches the stored text, where a mention is [[skill:@12]]. A
		// skill whose published text mentions a skill the query names is found
		// through the mention graph.
		_, edges, err := tx.GraphRows(ctx, t, false)
		if err != nil {
			return err
		}
		byNameMatch := map[string]bool{}
		cands := map[string]bool{}
		for _, s := range all {
			if strings.Contains(strings.ToLower(s.Name), q) {
				byNameMatch[s.Name], cands[s.Name] = true, true
			}
		}
		for _, s := range found {
			cands[s.Name] = true
		}
		for _, ed := range edges {
			if strings.Contains(strings.ToLower(ed.To), q) {
				cands[ed.From] = true
			}
		}
		order := slices.Sorted(maps.Keys(cands))
		var hits []store.Skill
		for _, name := range order {
			s, live := byName[name]
			if !live || len(hits) >= limit {
				continue
			}
			if !byNameMatch[name] {
				ok, err := e.matches(ctx, tx, t, s, q)
				if err != nil {
					return err
				}
				if !ok {
					continue
				}
			}
			hits = append(hits, s)
		}
		out = make([]skills.SkillSummary, 0, len(hits))
		for _, s := range hits {
			sm, err := summaryOf(ctx, tx, t, s, s.PublishedVersion > 0)
			if err != nil {
				return err
			}
			out = append(out, sm)
		}
		return nil
	})
	return out, err
}

// matches reports whether q (lower case) is in the name of s or in the published
// description, trigger line or text of s as it reads.
func (e *Engine) matches(ctx context.Context, tx *store.Tx, t skills.TenantID, s store.Skill, q string) (bool, error) {
	if strings.Contains(strings.ToLower(s.Name), q) {
		return true, nil
	}
	if s.PublishedVersion == 0 {
		return false, nil
	}
	v, err := tx.GetVersion(ctx, t, s.ID, s.PublishedVersion)
	if err != nil {
		return false, err
	}
	for _, text := range []string{v.Description, v.Trigger} {
		if strings.Contains(strings.ToLower(text), q) {
			return true, nil
		}
	}
	plain, err := e.toPlain(ctx, tx, t, v.Body)
	if err != nil {
		return false, err
	}
	return strings.Contains(strings.ToLower(plain[0]), q), nil
}

// CreateSkill implements skills.Service. A category that does not exist is made.
func (e *Engine) CreateSkill(ctx context.Context, p skills.Principal, in skills.SkillInput) (out skills.Draft, err error) {
	err = e.write(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		if err := in.Validate(); err != nil {
			return err
		}
		t := p.TenantID
		if _, err := tx.SkillByName(ctx, t, in.Name); err == nil {
			return nameInUse(in.Name)
		} else if !errorsIsNotFound(err) {
			return err
		}
		cat, err := e.existingCategory(ctx, tx, t, in.Category)
		if err != nil {
			return err
		}
		s, err := tx.InsertSkill(ctx, t, store.Skill{Name: in.Name, Description: in.Description, Trigger: in.Trigger,
			CategoryID: cat.ID, CreatedBy: p.By()})
		if errorsIsExists(err) {
			return nameInUse(in.Name)
		}
		if err != nil {
			return err
		}
		if err := e.fillDraft(ctx, tx, t, &s, in.Markdown); err != nil {
			// The new skill is there while its text is read, so that it may mention
			// itself; it is not one of the names the caller could have meant.
			var unknown *skills.UnknownSkillError
			if errors.As(err, &unknown) {
				unknown.Valid = slices.DeleteFunc(unknown.Valid, func(n string) bool { return n == s.Name })
			}
			return err
		}
		if err := tx.UpdateSkillRow(ctx, t, s); err != nil {
			return err
		}
		if err := e.event(ctx, tx, p, &s.ID, "skill_created", map[string]any{"name": s.Name, "category": cat.Name}); err != nil {
			return err
		}
		out, err = e.draftOf(ctx, tx, t, s.ID)
		return err
	})
	return out, err
}

// UpdateSkill implements skills.Service. The name and the category change at
// once for everybody; the description and the trigger line belong to the draft.
func (e *Engine) UpdateSkill(ctx context.Context, p skills.Principal, name string, in skills.SkillPatch) (out skills.Draft, err error) {
	err = e.write(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		if err := in.Validate(); err != nil {
			return err
		}
		t := p.TenantID
		s, err := e.editableSkill(ctx, tx, t, name)
		if err != nil {
			return err
		}
		if s.Rev != in.Rev {
			return staleSkill(s, in.Rev)
		}
		old := s
		draft := false
		if in.Name != nil && *in.Name != s.Name {
			if _, err := tx.SkillByName(ctx, t, *in.Name); err == nil {
				return nameInUse(*in.Name)
			} else if !errorsIsNotFound(err) {
				return err
			}
			h, err := skillmd.ReadHeader(s.Header)
			if err != nil {
				return public(err)
			}
			s.Name, s.Header = *in.Name, h.WithName(*in.Name)
		}
		if in.Description != nil && *in.Description != s.Description {
			h, err := skillmd.ReadHeader(s.Header)
			if err != nil {
				return public(err)
			}
			s.Description, s.Header = *in.Description, h.WithDescription(*in.Description)
			draft = true
		}
		if in.Trigger != nil && *in.Trigger != s.Trigger {
			s.Trigger, draft = *in.Trigger, true
		}
		if in.Category != nil && *in.Category != s.Category {
			cat, err := e.existingCategory(ctx, tx, t, *in.Category)
			if err != nil {
				return err
			}
			s.CategoryID, s.Category = cat.ID, cat.Name
		}
		s.Rev++
		if draft {
			s.DraftRev++
			s.Changed = true
		}
		if err := tx.UpdateSkillRow(ctx, t, s); err != nil {
			if errorsIsExists(err) {
				return nameInUse(s.Name)
			}
			return err
		}
		if s.CategoryID != old.CategoryID || s.Name != old.Name {
			if err := tx.ClearCategoryArtifacts(ctx, t, old.CategoryID, s.ID); err != nil {
				return err
			}
		}
		if s.Name != old.Name {
			if err := e.event(ctx, tx, p, &s.ID, "skill_renamed", map[string]any{"from": old.Name, "to": s.Name, "rev": s.Rev}); err != nil {
				return err
			}
		}
		if s.Name == old.Name || draft || s.Category != old.Category {
			if err := e.event(ctx, tx, p, &s.ID, "skill_updated", map[string]any{"name": s.Name, "rev": s.Rev, "category": s.Category,
				"description": s.Description != old.Description, "trigger": s.Trigger != old.Trigger}); err != nil {
				return err
			}
		}
		out, err = e.draftOf(ctx, tx, t, s.ID)
		return err
	})
	return out, err
}

// lockedSkill returns the live skill called name, locked against other writers
// of it.
func (e *Engine) lockedSkill(ctx context.Context, tx *store.Tx, t skills.TenantID, name string) (store.Skill, error) {
	s, err := skillNamed(ctx, tx, t, name, false)
	if err != nil {
		return s, err
	}
	locked, err := tx.LockSkill(ctx, t, s.ID)
	if errorsIsNotFound(err) {
		return s, unknownSkill(ctx, tx, t, name, false)
	}
	return locked, err
}

// editableSkill is lockedSkill for a change of the draft: a skill that was
// imported changes only by importing again.
func (e *Engine) editableSkill(ctx context.Context, tx *store.Tx, t skills.TenantID, name string) (store.Skill, error) {
	s, err := e.lockedSkill(ctx, tx, t, name)
	if err != nil {
		return s, err
	}
	return s, readOnlyImport(s)
}

func readOnlyImport(s store.Skill) error {
	if s.Source == nil {
		return nil
	}
	return skills.Refused(skills.ErrConflict, fmt.Sprintf("%s is imported from %s at %s; it changes only by importing again", s.Name, s.Source.Repo, s.Source.Version))
}

// DeleteSkill implements skills.Service: a soft delete that keeps the draft. It
// is refused while a live skill mentions this one in a draft card or in its
// published version; a mention of the skill by itself does not count.
func (e *Engine) DeleteSkill(ctx context.Context, p skills.Principal, name string, rev int) error {
	return e.write(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		if err := checkRevision(rev); err != nil {
			return err
		}
		t := p.TenantID
		s, err := skillNamed(ctx, tx, t, name, false)
		if err != nil {
			return err
		}
		if !e.access(t).Allows(p, skills.RoleAdmin) {
			if err := readOnlyImport(s); err != nil {
				return err
			}
		}
		// Taking the lock that no mention can be written under, before looking for
		// mentions, is what makes a delete and a new mention exclude each other.
		s, err = tx.LockForDelete(ctx, t, s.ID)
		if errorsIsNotFound(err) {
			return unknownSkill(ctx, tx, t, name, false)
		}
		if err != nil {
			return err
		}
		if s.Rev != rev {
			return staleSkill(s, rev)
		}
		ms, err := tx.MentionsOf(ctx, t, s.ID)
		if err != nil {
			return err
		}
		by := slices.DeleteFunc(ms, func(m skills.Mention) bool { return m.Skill == s.Name })
		if len(by) > 0 {
			// A card title is shown as its writer sees it, not in the stored form.
			for i := range by {
				if by[i].CardTitle == "" {
					continue
				}
				shown, err := e.toEditing(ctx, tx, t, by[i].CardTitle)
				if err != nil {
					return err
				}
				by[i].CardTitle = shown[0]
			}
			return &skills.MentionedError{Skill: s.Name, By: by}
		}
		if err := e.event(ctx, tx, p, &s.ID, "skill_deleted", map[string]any{"name": s.Name, "category": s.Category, "rev": s.Rev}); err != nil {
			return err
		}
		return tx.SoftDeleteSkill(ctx, t, s.ID)
	})
}

// GetDraft implements skills.Service.
func (e *Engine) GetDraft(ctx context.Context, p skills.Principal, name string) (out skills.Draft, err error) {
	err = e.read(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		s, err := skillNamed(ctx, tx, p.TenantID, name, false)
		if err != nil {
			return err
		}
		out, err = e.draftOf(ctx, tx, p.TenantID, s.ID)
		return err
	})
	return out, err
}

// draftOf is the editing form of the live skill id as it is now.
func (e *Engine) draftOf(ctx context.Context, tx *store.Tx, t skills.TenantID, id skills.SkillID) (skills.Draft, error) {
	s, err := tx.SkillByID(ctx, t, id)
	if err != nil {
		return skills.Draft{}, err
	}
	sm, err := summaryOf(ctx, tx, t, s, false)
	if err != nil {
		return skills.Draft{}, err
	}
	rows, err := tx.ListCards(ctx, t, id)
	if err != nil {
		return skills.Draft{}, err
	}
	texts := make([]string, 0, 2*len(rows))
	for _, c := range rows {
		texts = append(texts, c.Title, c.Body)
	}
	found, err := skillsOf(ctx, tx, t, texts)
	if err != nil {
		return skills.Draft{}, err
	}
	edited, err := e.toEditing(ctx, tx, t, texts...)
	if err != nil {
		return skills.Draft{}, err
	}
	d := skills.Draft{SkillSummary: sm, Rev: s.Rev, DraftRev: s.DraftRev, Header: s.Header,
		Cards: make([]skills.Card, len(rows)), Files: []skills.FileInfo{}, Mentions: []string{}, MentionedBy: []skills.Mention{}}
	for i, c := range rows {
		d.Cards[i] = skills.Card{ID: c.ID, Parent: c.Parent, Position: c.Position, Depth: c.Depth + 1, Rev: c.Rev,
			Title: edited[2*i], Body: edited[2*i+1], NoHeading: c.NoHeading, Mentions: mentionNames(found, c.Title, c.Body)}
		if d.Cards[i].Mentions == nil {
			d.Cards[i].Mentions = []string{}
		}
		for _, n := range d.Cards[i].Mentions {
			if !slices.Contains(d.Mentions, n) {
				d.Mentions = append(d.Mentions, n)
			}
		}
	}
	slices.Sort(d.Mentions)
	files, err := tx.ListDraftFiles(ctx, t, id)
	if err != nil {
		return skills.Draft{}, err
	}
	for _, f := range files {
		d.Files = append(d.Files, skills.FileInfo{Path: f.Path, Size: f.Size, SHA256: f.SHA256, Executable: f.Executable})
	}
	ms, err := tx.MentionsOf(ctx, t, id)
	if err != nil {
		return skills.Draft{}, err
	}
	for _, m := range ms {
		if m.Skill != s.Name {
			d.MentionedBy = append(d.MentionedBy, m)
		}
	}
	return d, nil
}

// loadDoc rebuilds the document of s from its cards, in stored form, together
// with the card of every node.
func (e *Engine) loadDoc(ctx context.Context, tx *store.Tx, t skills.TenantID, s store.Skill) (skillmd.Doc, map[*skillmd.Node]store.Card, error) {
	rows, err := tx.ListCards(ctx, t, s.ID)
	if err != nil {
		return skillmd.Doc{}, nil, err
	}
	nodes := map[skills.CardID]*skillmd.Node{}
	byNode := map[*skillmd.Node]store.Card{}
	var root *skillmd.Node
	var all strings.Builder
	all.WriteString(s.Header)
	for _, c := range rows {
		n := &skillmd.Node{Title: c.Title, Body: c.Body, Heading: c.Heading, Lead: c.Lead, Tail: c.Tail, NoHeading: c.NoHeading}
		nodes[c.ID], byNode[n] = n, c
		for _, part := range []*string{c.Heading, c.Lead} {
			if part != nil {
				all.WriteString(*part)
			}
		}
		all.WriteString(c.Body)
		if c.Tail != nil {
			all.WriteString(*c.Tail)
		}
		if c.Parent == 0 {
			if root != nil {
				return skillmd.Doc{}, nil, fmt.Errorf("skill %d has two root cards", s.ID)
			}
			root = n
			continue
		}
		parent, ok := nodes[c.Parent]
		if !ok {
			return skillmd.Doc{}, nil, fmt.Errorf("card %d has no parent in the tree", c.ID)
		}
		parent.Children = append(parent.Children, n)
	}
	if root == nil {
		root = &skillmd.Node{Title: s.Name, NoHeading: true}
	}
	return skillmd.Doc{Header: s.Header, Root: root, EOL: mainEOL(all.String())}, byNode, nil
}

// mainEOL is the more frequent of "\n" and "\r\n", "\n" on a tie, as skillmd
// takes it when it parses a text.
func mainEOL(s string) string {
	crlf := strings.Count(s, "\r\n")
	if crlf > strings.Count(s, "\n")-crlf {
		return "\r\n"
	}
	return "\n"
}

// fillDraft stores src, a whole SKILL.md in editing form, as the draft of s: the
// header, the cards and what the cards mention. s.Description is the truth for
// the description: a header that has one is made to say the same. The header
// names the skill or not at all. s.Header and s.ManualOnly are set; the caller
// stores the row and decides the revisions.
func (e *Engine) fillDraft(ctx context.Context, tx *store.Tx, t skills.TenantID, s *store.Skill, src string) error {
	if err := skills.CheckMarkdown(src); err != nil {
		return err
	}
	doc, err := skillmd.Parse(src, s.Name)
	if err != nil {
		return public(err)
	}
	h, err := skillmd.ReadHeader(doc.Header)
	if err != nil {
		return public(err)
	}
	if h.Found {
		if h.HasName && h.Name != s.Name {
			return skills.Refused(skills.ErrInvalid, fmt.Sprintf("the file names the skill %q, this is %q", h.Name, s.Name))
		}
		doc.Header = h.WithDescription(s.Description)
	} else {
		// A byte order mark and blank lines before the first heading live in
		// the header of a file that has no block; they stay.
		bom := ""
		if strings.HasPrefix(doc.Header, "\ufeff") {
			bom = "\ufeff"
		}
		doc.Header = bom + skillmd.NewHeader(s.Name, s.Description, doc.EOL) + strings.TrimPrefix(doc.Header, bom)
	}
	if h, err = skillmd.ReadHeader(doc.Header); err != nil {
		return public(err)
	}

	type flat struct {
		node   *skillmd.Node
		parent int // 1 + the index of the parent, 0 for the root
		pos    int
	}
	var cards []flat
	var texts []string
	var add func(n *skillmd.Node, parent, pos int)
	add = func(n *skillmd.Node, parent, pos int) {
		cards = append(cards, flat{n, parent, pos})
		heading := ""
		if n.Heading != nil {
			heading = *n.Heading
		}
		texts = append(texts, n.Title, n.Body, heading)
		me := len(cards)
		for i, c := range n.Children {
			add(c, me, i)
		}
	}
	add(doc.Root, 0, 0)
	stored, mentions, err := e.storedForms(ctx, tx, t, texts)
	if err != nil {
		return err
	}
	links, err := e.importLinks(ctx, tx, t, *s)
	if err != nil {
		return err
	}
	writes := make([]store.CardWrite, len(cards))
	ids := make([][]skills.SkillID, len(cards))
	for i, c := range cards {
		n := c.node
		w := store.Card{Position: c.pos, Title: stored[3*i], Body: stored[3*i+1], Lead: n.Lead, Tail: n.Tail, NoHeading: n.NoHeading}
		if n.Heading != nil {
			heading := stored[3*i+2]
			w.Heading = &heading
		}
		writes[i] = store.CardWrite{Card: w, Under: c.parent}
		for _, m := range mentions[3*i : 3*i+3] {
			ids[i] = union(ids[i], m...)
		}
		ids[i] = union(ids[i], links.in(strings.Join(texts[3*i:3*i+3], "\n"))...)
	}
	cardIDs, err := tx.ReplaceCards(ctx, t, s.ID, writes)
	if err != nil {
		return err
	}
	for i, id := range cardIDs {
		if len(ids[i]) > 0 {
			if err := tx.SetDraftMentions(ctx, t, id, ids[i]); err != nil {
				return err
			}
		}
	}
	s.Header, s.ManualOnly = doc.Header, h.ManualOnly
	return nil
}
