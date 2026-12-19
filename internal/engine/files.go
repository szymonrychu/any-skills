package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"

	"golang.org/x/text/unicode/norm"

	"github.com/szymonrychu/any-skills/internal/skillmd"
	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

const skillFile = "SKILL.md"

// putBlob stores content and keeps its row from being dropped by another
// transaction until this one ends.
func putBlob(ctx context.Context, tx *store.Tx, t skills.TenantID, content []byte) (string, error) {
	for range 3 {
		sha, _, err := tx.PutBlob(ctx, t, content)
		if err != nil {
			return "", err
		}
		held, err := tx.LockBlob(ctx, t, sha)
		if err != nil || held {
			return sha, err
		}
	}
	return "", fmt.Errorf("blob of %d bytes could not be stored", len(content))
}

// dropBlobs removes the blobs that nothing holds any more.
func dropBlobs(ctx context.Context, tx *store.Tx, t skills.TenantID, shas ...string) error {
	slices.Sort(shas)
	for _, sha := range slices.Compact(shas) {
		if err := tx.DropBlobIfUnused(ctx, t, sha); err != nil {
			return err
		}
	}
	return nil
}

// draftText is SKILL.md of the draft of s as an editor shows it: the header and
// the cards, a mention as [[skill:name]].
func (e *Engine) draftText(ctx context.Context, tx *store.Tx, t skills.TenantID, s store.Skill) (string, error) {
	doc, _, err := e.loadDoc(ctx, tx, t, s)
	if err != nil {
		return "", err
	}
	return e.editingText(ctx, tx, t, doc)
}

// editingText is the compiled doc in editing form.
func (e *Engine) editingText(ctx context.Context, tx *store.Tx, t skills.TenantID, doc skillmd.Doc) (string, error) {
	out, err := e.toEditing(ctx, tx, t, doc.Compile())
	if err != nil {
		return "", err
	}
	return out[0], nil
}

// draftStale is the refusal of a change based on an old revision of the draft of
// s (C7); it carries the current text.
func (e *Engine) draftStale(ctx context.Context, tx *store.Tx, t skills.TenantID, s store.Skill, got int) error {
	text, err := e.draftText(ctx, tx, t, s)
	if err != nil {
		return err
	}
	return &skills.StaleError{What: "the draft of " + s.Name, Got: got, Now: s.DraftRev, Text: text}
}

func textFile(text string) skills.File {
	sum := sha256.Sum256([]byte(text))
	return skills.File{FileInfo: skills.FileInfo{Path: skillFile, Size: int64(len(text)), SHA256: hex.EncodeToString(sum[:])}, Content: []byte(text)}
}

func fileInfos(files []store.FileRef) []skills.FileInfo {
	out := make([]skills.FileInfo, len(files))
	for i, f := range files {
		out[i] = skills.FileInfo{Path: f.Path, Size: f.Size, SHA256: f.SHA256, Executable: f.Executable}
	}
	return out
}

// DraftFile implements skills.Service: SKILL.md is the draft text in editing
// form, any other path a file of the draft.
func (e *Engine) DraftFile(ctx context.Context, p skills.Principal, name, path string) (out skills.File, err error) {
	err = e.read(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		t := p.TenantID
		s, err := skillNamed(ctx, tx, t, name, false)
		if err != nil {
			return err
		}
		if strings.EqualFold(path, skillFile) {
			text, err := e.draftText(ctx, tx, t, s)
			out = textFile(text)
			return err
		}
		files, err := tx.ListDraftFiles(ctx, t, s.ID)
		if err != nil {
			return err
		}
		for _, f := range files {
			if f.Path == path {
				content, err := tx.GetBlob(ctx, t, f.SHA256)
				if err != nil {
					return err
				}
				out = skills.File{FileInfo: fileInfos([]store.FileRef{f})[0], Content: content}
				return nil
			}
		}
		return skills.NotFound("file %s", path)
	})
	return out, err
}

// checkFileRoom refuses a file that would leave a skill with more than the
// allowed count or bytes, or with a file and a folder of one path.
func checkFileRoom(files []store.FileRef, in skills.FileInput) error {
	if first, _, _ := strings.Cut(in.Path, "/"); strings.HasSuffix(first, ":") || driveLetter(first) {
		return invalidf("%q: the first folder name cannot start with a drive letter and a colon or end in a colon", in.Path)
	}
	if norm.NFC.String(in.Path) != in.Path {
		return invalidf("%q is not in Unicode normal form NFC", in.Path)
	}
	count, total := 1, int64(len(in.Content))
	for _, f := range files {
		if f.Path == in.Path {
			continue
		}
		if strings.EqualFold(f.Path, in.Path) {
			return invalidf("a file named %s already exists; names must differ in more than case", f.Path)
		}
		if strings.HasPrefix(f.Path, in.Path+"/") || strings.HasPrefix(in.Path, f.Path+"/") {
			return invalidf("%s cannot be a file and a folder at once (%s)", in.Path, f.Path)
		}
		count++
		total += f.Size
	}
	if count > skills.MaxFiles {
		return invalidf("a skill holds at most %d files", skills.MaxFiles)
	}
	if total > skills.MaxSkillBytes {
		return invalidf("the files of a skill are at most %d bytes together", skills.MaxSkillBytes)
	}
	return nil
}

