package mcpserver

import (
	"context"
	"encoding/base64"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/szymonrychu/any-skills/internal/skills"
)

type (
	skillCreateIn struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Category    string `json:"category"`
		Trigger     string `json:"trigger,omitempty" jsonschema:"one line, at most 120 characters, saying when to load the skill"`
		Markdown    string `json:"markdown,omitempty" jsonschema:"the text of SKILL.md without its header block"`
	}
	skillUpdateIn struct {
		Name        string  `json:"name"`
		Rev         int     `json:"rev"`
		NewName     *string `json:"new_name,omitempty"`
		Description *string `json:"description,omitempty"`
		Trigger     *string `json:"trigger,omitempty"`
		Category    *string `json:"category,omitempty"`
	}
	skillDeleteIn struct {
		Name string `json:"name"`
		Rev  int    `json:"rev"`
	}
	skillPutIn struct {
		Name        string `json:"name"`
		Markdown    string `json:"markdown"`
		DraftRev    int    `json:"draft_rev,omitempty" jsonschema:"required to replace an existing skill: its current draft_rev"`
		Description string `json:"description,omitempty"`
		Trigger     string `json:"trigger,omitempty"`
		Category    string `json:"category,omitempty"`
		Note        string `json:"note,omitempty"`
	}
	cardAddIn struct {
		Skill    string `json:"skill"`
		Title    string `json:"title"`
		Parent   int64  `json:"parent,omitempty" jsonschema:"parent card id, 0 for the top"`
		Position *int   `json:"position,omitempty" jsonschema:"0-based among siblings, absent for last"`
		Body     string `json:"body,omitempty"`
	}
	cardTreeAddIn struct {
		Skill  string            `json:"skill"`
		Parent int64             `json:"parent,omitempty"`
		Nodes  []skills.CardNode `json:"nodes"`
	}
	cardUpdateIn struct {
		Card  int64   `json:"card"`
		Rev   int     `json:"rev"`
		Title *string `json:"title,omitempty"`
		Body  *string `json:"body,omitempty"`
	}
	cardMoveIn struct {
		Card     int64 `json:"card"`
		Rev      int   `json:"rev"`
		Parent   int64 `json:"parent"`
		Position *int  `json:"position,omitempty"`
	}
	cardSplitIn struct {
		Card   int64  `json:"card"`
		Rev    int    `json:"rev"`
		Offset int    `json:"offset" jsonschema:"characters of the body kept in this card"`
		Title  string `json:"title" jsonschema:"title of the new card"`
	}
	cardRevIn struct {
		Card int64 `json:"card"`
		Rev  int   `json:"rev"`
	}
	outlineGetIn struct {
		Skill string `json:"skill"`
	}
	outlineImportIn struct {
		Skill    string `json:"skill"`
		FileName string `json:"file_name" jsonschema:"must end in .md or .markdown"`
		Markdown string `json:"markdown"`
		DraftRev int    `json:"draft_rev"`
	}
	outlinePublishIn struct {
		Skill    string `json:"skill"`
		DraftRev int    `json:"draft_rev"`
		Note     string `json:"note,omitempty"`
	}
	filePutIn struct {
		Skill         string  `json:"skill"`
		Path          string  `json:"path"`
		DraftRev      int     `json:"draft_rev"`
		Content       *string `json:"content,omitempty" jsonschema:"UTF-8 text; give this or content_base64"`
		ContentBase64 *string `json:"content_base64,omitempty"`
		Executable    bool    `json:"executable,omitempty"`
	}
	fileDeleteIn struct {
		Skill    string `json:"skill"`
		Path     string `json:"path"`
		DraftRev int    `json:"draft_rev"`
	}
	categoryCreateIn struct {
		Name string `json:"name"`
	}
	categoryUpdateIn struct {
		Name    string `json:"name"`
		Rev     int    `json:"rev"`
		NewName string `json:"new_name"`
	}
	toolRenameIn struct {
		Server  string `json:"server"`
		Name    string `json:"name" jsonschema:"the current name of the tool"`
		NewName string `json:"new_name"`
	}
	categoryDeleteIn struct {
		Name string `json:"name"`
		Rev  int    `json:"rev"`
	}

	// draftHead is what a draft call answers with.
	draftHead struct {
		skillOut
		Rev      int  `json:"rev"`
		DraftRev int  `json:"draft_rev"`
		Changed  bool `json:"changed"`
	}
	draftFilesOut struct {
		draftHead
		Files []fileOut `json:"files"`
	}
	draftCardsOut struct {
		draftHead
		Cards []skills.Card `json:"cards"`
	}
	outlineOut struct {
		draftHead
		Header      string           `json:"header"`
		Cards       []skills.Card    `json:"cards"`
		Files       []fileOut        `json:"files"`
		MentionedBy []skills.Mention `json:"mentioned_by"`
		label       string
	}
	versionOut struct {
		Name    string `json:"name"`
		Version int    `json:"version"`
	}
	toolRenameOut struct {
		Server string `json:"server"`
		Name   string `json:"name"`
	}
	deletedOut[T any] struct {
		Deleted T `json:"deleted"`
	}
	cardOut  = skills.Card
	cardsOut struct {
		Cards []skills.Card `json:"cards"`
	}
)

