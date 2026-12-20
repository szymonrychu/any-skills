// Package skillstest holds test doubles of skills.Service.
package skillstest

import (
	"context"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// Fake is a skills.Service whose methods call the function field of the same
// name plus Func. A method with no function set answers ErrNotImplemented, so
// a test sets only what it uses.
type Fake struct {
	skills.Unimplemented
	RolesFunc          func(context.Context, skills.Principal) ([]skills.Role, error)
	CategoriesFunc     func(context.Context, skills.Principal) ([]skills.Category, error)
	CreateCategoryFunc func(context.Context, skills.Principal, string) (skills.Category, error)
	UpdateCategoryFunc func(context.Context, skills.Principal, string, string, int) (skills.Category, error)
	DeleteCategoryFunc func(context.Context, skills.Principal, string, int) error
	SkillsFunc         func(context.Context, skills.Principal, skills.SkillFilter) ([]skills.SkillSummary, error)
	SearchSkillsFunc   func(context.Context, skills.Principal, string, int) ([]skills.SkillSummary, error)
	GetSkillFunc       func(context.Context, skills.Principal, string, int) (skills.SkillDoc, error)
	GetFileFunc        func(context.Context, skills.Principal, string, string, int) (skills.File, error)
	VersionsFunc       func(context.Context, skills.Principal, string) ([]skills.Version, error)
	GraphFunc          func(context.Context, skills.Principal, bool) (skills.Graph, error)
	ClosureFunc        func(context.Context, skills.Principal, []string) (skills.Closure, error)
	ToolSyncFunc       func(context.Context, skills.Principal, string, []skills.ToolIn) error
	ToolRenameFunc     func(context.Context, skills.Principal, string, string, string) error
	ToolListFunc       func(context.Context, skills.Principal, string) ([]skills.Tool, error)
	HistoryFunc        func(context.Context, skills.Principal, skills.HistoryFilter) ([]skills.Event, error)
	CreateSkillFunc    func(context.Context, skills.Principal, skills.SkillInput) (skills.Draft, error)
	UpdateSkillFunc    func(context.Context, skills.Principal, string, skills.SkillPatch) (skills.Draft, error)
	DeleteSkillFunc    func(context.Context, skills.Principal, string, int) error
	PutSkillFunc       func(context.Context, skills.Principal, skills.PutInput) (skills.Version, error)
	GetDraftFunc       func(context.Context, skills.Principal, string) (skills.Draft, error)
	DraftFileFunc      func(context.Context, skills.Principal, string, string) (skills.File, error)
	PutFileFunc        func(context.Context, skills.Principal, string, skills.FileInput) (skills.Draft, error)
	DeleteFileFunc     func(context.Context, skills.Principal, string, string, int) (skills.Draft, error)
	ImportOutlineFunc  func(context.Context, skills.Principal, string, string, string, int) (skills.Draft, error)
	ChangesFunc        func(context.Context, skills.Principal, string) (skills.Changes, error)
	PublishFunc        func(context.Context, skills.Principal, string, skills.PublishInput) (skills.Version, error)
	RestoreFunc        func(context.Context, skills.Principal, string, int, int) (skills.Draft, error)
	DeletedSkillsFunc  func(context.Context, skills.Principal) ([]skills.DeletedSkill, error)
	UndeleteSkillFunc  func(context.Context, skills.Principal, skills.SkillID, skills.UndeleteInput) (skills.Draft, error)
	AddCardFunc        func(context.Context, skills.Principal, string, skills.CardInput) (skills.Card, error)
	AddCardTreeFunc    func(context.Context, skills.Principal, string, skills.CardID, []skills.CardNode) ([]skills.Card, error)
	GetCardFunc        func(context.Context, skills.Principal, skills.CardID) (skills.Card, string, error)
	UpdateCardFunc     func(context.Context, skills.Principal, skills.CardID, skills.CardPatch) (skills.Card, error)
	MoveCardFunc       func(context.Context, skills.Principal, skills.CardID, skills.CardMove) (skills.Card, error)
	SplitCardFunc      func(context.Context, skills.Principal, skills.CardID, int, int, string) ([]skills.Card, error)
	JoinCardFunc       func(context.Context, skills.Principal, skills.CardID, int) (skills.Card, error)
	ExplodeCardFunc    func(context.Context, skills.Principal, skills.CardID, int) ([]skills.Card, error)
	DeleteCardFunc     func(context.Context, skills.Principal, skills.CardID, int) error
	RepoScanFunc       func(context.Context, skills.Principal, skills.RepoScanInput) (skills.RepoScan, error)
	RepoImportFunc     func(context.Context, skills.Principal, skills.RepoImportInput) (skills.RepoImport, error)
}

var _ skills.Service = (*Fake)(nil)

// Roles calls RolesFunc.
func (s *Fake) Roles(ctx context.Context, p skills.Principal) ([]skills.Role, error) {
	if s.RolesFunc == nil {
		return s.Unimplemented.Roles(ctx, p)
	}
	return s.RolesFunc(ctx, p)
}

// Categories calls CategoriesFunc.
func (s *Fake) Categories(ctx context.Context, p skills.Principal) ([]skills.Category, error) {
	if s.CategoriesFunc == nil {
		return s.Unimplemented.Categories(ctx, p)
	}
	return s.CategoriesFunc(ctx, p)
}

// CreateCategory calls CreateCategoryFunc.
func (s *Fake) CreateCategory(ctx context.Context, p skills.Principal, name string) (skills.Category, error) {
	if s.CreateCategoryFunc == nil {
		return s.Unimplemented.CreateCategory(ctx, p, name)
	}
	return s.CreateCategoryFunc(ctx, p, name)
}

// UpdateCategory calls UpdateCategoryFunc.
func (s *Fake) UpdateCategory(ctx context.Context, p skills.Principal, name string, newName string, rev int) (skills.Category, error) {
	if s.UpdateCategoryFunc == nil {
		return s.Unimplemented.UpdateCategory(ctx, p, name, newName, rev)
	}
	return s.UpdateCategoryFunc(ctx, p, name, newName, rev)
}

// DeleteCategory calls DeleteCategoryFunc.
func (s *Fake) DeleteCategory(ctx context.Context, p skills.Principal, name string, rev int) error {
	if s.DeleteCategoryFunc == nil {
		return s.Unimplemented.DeleteCategory(ctx, p, name, rev)
	}
	return s.DeleteCategoryFunc(ctx, p, name, rev)
}

// Skills calls SkillsFunc.
func (s *Fake) Skills(ctx context.Context, p skills.Principal, f skills.SkillFilter) ([]skills.SkillSummary, error) {
	if s.SkillsFunc == nil {
		return s.Unimplemented.Skills(ctx, p, f)
	}
	return s.SkillsFunc(ctx, p, f)
}

// SearchSkills calls SearchSkillsFunc.
func (s *Fake) SearchSkills(ctx context.Context, p skills.Principal, query string, limit int) ([]skills.SkillSummary, error) {
	if s.SearchSkillsFunc == nil {
		return s.Unimplemented.SearchSkills(ctx, p, query, limit)
	}
	return s.SearchSkillsFunc(ctx, p, query, limit)
}

// GetSkill calls GetSkillFunc.
func (s *Fake) GetSkill(ctx context.Context, p skills.Principal, name string, version int) (skills.SkillDoc, error) {
	if s.GetSkillFunc == nil {
		return s.Unimplemented.GetSkill(ctx, p, name, version)
	}
	return s.GetSkillFunc(ctx, p, name, version)
}

// GetFile calls GetFileFunc.
func (s *Fake) GetFile(ctx context.Context, p skills.Principal, name string, path string, version int) (skills.File, error) {
	if s.GetFileFunc == nil {
		return s.Unimplemented.GetFile(ctx, p, name, path, version)
	}
	return s.GetFileFunc(ctx, p, name, path, version)
}

// Versions calls VersionsFunc.
func (s *Fake) Versions(ctx context.Context, p skills.Principal, name string) ([]skills.Version, error) {
	if s.VersionsFunc == nil {
		return s.Unimplemented.Versions(ctx, p, name)
	}
	return s.VersionsFunc(ctx, p, name)
}

// Graph calls GraphFunc.
func (s *Fake) Graph(ctx context.Context, p skills.Principal, drafts bool) (skills.Graph, error) {
	if s.GraphFunc == nil {
		return s.Unimplemented.Graph(ctx, p, drafts)
	}
	return s.GraphFunc(ctx, p, drafts)
}

// Closure calls ClosureFunc.
func (s *Fake) Closure(ctx context.Context, p skills.Principal, names []string) (skills.Closure, error) {
	if s.ClosureFunc == nil {
		return s.Unimplemented.Closure(ctx, p, names)
	}
	return s.ClosureFunc(ctx, p, names)
}

// ToolSync calls ToolSyncFunc.
func (s *Fake) ToolSync(ctx context.Context, p skills.Principal, server string, tools []skills.ToolIn) error {
	if s.ToolSyncFunc == nil {
		return s.Unimplemented.ToolSync(ctx, p, server, tools)
	}
	return s.ToolSyncFunc(ctx, p, server, tools)
}

// ToolRename calls ToolRenameFunc.
func (s *Fake) ToolRename(ctx context.Context, p skills.Principal, server, from, to string) error {
	if s.ToolRenameFunc == nil {
		return s.Unimplemented.ToolRename(ctx, p, server, from, to)
	}
	return s.ToolRenameFunc(ctx, p, server, from, to)
}

// ToolList calls ToolListFunc.
func (s *Fake) ToolList(ctx context.Context, p skills.Principal, server string) ([]skills.Tool, error) {
	if s.ToolListFunc == nil {
		return s.Unimplemented.ToolList(ctx, p, server)
	}
	return s.ToolListFunc(ctx, p, server)
}

// History calls HistoryFunc.
func (s *Fake) History(ctx context.Context, p skills.Principal, f skills.HistoryFilter) ([]skills.Event, error) {
	if s.HistoryFunc == nil {
		return s.Unimplemented.History(ctx, p, f)
	}
	return s.HistoryFunc(ctx, p, f)
}

// CreateSkill calls CreateSkillFunc.
func (s *Fake) CreateSkill(ctx context.Context, p skills.Principal, in skills.SkillInput) (skills.Draft, error) {
	if s.CreateSkillFunc == nil {
		return s.Unimplemented.CreateSkill(ctx, p, in)
	}
	return s.CreateSkillFunc(ctx, p, in)
}

// UpdateSkill calls UpdateSkillFunc.
func (s *Fake) UpdateSkill(ctx context.Context, p skills.Principal, name string, in skills.SkillPatch) (skills.Draft, error) {
	if s.UpdateSkillFunc == nil {
		return s.Unimplemented.UpdateSkill(ctx, p, name, in)
	}
	return s.UpdateSkillFunc(ctx, p, name, in)
}

// DeleteSkill calls DeleteSkillFunc.
func (s *Fake) DeleteSkill(ctx context.Context, p skills.Principal, name string, rev int) error {
	if s.DeleteSkillFunc == nil {
		return s.Unimplemented.DeleteSkill(ctx, p, name, rev)
	}
	return s.DeleteSkillFunc(ctx, p, name, rev)
}

// PutSkill calls PutSkillFunc.
func (s *Fake) PutSkill(ctx context.Context, p skills.Principal, in skills.PutInput) (skills.Version, error) {
	if s.PutSkillFunc == nil {
		return s.Unimplemented.PutSkill(ctx, p, in)
	}
	return s.PutSkillFunc(ctx, p, in)
}

// GetDraft calls GetDraftFunc.
func (s *Fake) GetDraft(ctx context.Context, p skills.Principal, name string) (skills.Draft, error) {
	if s.GetDraftFunc == nil {
		return s.Unimplemented.GetDraft(ctx, p, name)
	}
	return s.GetDraftFunc(ctx, p, name)
}

// DraftFile calls DraftFileFunc.
func (s *Fake) DraftFile(ctx context.Context, p skills.Principal, name string, path string) (skills.File, error) {
	if s.DraftFileFunc == nil {
		return s.Unimplemented.DraftFile(ctx, p, name, path)
	}
	return s.DraftFileFunc(ctx, p, name, path)
}

// PutFile calls PutFileFunc.
func (s *Fake) PutFile(ctx context.Context, p skills.Principal, name string, in skills.FileInput) (skills.Draft, error) {
	if s.PutFileFunc == nil {
		return s.Unimplemented.PutFile(ctx, p, name, in)
	}
	return s.PutFileFunc(ctx, p, name, in)
}

// DeleteFile calls DeleteFileFunc.
func (s *Fake) DeleteFile(ctx context.Context, p skills.Principal, name string, path string, draftRev int) (skills.Draft, error) {
	if s.DeleteFileFunc == nil {
		return s.Unimplemented.DeleteFile(ctx, p, name, path, draftRev)
	}
	return s.DeleteFileFunc(ctx, p, name, path, draftRev)
}

// ImportOutline calls ImportOutlineFunc.
func (s *Fake) ImportOutline(ctx context.Context, p skills.Principal, name string, fileName string, markdown string, draftRev int) (skills.Draft, error) {
	if s.ImportOutlineFunc == nil {
		return s.Unimplemented.ImportOutline(ctx, p, name, fileName, markdown, draftRev)
	}
	return s.ImportOutlineFunc(ctx, p, name, fileName, markdown, draftRev)
}

// Changes calls ChangesFunc.
func (s *Fake) Changes(ctx context.Context, p skills.Principal, name string) (skills.Changes, error) {
	if s.ChangesFunc == nil {
		return s.Unimplemented.Changes(ctx, p, name)
	}
	return s.ChangesFunc(ctx, p, name)
}

// Publish calls PublishFunc.
func (s *Fake) Publish(ctx context.Context, p skills.Principal, name string, in skills.PublishInput) (skills.Version, error) {
	if s.PublishFunc == nil {
		return s.Unimplemented.Publish(ctx, p, name, in)
	}
	return s.PublishFunc(ctx, p, name, in)
}

// Restore calls RestoreFunc.
func (s *Fake) Restore(ctx context.Context, p skills.Principal, name string, version int, draftRev int) (skills.Draft, error) {
	if s.RestoreFunc == nil {
		return s.Unimplemented.Restore(ctx, p, name, version, draftRev)
	}
	return s.RestoreFunc(ctx, p, name, version, draftRev)
}

// DeletedSkills calls DeletedSkillsFunc.
func (s *Fake) DeletedSkills(ctx context.Context, p skills.Principal) ([]skills.DeletedSkill, error) {
	if s.DeletedSkillsFunc == nil {
		return s.Unimplemented.DeletedSkills(ctx, p)
	}
	return s.DeletedSkillsFunc(ctx, p)
}

// UndeleteSkill calls UndeleteSkillFunc.
func (s *Fake) UndeleteSkill(ctx context.Context, p skills.Principal, id skills.SkillID, in skills.UndeleteInput) (skills.Draft, error) {
	if s.UndeleteSkillFunc == nil {
		return s.Unimplemented.UndeleteSkill(ctx, p, id, in)
	}
	return s.UndeleteSkillFunc(ctx, p, id, in)
}

// AddCard calls AddCardFunc.
func (s *Fake) AddCard(ctx context.Context, p skills.Principal, name string, in skills.CardInput) (skills.Card, error) {
	if s.AddCardFunc == nil {
		return s.Unimplemented.AddCard(ctx, p, name, in)
	}
	return s.AddCardFunc(ctx, p, name, in)
}

// AddCardTree calls AddCardTreeFunc.
func (s *Fake) AddCardTree(ctx context.Context, p skills.Principal, name string, parent skills.CardID, nodes []skills.CardNode) ([]skills.Card, error) {
	if s.AddCardTreeFunc == nil {
		return s.Unimplemented.AddCardTree(ctx, p, name, parent, nodes)
	}
	return s.AddCardTreeFunc(ctx, p, name, parent, nodes)
}

// GetCard calls GetCardFunc.
func (s *Fake) GetCard(ctx context.Context, p skills.Principal, id skills.CardID) (skills.Card, string, error) {
	if s.GetCardFunc == nil {
		return s.Unimplemented.GetCard(ctx, p, id)
	}
	return s.GetCardFunc(ctx, p, id)
}

// UpdateCard calls UpdateCardFunc.
func (s *Fake) UpdateCard(ctx context.Context, p skills.Principal, id skills.CardID, in skills.CardPatch) (skills.Card, error) {
	if s.UpdateCardFunc == nil {
		return s.Unimplemented.UpdateCard(ctx, p, id, in)
	}
	return s.UpdateCardFunc(ctx, p, id, in)
}

// MoveCard calls MoveCardFunc.
func (s *Fake) MoveCard(ctx context.Context, p skills.Principal, id skills.CardID, in skills.CardMove) (skills.Card, error) {
	if s.MoveCardFunc == nil {
		return s.Unimplemented.MoveCard(ctx, p, id, in)
	}
	return s.MoveCardFunc(ctx, p, id, in)
}

// SplitCard calls SplitCardFunc.
func (s *Fake) SplitCard(ctx context.Context, p skills.Principal, id skills.CardID, rev int, offset int, title string) ([]skills.Card, error) {
	if s.SplitCardFunc == nil {
		return s.Unimplemented.SplitCard(ctx, p, id, rev, offset, title)
	}
	return s.SplitCardFunc(ctx, p, id, rev, offset, title)
}

// JoinCard calls JoinCardFunc.
func (s *Fake) JoinCard(ctx context.Context, p skills.Principal, id skills.CardID, rev int) (skills.Card, error) {
	if s.JoinCardFunc == nil {
		return s.Unimplemented.JoinCard(ctx, p, id, rev)
	}
	return s.JoinCardFunc(ctx, p, id, rev)
}

// ExplodeCard calls ExplodeCardFunc.
func (s *Fake) ExplodeCard(ctx context.Context, p skills.Principal, id skills.CardID, rev int) ([]skills.Card, error) {
	if s.ExplodeCardFunc == nil {
		return s.Unimplemented.ExplodeCard(ctx, p, id, rev)
	}
	return s.ExplodeCardFunc(ctx, p, id, rev)
}

// DeleteCard calls DeleteCardFunc.
func (s *Fake) DeleteCard(ctx context.Context, p skills.Principal, id skills.CardID, rev int) error {
	if s.DeleteCardFunc == nil {
		return s.Unimplemented.DeleteCard(ctx, p, id, rev)
	}
	return s.DeleteCardFunc(ctx, p, id, rev)
}

// RepoScan calls RepoScanFunc.
func (s *Fake) RepoScan(ctx context.Context, p skills.Principal, in skills.RepoScanInput) (skills.RepoScan, error) {
	if s.RepoScanFunc == nil {
		return s.Unimplemented.RepoScan(ctx, p, in)
	}
	return s.RepoScanFunc(ctx, p, in)
}

// RepoImport calls RepoImportFunc.
func (s *Fake) RepoImport(ctx context.Context, p skills.Principal, in skills.RepoImportInput) (skills.RepoImport, error) {
	if s.RepoImportFunc == nil {
		return s.Unimplemented.RepoImport(ctx, p, in)
	}
	return s.RepoImportFunc(ctx, p, in)
}
