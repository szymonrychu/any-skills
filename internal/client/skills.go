package client

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/wire"
)

// seg escapes one path segment; an empty one is refused, as no route has it.
func seg(what, v string) (string, error) {
	if v == "" {
		return "", fmt.Errorf("%w: %s is required", skills.ErrInvalid, what)
	}
	return url.PathEscape(v), nil
}

// filePath escapes a file path segment by segment.
func filePath(v string) (string, error) {
	parts := strings.Split(v, "/")
	for i, p := range parts {
		e, err := seg("file path", p)
		if err != nil {
			return "", err
		}
		parts[i] = e
	}
	return strings.Join(parts, "/"), nil
}

// skillPath is /skills/{name} plus rest.
func skillPath(name, rest string) (string, error) {
	n, err := seg("skill name", name)
	return "/skills/" + n + rest, err
}

func cardPath(id skills.CardID, rest string) string {
	return "/cards/" + strconv.FormatInt(int64(id), 10) + rest
}

func qInt(k string, n int) url.Values { return url.Values{k: {strconv.Itoa(n)}} }

// getJSON fetches path into a T.
func getJSON[T any](s *Service, ctx context.Context, method, path string, q url.Values, in any) (v T, err error) {
	return v, s.call(ctx, method, path, q, in, &v)
}

// Categories implements skills.Service.
func (s *Service) Categories(ctx context.Context, _ skills.Principal) ([]skills.Category, error) {
	return getJSON[[]skills.Category](s, ctx, http.MethodGet, "/categories", nil, nil)
}

// CreateCategory implements skills.Service.
func (s *Service) CreateCategory(ctx context.Context, _ skills.Principal, name string) (skills.Category, error) {
	return getJSON[skills.Category](s, ctx, http.MethodPost, "/categories", nil, map[string]string{"name": name})
}

// UpdateCategory implements skills.Service.
func (s *Service) UpdateCategory(ctx context.Context, _ skills.Principal, name, newName string, rev int) (skills.Category, error) {
	n, err := seg("category name", name)
	if err != nil {
		return skills.Category{}, err
	}
	return getJSON[skills.Category](s, ctx, http.MethodPatch, "/categories/"+n, nil, map[string]any{"name": newName, "rev": rev})
}

// DeleteCategory implements skills.Service.
func (s *Service) DeleteCategory(ctx context.Context, _ skills.Principal, name string, rev int) error {
	n, err := seg("category name", name)
	if err != nil {
		return err
	}
	return s.call(ctx, http.MethodDelete, "/categories/"+n, qInt("rev", rev), nil, nil)
}

// Skills implements skills.Service.
func (s *Service) Skills(ctx context.Context, _ skills.Principal, f skills.SkillFilter) ([]skills.SkillSummary, error) {
	q := url.Values{}
	if f.Category != "" {
		q.Set("category", f.Category)
	}
	if f.Drafts {
		q.Set("drafts", "1")
	}
	return getJSON[[]skills.SkillSummary](s, ctx, http.MethodGet, "/skills", q, nil)
}

// SearchSkills implements skills.Service.
func (s *Service) SearchSkills(ctx context.Context, _ skills.Principal, query string, limit int) ([]skills.SkillSummary, error) {
	q := url.Values{"q": {query}, "limit": {strconv.Itoa(limit)}}
	return getJSON[[]skills.SkillSummary](s, ctx, http.MethodGet, "/skills", q, nil)
}

// GetSkill implements skills.Service.
func (s *Service) GetSkill(ctx context.Context, _ skills.Principal, name string, version int) (skills.SkillDoc, error) {
	p, err := skillPath(name, "")
	if err != nil {
		return skills.SkillDoc{}, err
	}
	return getJSON[skills.SkillDoc](s, ctx, http.MethodGet, p, qInt("version", version), nil)
}