func (i skillCreateIn) logSkill() string    { return i.Name }
func (i skillUpdateIn) logSkill() string    { return i.Name }
func (i skillDeleteIn) logSkill() string    { return i.Name }
func (i skillPutIn) logSkill() string       { return i.Name }
func (i cardAddIn) logSkill() string        { return i.Skill }
func (i cardTreeAddIn) logSkill() string    { return i.Skill }
func (i outlineGetIn) logSkill() string     { return i.Skill }
func (i outlineImportIn) logSkill() string  { return i.Skill }
func (i outlinePublishIn) logSkill() string { return i.Skill }
func (i filePutIn) logSkill() string        { return i.Skill }
func (i fileDeleteIn) logSkill() string     { return i.Skill }

func (o outlineOut) what() string { return o.label }

func (i skillUpdateIn) check() error { return notNegative(num{"rev", int64(i.Rev)}) }
func (i skillDeleteIn) check() error { return notNegative(num{"rev", int64(i.Rev)}) }
func (i skillPutIn) check() error    { return notNegative(num{"draft_rev", int64(i.DraftRev)}) }
func (i cardAddIn) check() error     { return notNegative(num{"parent", i.Parent}) }
func (i cardTreeAddIn) check() error { return notNegative(num{"parent", i.Parent}) }
func (i cardUpdateIn) check() error {
	return notNegative(num{"card", i.Card}, num{"rev", int64(i.Rev)})
}
func (i cardMoveIn) check() error {
	return notNegative(num{"card", i.Card}, num{"rev", int64(i.Rev)}, num{"parent", i.Parent})
}
func (i cardSplitIn) check() error {
	return notNegative(num{"card", i.Card}, num{"rev", int64(i.Rev)}, num{"offset", int64(i.Offset)})
}
func (i cardRevIn) check() error        { return notNegative(num{"card", i.Card}, num{"rev", int64(i.Rev)}) }
func (i outlineImportIn) check() error  { return notNegative(num{"draft_rev", int64(i.DraftRev)}) }
func (i outlinePublishIn) check() error { return notNegative(num{"draft_rev", int64(i.DraftRev)}) }
func (i filePutIn) check() error        { return notNegative(num{"draft_rev", int64(i.DraftRev)}) }
func (i fileDeleteIn) check() error     { return notNegative(num{"draft_rev", int64(i.DraftRev)}) }
func (i categoryUpdateIn) check() error { return notNegative(num{"rev", int64(i.Rev)}) }
func (i categoryDeleteIn) check() error { return notNegative(num{"rev", int64(i.Rev)}) }

func headOf(d skills.Draft) draftHead {
	return draftHead{skillOut: skillOf(d.SkillSummary), Rev: d.Rev, DraftRev: d.DraftRev, Changed: d.Changed}
}