// PutFile implements skills.Service: sets a file of the draft.
func (e *Engine) PutFile(ctx context.Context, p skills.Principal, name string, in skills.FileInput) (out skills.Draft, err error) {
	err = e.write(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		if err := in.Validate(); err != nil {
			return err
		}
		t := p.TenantID
		s, err := e.editableSkill(ctx, tx, t, name)
		if err != nil {
			return err
		}
		if s.DraftRev != in.DraftRev {
			return e.draftStale(ctx, tx, t, s, in.DraftRev)
		}
		files, err := tx.ListDraftFiles(ctx, t, s.ID)
		if err != nil {
			return err
		}
		if err := checkFileRoom(files, in); err != nil {
			return err
		}
		sum := sha256.Sum256(in.Content)
		sha := hex.EncodeToString(sum[:])
		old := ""
		for _, f := range files {
			if f.Path != in.Path {
				continue
			}
			if f.SHA256 == sha && f.Executable == in.Executable {
				out, err = e.draftOf(ctx, tx, t, s.ID)
				return err
			}
			old = f.SHA256
		}
		if _, err := putBlob(ctx, tx, t, in.Content); err != nil {
			return err
		}
		if err := tx.SetDraftFile(ctx, t, s.ID, store.FileRef{Path: in.Path, SHA256: sha, Executable: in.Executable}); err != nil {
			return err
		}
		if old != "" && old != sha {
			if err := dropBlobs(ctx, tx, t, old); err != nil {
				return err
			}
		}
		s.DraftRev++
		s.Changed = true
		if err := tx.UpdateSkillRow(ctx, t, s); err != nil {
			return err
		}
		if err := e.event(ctx, tx, p, &s.ID, "file_put", map[string]any{"name": s.Name, "path": in.Path, "size": len(in.Content),
			"executable": in.Executable, "draft_rev": s.DraftRev}); err != nil {
			return err
		}
		out, err = e.draftOf(ctx, tx, t, s.ID)
		return err
	})
	return out, err
}

// DeleteFile implements skills.Service. The content leaves the store unless a
// version or another file holds it.
func (e *Engine) DeleteFile(ctx context.Context, p skills.Principal, name, path string, draftRev int) (out skills.Draft, err error) {
	err = e.write(ctx, p, skills.RoleWrite, func(tx *store.Tx) error {
		if err := checkRevision(draftRev); err != nil {
			return err
		}
		t := p.TenantID
		s, err := e.editableSkill(ctx, tx, t, name)
		if err != nil {
			return err
		}
		if s.DraftRev != draftRev {
			return e.draftStale(ctx, tx, t, s, draftRev)
		}
		files, err := tx.ListDraftFiles(ctx, t, s.ID)
		if err != nil {
			return err
		}
		if err := tx.DeleteDraftFile(ctx, t, s.ID, path); err != nil {
			return err
		}
		for _, f := range files {
			if f.Path == path {
				if err := dropBlobs(ctx, tx, t, f.SHA256); err != nil {
					return err
				}
			}
		}
		s.DraftRev++
		s.Changed = true
		if err := tx.UpdateSkillRow(ctx, t, s); err != nil {
			return err
		}
		if err := e.event(ctx, tx, p, &s.ID, "file_deleted", map[string]any{"name": s.Name, "path": path, "draft_rev": s.DraftRev}); err != nil {
			return err
		}
		out, err = e.draftOf(ctx, tx, t, s.ID)
		return err
	})
	return out, err
}

// sameFiles reports whether two file lists (by path) are equal.
func sameFiles(a, b []store.FileRef) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Path != b[i].Path || a[i].SHA256 != b[i].SHA256 || a[i].Executable != b[i].Executable {
			return false
		}
	}
	return true
}

func digestFiles(files []store.FileRef) []skillmd.FileRef {
	out := make([]skillmd.FileRef, len(files))
	for i, f := range files {
		out[i] = skillmd.FileRef{Path: f.Path, SHA256: f.SHA256, Executable: f.Executable}
	}
	return out
}

// driveLetter reports whether a path segment starts like a Windows drive (C:x).
func driveLetter(seg string) bool {
	return len(seg) >= 2 && seg[1] == ':' && (seg[0]|0x20 >= 'a' && seg[0]|0x20 <= 'z')
}
