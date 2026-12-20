package skills

import "context"

// Unimplemented implements every Service method with ErrNotImplemented. The engine
// embeds it until it is complete, and test doubles embed it to override only
// what they use.
type Unimplemented struct{}

var _ Service = Unimplemented{}

// Roles returns ErrNotImplemented.
func (Unimplemented) Roles(_ context.Context, _ Principal) ([]Role, error) {
	return nil, ErrNotImplemented
}

// Categories returns ErrNotImplemented.
func (Unimplemented) Categories(_ context.Context, _ Principal) ([]Category, error) {
	return nil, ErrNotImplemented
}

// CreateCategory returns ErrNotImplemented.
func (Unimplemented) CreateCategory(_ context.Context, _ Principal, _ string) (Category, error) {
	return Category{}, ErrNotImplemented
}

// UpdateCategory returns ErrNotImplemented.
func (Unimplemented) UpdateCategory(_ context.Context, _ Principal, _ string, _ string, _ int) (Category, error) {
	return Category{}, ErrNotImplemented
}

// DeleteCategory returns ErrNotImplemented.
func (Unimplemented) DeleteCategory(_ context.Context, _ Principal, _ string, _ int) error {
	return ErrNotImplemented
}

// Skills returns ErrNotImplemented.
func (Unimplemented) Skills(_ context.Context, _ Principal, _ SkillFilter) ([]SkillSummary, error) {
	return nil, ErrNotImplemented
}

// SearchSkills returns ErrNotImplemented.
func (Unimplemented) SearchSkills(_ context.Context, _ Principal, _ string, _ int) ([]SkillSummary, error) {
	return nil, ErrNotImplemented
}

// GetSkill returns ErrNotImplemented.
func (Unimplemented) GetSkill(_ context.Context, _ Principal, _ string, _ int) (SkillDoc, error) {
	return SkillDoc{}, ErrNotImplemented
}

// GetFile returns ErrNotImplemented.
func (Unimplemented) GetFile(_ context.Context, _ Principal, _ string, _ string, _ int) (File, error) {
	return File{}, ErrNotImplemented
}

// Versions returns ErrNotImplemented.
func (Unimplemented) Versions(_ context.Context, _ Principal, _ string) ([]Version, error) {
	return nil, ErrNotImplemented
}

// Closure returns ErrNotImplemented.
func (Unimplemented) Closure(_ context.Context, _ Principal, _ []string) (Closure, error) {
	return Closure{}, ErrNotImplemented
}

// ToolSync returns ErrNotImplemented.
func (Unimplemented) ToolSync(_ context.Context, _ Principal, _ string, _ []ToolIn) error {
	return ErrNotImplemented
}

// ToolRename returns ErrNotImplemented.
func (Unimplemented) ToolRename(_ context.Context, _ Principal, _, _, _ string) error {
	return ErrNotImplemented
}

// ToolList returns ErrNotImplemented.
func (Unimplemented) ToolList(_ context.Context, _ Principal, _ string) ([]Tool, error) {
	return nil, ErrNotImplemented
}

// Graph returns ErrNotImplemented.
func (Unimplemented) Graph(_ context.Context, _ Principal, _ bool) (Graph, error) {
	return Graph{}, ErrNotImplemented
}

// History returns ErrNotImplemented.
func (Unimplemented) History(_ context.Context, _ Principal, _ HistoryFilter) ([]Event, error) {
	return nil, ErrNotImplemented
}

// CreateSkill returns ErrNotImplemented.
func (Unimplemented) CreateSkill(_ context.Context, _ Principal, _ SkillInput) (Draft, error) {
	return Draft{}, ErrNotImplemented
}

// UpdateSkill returns ErrNotImplemented.
func (Unimplemented) UpdateSkill(_ context.Context, _ Principal, _ string, _ SkillPatch) (Draft, error) {
	return Draft{}, ErrNotImplemented
}

// DeleteSkill returns ErrNotImplemented.
func (Unimplemented) DeleteSkill(_ context.Context, _ Principal, _ string, _ int) error {
	return ErrNotImplemented
}

// PutSkill returns ErrNotImplemented.
func (Unimplemented) PutSkill(_ context.Context, _ Principal, _ PutInput) (Version, error) {
	return Version{}, ErrNotImplemented
}

// GetDraft returns ErrNotImplemented.
func (Unimplemented) GetDraft(_ context.Context, _ Principal, _ string) (Draft, error) {
	return Draft{}, ErrNotImplemented
}