// getFile reads a file answer: the raw bytes and the metadata headers.
func (s *Service) getFile(ctx context.Context, path string, q url.Values) (skills.File, error) {
	resp, err := s.send(ctx, http.MethodGet, path, q, nil, "")
	if err != nil {
		return skills.File{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	content, err := io.ReadAll(io.LimitReader(resp.Body, wire.MaxFileBody+1))
	if err != nil {
		return skills.File{}, err
	}
	if len(content) > wire.MaxFileBody {
		return skills.File{}, fmt.Errorf("remote file is larger than %d bytes", wire.MaxFileBody)
	}
	h := resp.Header
	p, err := url.PathUnescape(h.Get(wire.FilePathHeader))
	if err != nil || p == "" {
		return skills.File{}, fmt.Errorf("remote sent no valid file path")
	}
	size, err := strconv.ParseInt(h.Get(wire.FileSizeHeader), 10, 64)
	if err != nil || size != int64(len(content)) {
		return skills.File{}, fmt.Errorf("remote sent a file size that is not the length of its body")
	}
	exec, err := strconv.ParseBool(h.Get(wire.FileExecutableHeader))
	if err != nil {
		return skills.File{}, fmt.Errorf("remote sent a bad executable flag")
	}
	sha := h.Get(wire.FileSHAHeader)
	if sha == "" {
		return skills.File{}, fmt.Errorf("remote sent no sha256 for the file")
	}
	return skills.File{FileInfo: skills.FileInfo{Path: p, Size: size, SHA256: sha, Executable: exec}, Content: content}, nil
}

// GetFile implements skills.Service.
func (s *Service) GetFile(ctx context.Context, _ skills.Principal, name, path string, version int) (skills.File, error) {
	p, err := skillPath(name, "/files/")
	if err != nil {
		return skills.File{}, err
	}
	fp, err := filePath(path)
	if err != nil {
		return skills.File{}, err
	}
	return s.getFile(ctx, p+fp, qInt("version", version))
}

// Versions implements skills.Service.
func (s *Service) Versions(ctx context.Context, _ skills.Principal, name string) ([]skills.Version, error) {
	p, err := skillPath(name, "/versions")
	if err != nil {
		return nil, err
	}
	return getJSON[[]skills.Version](s, ctx, http.MethodGet, p, nil, nil)
}

// Graph implements skills.Service.
func (s *Service) Graph(ctx context.Context, _ skills.Principal, drafts bool) (skills.Graph, error) {
	q := url.Values{}
	if drafts {
		q.Set("drafts", "1")
	}
	return getJSON[skills.Graph](s, ctx, http.MethodGet, "/graph", q, nil)
}

// Closure implements skills.Service.
func (s *Service) Closure(ctx context.Context, _ skills.Principal, names []string) (skills.Closure, error) {
	return getJSON[skills.Closure](s, ctx, http.MethodGet, "/closure", url.Values{"skill": names}, nil)
}

// ToolSync implements skills.Service.
func (s *Service) ToolSync(ctx context.Context, _ skills.Principal, server string, tools []skills.ToolIn) error {
	sv, err := seg("server", server)
	if err != nil {
		return err
	}
	return s.call(ctx, http.MethodPut, "/tools/"+sv, nil, map[string]any{"tools": tools}, nil)
}

// ToolRename implements skills.Service.
func (s *Service) ToolRename(ctx context.Context, _ skills.Principal, server, from, to string) error {
	sv, err := seg("server", server)
	if err != nil {
		return err
	}
	n, err := seg("tool name", from)
	if err != nil {
		return err
	}
	return s.call(ctx, http.MethodPost, "/tools/"+sv+"/"+n+"/rename", nil, map[string]string{"to": to}, nil)
}

// ToolList implements skills.Service.
func (s *Service) ToolList(ctx context.Context, _ skills.Principal, server string) ([]skills.Tool, error) {
	q := url.Values{}
	if server != "" {
		q.Set("server", server)
	}
	return getJSON[[]skills.Tool](s, ctx, http.MethodGet, "/tools", q, nil)
}

// History implements skills.Service. Newest first; with After and no Before,
// the oldest Limit events above After, to poll forward without gaps.
func (s *Service) History(ctx context.Context, _ skills.Principal, f skills.HistoryFilter) ([]skills.Event, error) {
	q := url.Values{"limit": {strconv.Itoa(f.Limit)}, "after": {strconv.FormatInt(f.After, 10)}, "before": {strconv.FormatInt(f.Before, 10)}}
	if f.Skill != "" {
		q.Set("skill", f.Skill)
	}
	return getJSON[[]skills.Event](s, ctx, http.MethodGet, "/history", q, nil)
}

// CreateSkill implements skills.Service.
func (s *Service) CreateSkill(ctx context.Context, _ skills.Principal, in skills.SkillInput) (skills.Draft, error) {
	return getJSON[skills.Draft](s, ctx, http.MethodPost, "/skills", nil, in)
}

// UpdateSkill implements skills.Service.
func (s *Service) UpdateSkill(ctx context.Context, _ skills.Principal, name string, in skills.SkillPatch) (skills.Draft, error) {
	p, err := skillPath(name, "")
	if err != nil {
		return skills.Draft{}, err
	}
	return getJSON[skills.Draft](s, ctx, http.MethodPatch, p, nil, in)
}

// DeleteSkill implements skills.Service.
func (s *Service) DeleteSkill(ctx context.Context, _ skills.Principal, name string, rev int) error {
	p, err := skillPath(name, "")
	if err != nil {
		return err
	}
	return s.call(ctx, http.MethodDelete, p, qInt("rev", rev), nil, nil)
}

// PutSkill implements skills.Service.
func (s *Service) PutSkill(ctx context.Context, _ skills.Principal, in skills.PutInput) (skills.Version, error) {
	p, err := skillPath(in.Name, "")
	if err != nil {
		return skills.Version{}, err
	}
	return getJSON[skills.Version](s, ctx, http.MethodPut, p, nil, in)
}

// GetDraft implements skills.Service.
func (s *Service) GetDraft(ctx context.Context, _ skills.Principal, name string) (skills.Draft, error) {
	p, err := skillPath(name, "/draft")
	if err != nil {
		return skills.Draft{}, err
	}
	return getJSON[skills.Draft](s, ctx, http.MethodGet, p, nil, nil)
}

// DraftFile implements skills.Service.
func (s *Service) DraftFile(ctx context.Context, _ skills.Principal, name, path string) (skills.File, error) {
	p, err := skillPath(name, "/draft/files/")
	if err != nil {
		return skills.File{}, err
	}
	fp, err := filePath(path)
	if err != nil {
		return skills.File{}, err
	}
	return s.getFile(ctx, p+fp, nil)
}

// PutFile implements skills.Service.
func (s *Service) PutFile(ctx context.Context, _ skills.Principal, name string, in skills.FileInput) (d skills.Draft, err error) {
	p, err := skillPath(name, "/draft/files/")
	if err != nil {
		return d, err
	}
	fp, err := filePath(in.Path)
	if err != nil {
		return d, err
	}
	q := qInt("draft_rev", in.DraftRev)
	if in.Executable {
		q.Set("executable", "1")
	}
	resp, err := s.send(ctx, http.MethodPut, p+fp, q, bytes.NewReader(in.Content), "application/octet-stream")
	if err != nil {
		return d, err
	}
	defer func() { _ = resp.Body.Close() }()
	return d, decodeBody(resp, &d)
}

// DeleteFile implements skills.Service.
func (s *Service) DeleteFile(ctx context.Context, _ skills.Principal, name, path string, draftRev int) (skills.Draft, error) {
	p, err := skillPath(name, "/draft/files/")
	if err != nil {
		return skills.Draft{}, err
	}
	fp, err := filePath(path)
	if err != nil {
		return skills.Draft{}, err
	}
	return getJSON[skills.Draft](s, ctx, http.MethodDelete, p+fp, qInt("draft_rev", draftRev), nil)
}

// ImportOutline implements skills.Service.
func (s *Service) ImportOutline(ctx context.Context, _ skills.Principal, name, fileName, markdown string, draftRev int) (skills.Draft, error) {
	p, err := skillPath(name, "/draft/outline")
	if err != nil {
		return skills.Draft{}, err
	}
	in := map[string]any{"file_name": fileName, "markdown": markdown, "draft_rev": draftRev}
	return getJSON[skills.Draft](s, ctx, http.MethodPut, p, nil, in)
}

// Changes implements skills.Service.
func (s *Service) Changes(ctx context.Context, _ skills.Principal, name string) (skills.Changes, error) {
	p, err := skillPath(name, "/draft/changes")
	if err != nil {
		return skills.Changes{}, err
	}
	return getJSON[skills.Changes](s, ctx, http.MethodGet, p, nil, nil)
}

// Publish implements skills.Service.
func (s *Service) Publish(ctx context.Context, _ skills.Principal, name string, in skills.PublishInput) (skills.Version, error) {
	p, err := skillPath(name, "/publish")
	if err != nil {
		return skills.Version{}, err
	}
	return getJSON[skills.Version](s, ctx, http.MethodPost, p, nil, in)
}

// Restore implements skills.Service.
func (s *Service) Restore(ctx context.Context, _ skills.Principal, name string, version, draftRev int) (skills.Draft, error) {
	p, err := skillPath(name, "/restore")
	if err != nil {
		return skills.Draft{}, err
	}
	return getJSON[skills.Draft](s, ctx, http.MethodPost, p, nil, map[string]int{"version": version, "draft_rev": draftRev})
}

// DeletedSkills implements skills.Service.
func (s *Service) DeletedSkills(ctx context.Context, _ skills.Principal) ([]skills.DeletedSkill, error) {
	return getJSON[[]skills.DeletedSkill](s, ctx, http.MethodGet, "/deleted", nil, nil)
}

// UndeleteSkill implements skills.Service.
func (s *Service) UndeleteSkill(ctx context.Context, _ skills.Principal, id skills.SkillID, in skills.UndeleteInput) (skills.Draft, error) {
	return getJSON[skills.Draft](s, ctx, http.MethodPost, "/deleted/"+strconv.FormatInt(int64(id), 10)+"/restore", nil, in)
}

// AddCard implements skills.Service.
func (s *Service) AddCard(ctx context.Context, _ skills.Principal, name string, in skills.CardInput) (skills.Card, error) {
	p, err := skillPath(name, "/cards")
	if err != nil {
		return skills.Card{}, err
	}
	return getJSON[skills.Card](s, ctx, http.MethodPost, p, nil, in)
}

// AddCardTree implements skills.Service.
func (s *Service) AddCardTree(ctx context.Context, _ skills.Principal, name string, parent skills.CardID, nodes []skills.CardNode) ([]skills.Card, error) {
	p, err := skillPath(name, "/cards/tree")
	if err != nil {
		return nil, err
	}
	return getJSON[[]skills.Card](s, ctx, http.MethodPost, p, nil, map[string]any{"parent": parent, "nodes": nodes})
}

// GetCard implements skills.Service.
func (s *Service) GetCard(ctx context.Context, _ skills.Principal, id skills.CardID) (skills.Card, string, error) {
	var out struct {
		Card  skills.Card `json:"card"`
		Skill string      `json:"skill"`
	}
	err := s.call(ctx, http.MethodGet, cardPath(id, ""), nil, nil, &out)
	return out.Card, out.Skill, err
}

// UpdateCard implements skills.Service.
func (s *Service) UpdateCard(ctx context.Context, _ skills.Principal, id skills.CardID, in skills.CardPatch) (skills.Card, error) {
	return getJSON[skills.Card](s, ctx, http.MethodPatch, cardPath(id, ""), nil, in)
}

// MoveCard implements skills.Service.
func (s *Service) MoveCard(ctx context.Context, _ skills.Principal, id skills.CardID, in skills.CardMove) (skills.Card, error) {
	return getJSON[skills.Card](s, ctx, http.MethodPost, cardPath(id, "/move"), nil, in)
}

// SplitCard implements skills.Service.
func (s *Service) SplitCard(ctx context.Context, _ skills.Principal, id skills.CardID, rev, offset int, title string) ([]skills.Card, error) {
	return getJSON[[]skills.Card](s, ctx, http.MethodPost, cardPath(id, "/split"), nil, map[string]any{"rev": rev, "offset": offset, "title": title})
}

// JoinCard implements skills.Service.
func (s *Service) JoinCard(ctx context.Context, _ skills.Principal, id skills.CardID, rev int) (skills.Card, error) {
	return getJSON[skills.Card](s, ctx, http.MethodPost, cardPath(id, "/join"), nil, map[string]int{"rev": rev})
}

// ExplodeCard implements skills.Service.
func (s *Service) ExplodeCard(ctx context.Context, _ skills.Principal, id skills.CardID, rev int) ([]skills.Card, error) {
	return getJSON[[]skills.Card](s, ctx, http.MethodPost, cardPath(id, "/explode"), nil, map[string]int{"rev": rev})
}

// DeleteCard implements skills.Service.
func (s *Service) DeleteCard(ctx context.Context, _ skills.Principal, id skills.CardID, rev int) error {
	return s.call(ctx, http.MethodDelete, cardPath(id, ""), qInt("rev", rev), nil, nil)
}

// RepoScan implements skills.Service.
func (s *Service) RepoScan(ctx context.Context, _ skills.Principal, in skills.RepoScanInput) (skills.RepoScan, error) {
	return getJSON[skills.RepoScan](s, ctx, http.MethodPost, "/repos/scan", nil, in)
}

// RepoImport implements skills.Service.
func (s *Service) RepoImport(ctx context.Context, _ skills.Principal, in skills.RepoImportInput) (skills.RepoImport, error) {
	return getJSON[skills.RepoImport](s, ctx, http.MethodPost, "/repos/import", nil, in)
}
