package skills

import "context"

// Service is the one seam: the CLI, HTTP API, MCP server and web UI all call it.
//
// Who may what: Roles, the reading calls (Categories, Skills without Drafts,
// SearchSkills, GetSkill, GetFile, Graph without drafts, History) and Versions
// need reader. Everything else, drafts included, needs writer. Publish with
// Override, DeletedSkills and UndeleteSkill need admin.
//
// Name and category belong to the skill record and change at once for
// everybody. Description, trigger line, cards and files belong to the draft and
// reach agents only when published.
//
// Revisions: a card's Rev guards update, move, split, join, explode and delete
// of that card. DraftRev grows with every change of the draft and guards import,
// put, publish, restore and file changes. The skill's Rev guards UpdateSkill and
// DeleteSkill. Adding a card needs no revision, as it overwrites nothing.
type Service interface {
	// Roles returns the roles p holds in its tenant, lowest first. It needs no
	// role, so a caller can see why it is refused elsewhere.
	Roles(ctx context.Context, p Principal) ([]Role, error)

	Categories(ctx context.Context, p Principal) ([]Category, error)
	CreateCategory(ctx context.Context, p Principal, name string) (Category, error)
	UpdateCategory(ctx context.Context, p Principal, name, newName string, rev int) (Category, error)
	DeleteCategory(ctx context.Context, p Principal, name string, rev int) error

	Skills(ctx context.Context, p Principal, f SkillFilter) ([]SkillSummary, error) // Drafts needs writer
	SearchSkills(ctx context.Context, p Principal, query string, limit int) ([]SkillSummary, error)
	GetSkill(ctx context.Context, p Principal, name string, version int) (SkillDoc, error) // version 0: the published one
	GetFile(ctx context.Context, p Principal, name, path string, version int) (File, error)
	Versions(ctx context.Context, p Principal, name string) ([]Version, error)
	// Graph with drafts: live skills and draft mentions, needs writer; else published only.
	Graph(ctx context.Context, p Principal, drafts bool) (Graph, error)
	// Closure is the published skills the named ones mention, transitively, dependencies first.
	Closure(ctx context.Context, p Principal, names []string) (Closure, error)
	History(ctx context.Context, p Principal, f HistoryFilter) ([]Event, error)

	// ToolSync makes tools the live tools of server: matched by name, then by
	// Formerly (the id stays), new ones added, the rest marked gone. It needs
	// admin or a tool sync client.
	ToolSync(ctx context.Context, p Principal, server string, tools []ToolIn) error
	// ToolRename renames a live tool and keeps its id; admin.
	ToolRename(ctx context.Context, p Principal, server, from, to string) error
	// ToolList lists the tools of server, gone ones too; "" lists every server.
	ToolList(ctx context.Context, p Principal, server string) ([]Tool, error)

	CreateSkill(ctx context.Context, p Principal, in SkillInput) (Draft, error)
	UpdateSkill(ctx context.Context, p Principal, name string, in SkillPatch) (Draft, error)
	DeleteSkill(ctx context.Context, p Principal, name string, rev int) error
	PutSkill(ctx context.Context, p Principal, in PutInput) (Version, error)
	GetDraft(ctx context.Context, p Principal, name string) (Draft, error)
	DraftFile(ctx context.Context, p Principal, name, path string) (File, error)
	PutFile(ctx context.Context, p Principal, name string, in FileInput) (Draft, error)
	DeleteFile(ctx context.Context, p Principal, name, path string, draftRev int) (Draft, error)
	ImportOutline(ctx context.Context, p Principal, name, fileName, markdown string, draftRev int) (Draft, error)
	Changes(ctx context.Context, p Principal, name string) (Changes, error)
	Publish(ctx context.Context, p Principal, name string, in PublishInput) (Version, error)
	Restore(ctx context.Context, p Principal, name string, version, draftRev int) (Draft, error)
	DeletedSkills(ctx context.Context, p Principal) ([]DeletedSkill, error)                      // admin
	UndeleteSkill(ctx context.Context, p Principal, id SkillID, in UndeleteInput) (Draft, error) // admin

	AddCard(ctx context.Context, p Principal, name string, in CardInput) (Card, error)
	AddCardTree(ctx context.Context, p Principal, name string, parent CardID, nodes []CardNode) ([]Card, error)
	GetCard(ctx context.Context, p Principal, id CardID) (Card, string, error) // and the skill's name
	UpdateCard(ctx context.Context, p Principal, id CardID, in CardPatch) (Card, error)
	MoveCard(ctx context.Context, p Principal, id CardID, in CardMove) (Card, error)
	SplitCard(ctx context.Context, p Principal, id CardID, rev, offset int, title string) ([]Card, error) // offset in characters of Body
	JoinCard(ctx context.Context, p Principal, id CardID, rev int) (Card, error)                          // into the card before it
	ExplodeCard(ctx context.Context, p Principal, id CardID, rev int) ([]Card, error)
	DeleteCard(ctx context.Context, p Principal, id CardID, rev int) error

	RepoScan(ctx context.Context, p Principal, in RepoScanInput) (RepoScan, error)
	RepoImport(ctx context.Context, p Principal, in RepoImportInput) (RepoImport, error)
}