// DraftFile returns ErrNotImplemented.
func (Unimplemented) DraftFile(_ context.Context, _ Principal, _ string, _ string) (File, error) {
	return File{}, ErrNotImplemented
}

// PutFile returns ErrNotImplemented.
func (Unimplemented) PutFile(_ context.Context, _ Principal, _ string, _ FileInput) (Draft, error) {
	return Draft{}, ErrNotImplemented
}

// DeleteFile returns ErrNotImplemented.
func (Unimplemented) DeleteFile(_ context.Context, _ Principal, _ string, _ string, _ int) (Draft, error) {
	return Draft{}, ErrNotImplemented
}

// ImportOutline returns ErrNotImplemented.
func (Unimplemented) ImportOutline(_ context.Context, _ Principal, _ string, _ string, _ string, _ int) (Draft, error) {
	return Draft{}, ErrNotImplemented
}

// Changes returns ErrNotImplemented.
func (Unimplemented) Changes(_ context.Context, _ Principal, _ string) (Changes, error) {
	return Changes{}, ErrNotImplemented
}

// Publish returns ErrNotImplemented.
func (Unimplemented) Publish(_ context.Context, _ Principal, _ string, _ PublishInput) (Version, error) {
	return Version{}, ErrNotImplemented
}

// Restore returns ErrNotImplemented.
func (Unimplemented) Restore(_ context.Context, _ Principal, _ string, _ int, _ int) (Draft, error) {
	return Draft{}, ErrNotImplemented
}

// DeletedSkills returns ErrNotImplemented.
func (Unimplemented) DeletedSkills(_ context.Context, _ Principal) ([]DeletedSkill, error) {
	return nil, ErrNotImplemented
}

// UndeleteSkill returns ErrNotImplemented.
func (Unimplemented) UndeleteSkill(_ context.Context, _ Principal, _ SkillID, _ UndeleteInput) (Draft, error) {
	return Draft{}, ErrNotImplemented
}

// AddCard returns ErrNotImplemented.
func (Unimplemented) AddCard(_ context.Context, _ Principal, _ string, _ CardInput) (Card, error) {
	return Card{}, ErrNotImplemented
}

// AddCardTree returns ErrNotImplemented.
func (Unimplemented) AddCardTree(_ context.Context, _ Principal, _ string, _ CardID, _ []CardNode) ([]Card, error) {
	return nil, ErrNotImplemented
}

// GetCard returns ErrNotImplemented.
func (Unimplemented) GetCard(_ context.Context, _ Principal, _ CardID) (Card, string, error) {
	return Card{}, "", ErrNotImplemented
}

// UpdateCard returns ErrNotImplemented.
func (Unimplemented) UpdateCard(_ context.Context, _ Principal, _ CardID, _ CardPatch) (Card, error) {
	return Card{}, ErrNotImplemented
}

// MoveCard returns ErrNotImplemented.
func (Unimplemented) MoveCard(_ context.Context, _ Principal, _ CardID, _ CardMove) (Card, error) {
	return Card{}, ErrNotImplemented
}

// SplitCard returns ErrNotImplemented.
func (Unimplemented) SplitCard(_ context.Context, _ Principal, _ CardID, _ int, _ int, _ string) ([]Card, error) {
	return nil, ErrNotImplemented
}

// JoinCard returns ErrNotImplemented.
func (Unimplemented) JoinCard(_ context.Context, _ Principal, _ CardID, _ int) (Card, error) {
	return Card{}, ErrNotImplemented
}

// ExplodeCard returns ErrNotImplemented.
func (Unimplemented) ExplodeCard(_ context.Context, _ Principal, _ CardID, _ int) ([]Card, error) {
	return nil, ErrNotImplemented
}

// DeleteCard returns ErrNotImplemented.
func (Unimplemented) DeleteCard(_ context.Context, _ Principal, _ CardID, _ int) error {
	return ErrNotImplemented
}

// RepoScan returns ErrNotImplemented.
func (Unimplemented) RepoScan(_ context.Context, _ Principal, _ RepoScanInput) (RepoScan, error) {
	return RepoScan{}, ErrNotImplemented
}

// RepoImport returns ErrNotImplemented.
func (Unimplemented) RepoImport(_ context.Context, _ Principal, _ RepoImportInput) (RepoImport, error) {
	return RepoImport{}, ErrNotImplemented
}