func cardsOf(c []skills.Card) []skills.Card {
	if c == nil {
		return []skills.Card{}
	}
	for i := range c {
		c[i].Mentions = strs(c[i].Mentions)
	}
	return c
}

func cardOf(c skills.Card) skills.Card {
	c.Mentions = strs(c.Mentions)
	return c
}

func mentionsOf(m []skills.Mention) []skills.Mention {
	if m == nil {
		return []skills.Mention{}
	}
	return m
}

// fileContent picks the bytes of a file_put call: exactly one of the two fields.
func fileContent(in filePutIn) ([]byte, error) {
	switch {
	case in.Content != nil && in.ContentBase64 != nil:
		return nil, skills.Refused(skills.ErrInvalid, "give content or content_base64, not both")
	case in.Content != nil:
		return []byte(*in.Content), nil
	case in.ContentBase64 != nil:
		b, err := base64.StdEncoding.DecodeString(*in.ContentBase64)
		if err != nil {
			return nil, skills.Refused(skills.ErrInvalid, "content_base64 is not valid base64")
		}
		return b, nil
	}
	return nil, skills.Refused(skills.ErrInvalid, "give content or content_base64")
}

func registerEdit(s *mcp.Server, t tools) {
	rw := func(name, desc string) *mcp.Tool { return &mcp.Tool{Name: name, Description: desc} }
	del := func(name, desc string) *mcp.Tool {
		d := true
		return &mcp.Tool{Name: name, Description: desc, Annotations: &mcp.ToolAnnotations{DestructiveHint: &d}}
	}
	svc := t.svc

	add(s, t, rw("skill_create", "Create a skill as a draft. Agents see it only after outline_publish (or use skill_put)."),
		func(ctx context.Context, p skills.Principal, in skillCreateIn) (draftHead, error) {
			d, err := svc.CreateSkill(ctx, p, skills.SkillInput{Name: in.Name, Description: in.Description, Trigger: in.Trigger, Category: in.Category, Markdown: in.Markdown})
			return headOf(d), err
		})
	add(s, t, rw("skill_update", "Rename a skill, or change its description, trigger line or category. rev is the skill's rev from outline_get. Name and category change at once; description and trigger line reach agents only after outline_publish."),
		func(ctx context.Context, p skills.Principal, in skillUpdateIn) (draftHead, error) {
			d, err := svc.UpdateSkill(ctx, p, in.Name, skills.SkillPatch{Rev: in.Rev, Name: in.NewName, Description: in.Description, Trigger: in.Trigger, Category: in.Category})
			return headOf(d), err
		})
	add(s, t, del("skill_delete", "Delete a skill. rev is the skill's rev from outline_get. Refused while other skills mention it; the text names them."),
		func(ctx context.Context, p skills.Principal, in skillDeleteIn) (deletedOut[string], error) {
			return deletedOut[string]{in.Name}, svc.DeleteSkill(ctx, p, in.Name, in.Rev)
		})
	add(s, t, rw("skill_put", "Create or replace a skill's text from markdown and publish it in one call. Files are kept. To replace an existing skill pass its draft_rev from outline_get (or the error text of a stale call)."),
		func(ctx context.Context, p skills.Principal, in skillPutIn) (versionOut, error) {
			v, err := svc.PutSkill(ctx, p, skills.PutInput{
				SkillInput: skills.SkillInput{Name: in.Name, Description: in.Description, Trigger: in.Trigger, Category: in.Category, Markdown: in.Markdown},
				DraftRev:   in.DraftRev, Note: in.Note})
			return versionOut{Name: v.Skill, Version: v.Version}, err
		})

	add(s, t, rw("card_add", "Add a card (a heading and its text) to a skill's draft. Agents see it only after outline_publish."),
		func(ctx context.Context, p skills.Principal, in cardAddIn) (cardOut, error) {
			c, err := svc.AddCard(ctx, p, in.Skill, skills.CardInput{Parent: skills.CardID(in.Parent), Position: in.Position, Title: in.Title, Body: in.Body})
			return cardOf(c), err
		})
	tree := rw("card_tree_add", "Add a nested subtree of cards (at most 500 nodes) in one call, all or nothing. Returns the added cards in depth-first order. Agents see it only after outline_publish.")
	tree.InputSchema = cardTreeAddSchema
	add(s, t, tree, func(ctx context.Context, p skills.Principal, in cardTreeAddIn) (cardsOut, error) {
		c, err := svc.AddCardTree(ctx, p, in.Skill, skills.CardID(in.Parent), in.Nodes)
		return cardsOut{cardsOf(c)}, err
	})
	add(s, t, rw("card_update", "Change a card's title or text. rev is the card's rev from outline_get; a stale rev saves nothing and the error holds the current text. Agents see it only after outline_publish."),
		func(ctx context.Context, p skills.Principal, in cardUpdateIn) (cardOut, error) {
			c, err := svc.UpdateCard(ctx, p, skills.CardID(in.Card), skills.CardPatch{Rev: in.Rev, Title: in.Title, Body: in.Body})
			return cardOf(c), err
		})
	add(s, t, rw("card_move", "Move a card, with its children, under another parent. rev is the card's rev from outline_get. Agents see it only after outline_publish."),
		func(ctx context.Context, p skills.Principal, in cardMoveIn) (cardOut, error) {
			c, err := svc.MoveCard(ctx, p, skills.CardID(in.Card), skills.CardMove{Rev: in.Rev, Parent: skills.CardID(in.Parent), Position: in.Position})
			return cardOf(c), err
		})
	add(s, t, rw("card_split", "Split a card in two at a character offset of its body; the second part gets the title. rev is the card's rev from outline_get. Agents see it only after outline_publish."),
		func(ctx context.Context, p skills.Principal, in cardSplitIn) (cardsOut, error) {
			c, err := svc.SplitCard(ctx, p, skills.CardID(in.Card), in.Rev, in.Offset, in.Title)
			return cardsOut{cardsOf(c)}, err
		})
	add(s, t, rw("card_join", "Join a card into the card before it. rev is the card's rev from outline_get. Agents see it only after outline_publish."),
		func(ctx context.Context, p skills.Principal, in cardRevIn) (cardOut, error) {
			c, err := svc.JoinCard(ctx, p, skills.CardID(in.Card), in.Rev)
			return cardOf(c), err
		})
	add(s, t, rw("card_explode", "Split a card whose body holds a whole markdown document into child cards at its headings. rev is the card's rev from outline_get. Agents see it only after outline_publish."),
		func(ctx context.Context, p skills.Principal, in cardRevIn) (cardsOut, error) {
			c, err := svc.ExplodeCard(ctx, p, skills.CardID(in.Card), in.Rev)
			return cardsOut{cardsOf(c)}, err
		})
	add(s, t, del("card_delete", "Delete a card with its children. rev is the card's rev from outline_get. Agents see it only after outline_publish."),
		func(ctx context.Context, p skills.Principal, in cardRevIn) (deletedOut[int64], error) {
			return deletedOut[int64]{in.Card}, svc.DeleteCard(ctx, p, skills.CardID(in.Card), in.Rev)
		})

	add(s, t, rw("outline_get", "Read a skill's draft: the header, every card with its id and rev, the files and the skills that mention it."),
		func(ctx context.Context, p skills.Principal, in outlineGetIn) (outlineOut, error) {
			d, err := svc.GetDraft(ctx, p, in.Skill)
			return outlineOut{draftHead: headOf(d), Header: d.Header, Cards: cardsOf(d.Cards), Files: filesOf(d.Files), MentionedBy: mentionsOf(d.MentionedBy), label: "draft of " + in.Skill}, err
		})
	add(s, t, rw("outline_import", "Replace the draft's cards with a markdown document, one card per heading. file_name must end in .md or .markdown. draft_rev is from outline_get (or the error text of a stale call). Every card gets a new id and revision, so read the cards again with outline_get afterwards."),
		func(ctx context.Context, p skills.Principal, in outlineImportIn) (draftCardsOut, error) {
			d, err := svc.ImportOutline(ctx, p, in.Skill, in.FileName, in.Markdown, in.DraftRev)
			return draftCardsOut{headOf(d), cardsOf(d.Cards)}, err
		})
	add(s, t, rw("outline_publish", "Publish the draft as the next version; only then do agents see changes. draft_rev is from outline_get (or the error text of a stale call). An unchanged draft returns the current version."),
		func(ctx context.Context, p skills.Principal, in outlinePublishIn) (versionOut, error) {
			v, err := svc.Publish(ctx, p, in.Skill, skills.PublishInput{DraftRev: in.DraftRev, Note: in.Note})
			return versionOut{Name: v.Skill, Version: v.Version}, err
		})
	add(s, t, rw("file_put", "Add or replace a supporting file of the draft. draft_rev is from outline_get (or the error text of a stale call). Agents see it only after outline_publish."),
		func(ctx context.Context, p skills.Principal, in filePutIn) (draftFilesOut, error) {
			b, err := fileContent(in)
			if err != nil {
				return draftFilesOut{}, err
			}
			d, err := svc.PutFile(ctx, p, in.Skill, skills.FileInput{Path: in.Path, Content: b, Executable: in.Executable, DraftRev: in.DraftRev})
			return draftFilesOut{headOf(d), filesOf(d.Files)}, err
		})
	add(s, t, del("file_delete", "Remove a supporting file from the draft. draft_rev is from outline_get (or the error text of a stale call). Agents see it only after outline_publish."),
		func(ctx context.Context, p skills.Principal, in fileDeleteIn) (draftFilesOut, error) {
			d, err := svc.DeleteFile(ctx, p, in.Skill, in.Path, in.DraftRev)
			return draftFilesOut{headOf(d), filesOf(d.Files)}, err
		})

	add(s, t, rw("category_create", "Create a category."),
		func(ctx context.Context, p skills.Principal, in categoryCreateIn) (skills.Category, error) {
			return svc.CreateCategory(ctx, p, in.Name)
		})
	add(s, t, rw("category_update", "Rename a category. rev is the category's rev from category_list."),
		func(ctx context.Context, p skills.Principal, in categoryUpdateIn) (skills.Category, error) {
			return svc.UpdateCategory(ctx, p, in.Name, in.NewName, in.Rev)
		})
	add(s, t, rw("tool_rename", "Rename a tool of a tool server and keep the skills that name it (admin). Use it when the server renamed the tool and its sync did not say so."),
		func(ctx context.Context, p skills.Principal, in toolRenameIn) (toolRenameOut, error) {
			return toolRenameOut{Server: in.Server, Name: in.NewName}, svc.ToolRename(ctx, p, in.Server, in.Name, in.NewName)
		})
	add(s, t, del("category_delete", "Delete an empty category. rev is the category's rev from category_list."),
		func(ctx context.Context, p skills.Principal, in categoryDeleteIn) (deletedOut[string], error) {
			return deletedOut[string]{in.Name}, svc.DeleteCategory(ctx, p, in.Name, in.Rev)
		})
}

// cardTreeAddSchema is written by hand: the SDK cannot infer a schema for the
// recursive skills.CardNode.
var cardTreeAddSchema = map[string]any{
	"type":                 "object",
	"additionalProperties": false,
	"properties": map[string]any{
		"skill":  map[string]any{"type": "string"},
		"parent": map[string]any{"type": "integer", "description": "parent card id, 0 for the top"},
		"nodes":  map[string]any{"type": "array", "description": "subtree, at most 500 nodes", "items": map[string]any{"$ref": "#/$defs/node"}},
	},
	"required": []string{"skill", "nodes"},
	"$defs": map[string]any{
		"node": map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"properties": map[string]any{
				"title":    map[string]any{"type": "string"},
				"body":     map[string]any{"type": "string"},
				"children": map[string]any{"type": "array", "items": map[string]any{"$ref": "#/$defs/node"}},
			},
			"required": []string{"title"},
		},
	},
}
