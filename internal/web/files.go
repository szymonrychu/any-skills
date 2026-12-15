package web

import (
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// registerFiles adds the supporting files of a skill: upload, replace, the
// executable mark, delete, and the download of one file.
func registerFiles(page pageRegistrar) {
	page("POST /skills/{name}/files", (*handler).fileSave)
	page("POST /skills/{name}/files/delete", (*handler).fileDelete)
	page("GET /skills/{name}/files/{path...}", (*handler).fileGet)
}

func asStale(err error, out **skills.StaleError) bool { return errors.As(err, out) }

// readAll reads at most max bytes of r and refuses more.
func readAll(r io.Reader, max int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, max+1))
	if err != nil {
		return nil, skills.Refused(skills.ErrInvalid, "the file could not be read: send it again")
	}
	if int64(len(b)) > max {
		return nil, skills.Refused(skills.ErrInvalid, "the file is over "+strconv.FormatInt(max, 10)+" bytes")
	}
	return b, nil
}

// fileSave stores an uploaded file at path (the file's own name when path is
// empty). Without an upload it changes the executable mark of the file at path.
// The size, the path and the room are checked before anything is stored.
func (h *handler) fileSave(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	name := r.PathValue("name")
	rev, err := strconv.Atoi(r.PostFormValue("draft_rev"))
	if err != nil {
		return skills.ErrInvalid
	}
	exec := r.PostFormValue("executable") != ""
	path := strings.TrimSpace(r.PostFormValue("path"))
	var content []byte
	f, head, err := r.FormFile("file")
	switch {
	case errors.Is(err, http.ErrMissingFile):
		if path == "" {
			return h.flashOn(w, r, p, name, skills.Refused(skills.ErrInvalid, "choose a file to upload"))
		}
		cur, err := h.o.Service.DraftFile(r.Context(), p, name, path)
		if err != nil {
			return h.flashOn(w, r, p, name, err)
		}
		content = cur.Content
	case err != nil:
		return h.flashOn(w, r, p, name, skills.Refused(skills.ErrInvalid, "the file could not be read: send it again"))
	default:
		defer func() { _ = f.Close() }()
		if path == "" {
			path = head.Filename
		}
		if content, err = readUpload(f, head); err != nil {
			return h.flashOn(w, r, p, name, err)
		}
	}
	in := skills.FileInput{Path: path, Content: content, Executable: exec, DraftRev: rev}
	if err := in.Validate(); err != nil {
		return h.flashOn(w, r, p, name, err)
	}
	if _, err := h.o.Service.PutFile(r.Context(), p, name, in); err != nil {
		return h.flashOn(w, r, p, name, err)
	}
	http.Redirect(w, r, skillURL(name), http.StatusSeeOther)
	return nil
}

func readUpload(f multipart.File, head *multipart.FileHeader) ([]byte, error) {
	if head.Size > skills.MaxFileBytes {
		return nil, skills.Refused(skills.ErrInvalid, head.Filename+" is over "+strconv.Itoa(skills.MaxFileBytes)+" bytes")
	}
	return readAll(f, skills.MaxFileBytes)
}

func (h *handler) fileDelete(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	name := r.PathValue("name")
	rev, err := strconv.Atoi(r.PostFormValue("draft_rev"))
	if err != nil {
		return skills.ErrInvalid
	}
	if _, err := h.o.Service.DeleteFile(r.Context(), p, name, r.PostFormValue("path"), rev); err != nil {
		return h.flashOn(w, r, p, name, err)
	}
	http.Redirect(w, r, skillURL(name), http.StatusSeeOther)
	return nil
}

// fileGet serves one file: a writer gets the draft file (or a published
// version's with ?version=), a reader the published one. Text is sent as
// text/plain whatever its name, so HTML and SVG are shown as source and never
// rendered; anything else is an attachment of type octet-stream.
func (h *handler) fileGet(p skills.Principal, w http.ResponseWriter, r *http.Request) error {
	name, path := r.PathValue("name"), r.PathValue("path")
	c, err := h.capsOf(r.Context(), p)
	if err != nil {
		return err
	}
	version := 0
	if s := r.URL.Query().Get("version"); s != "" {
		if version, err = strconv.Atoi(s); err != nil || version < 1 {
			return skills.NotFound("version %s", s)
		}
	}
	var file skills.File
	if c.Write && version == 0 {
		file, err = h.o.Service.DraftFile(r.Context(), p, name, path)
	} else {
		file, err = h.o.Service.GetFile(r.Context(), p, name, path, version)
	}
	if err != nil {
		return err
	}
	if isText(file.Content) && r.URL.Query().Get("download") == "" {
		sendBytes(w, path, "text/plain; charset=utf-8", "inline", file.Content)
		return nil
	}
	sendBytes(w, path, "application/octet-stream", "attachment", file.Content)
	return nil
}

// isText reports whether b is UTF-8 text without a NUL byte.
func isText(b []byte) bool {
	return utf8.Valid(b) && !strings.ContainsRune(string(b), 0)
}

// fileURL is the address of a file of a skill: every segment of the path
// escaped, so #, ?, % and spaces stay part of the name.
func fileURL(skill, path string) string {
	parts := strings.Split(path, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return skillURL(skill) + "/files/" + strings.Join(parts, "/")
}
