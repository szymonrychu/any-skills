package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/szymonrychu/any-skills/internal/skillmd"
	"github.com/szymonrychu/any-skills/internal/skills"
)

// localError is a failure of the command's own files, shown as it is.
type localError struct{ Err error }

func (e *localError) Error() string { return e.Err.Error() }
func (e *localError) Unwrap() error { return e.Err }

// publicError turns the error of a service call into what a person may read:
// the typed errors written for the caller show their own text, every other
// error of the service only a fixed word, as it may wrap store or driver text.
// Usage, config, local file and network errors are the command's own and pass.
func publicError(err error, remote bool) error {
	if err == nil {
		return nil
	}
	var (
		usage   *UsageError
		cfg     *ConfigError
		local   *localError
		refusal *skills.Refusal
		stale   *skills.StaleError
		ment    *skills.MentionedError
		unknown *skills.UnknownSkillError
		check   *skills.CheckError
		subject *skills.SubjectError
		netErr  net.Error
		urlErr  *url.Error
		kept    *keptNothing
	)
	pass := func(text string) error { return &publicErr{text: text, err: err} }
	switch {
	case errors.As(err, &usage), errors.As(err, &cfg), errors.As(err, &local):
		return err
	case errors.As(err, &kept):
		inner := publicError(kept.err, remote)
		note := "; nothing was kept: files this put added were removed, files it replaced were put back"
		if kept.undoFail {
			note = "; the draft may still hold files of this put: check it"
		}
		return &publicErr{text: inner.Error() + note, err: inner}
	case remote && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.As(err, &netErr) || errors.As(err, &urlErr)):
		// The text names the user's own server address.
		return err
	case errors.Is(err, skills.ErrUnauthenticated):
		return pass("unauthenticated: run any-skills login")
	case errors.As(err, &stale):
		return pass(stale.Error())
	case errors.As(err, &ment):
		return pass(ment.Error())
	case errors.As(err, &unknown):
		return pass(unknown.Error())
	case errors.As(err, &check):
		return pass(check.Error())
	case errors.As(err, &refusal) && refusal.Kind != nil:
		return pass(refusal.Text)
	case errors.As(err, &subject) && (errors.Is(subject, skills.ErrNotFound) || errors.Is(subject, skills.ErrExists)):
		return pass(subject.Error())
	}
	for _, m := range []struct {
		kind error
		text string
	}{
		{skills.ErrForbidden, "forbidden"},
		{skills.ErrNotFound, "not found"},
		{skills.ErrExists, "already exists"},
		{skills.ErrInvalid, "invalid input"},
		{skills.ErrConflict, "conflict"},
		{skills.ErrNotImplemented, "not implemented"},
	} {
		if errors.Is(err, m.kind) {
			return pass(m.text)
		}
	}
	slog.Debug("service call failed", "error", err)
	return pass("internal error")
}

// keptNothing marks the failure of a put that undid its own changes.
type keptNothing struct {
	err      error
	undoFail bool // the changes could not all be undone
}

func (e *keptNothing) Error() string { return e.err.Error() }
func (e *keptNothing) Unwrap() error { return e.err }

// publicErr shows text and keeps err for errors.Is.
type publicErr struct {
	text string
	err  error
}

func (e *publicErr) Error() string { return e.text }
func (e *publicErr) Unwrap() error { return e.err }

// run opens the service for one command and runs f; its errors print as
// publicError says.
func run(cmd *cobra.Command, f func(ctx context.Context, svc skills.Service, p skills.Principal) error) (err error) {
	svc, p, closeFn, err := openService(cmd)
	if err != nil {
		return publicError(err, false)
	}
	// Only the remote client answers Whoami: it is the one that talks to the user's own server.
	_, remote := svc.(remoteWhoami)
	defer func() { err = publicError(errors.Join(err, closeFn()), remote) }()
	return f(cmd.Context(), svc, p)
}

func newSkillCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "skill", Short: "List, read, write, publish, export, delete and import skills"}
	cmd.AddCommand(newSkillListCmd(), newSkillGetCmd(), newSkillPutCmd(), newSkillPublishCmd(), newSkillExportCmd(),
		newSkillDeleteCmd(), newSkillVersionsCmd(), newSkillRestoreCmd(), newSkillScanCmd(), newSkillImportCmd())
	return cmd
}

func newSkillListCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List published skills, or search them",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			category, _ := cmd.Flags().GetString("category")
			drafts, _ := cmd.Flags().GetBool("drafts")
			query, _ := cmd.Flags().GetString("search")
			limit, _ := cmd.Flags().GetInt("limit")
			return run(cmd, func(ctx context.Context, svc skills.Service, p skills.Principal) error {
				var list []skills.SkillSummary
				var err error
				if query != "" {
					list, err = svc.SearchSkills(ctx, p, query, limit)
				} else {
					list, err = svc.Skills(ctx, p, skills.SkillFilter{Category: category, Drafts: drafts})
				}
				if err != nil {
					return err
				}
				if list == nil {
					list = []skills.SkillSummary{}
				}
				return printResult(cmd, list, func(w io.Writer) error {
					for _, s := range list {
						mark := ""
						if s.Changed {
							mark = "*"
						}
						if _, err := fmt.Fprintf(w, "%s\t%s\tv%d%s\t%s\n", s.Name, s.Category, s.Version, mark, s.Line()); err != nil {
							return err
						}
					}
					return nil
				})
			})
		},
	}
	cmd.Flags().String("category", "", "only skills of this category")
	cmd.Flags().Bool("drafts", false, "list drafts too, with unpublished changes marked * (needs the writer role)")
	cmd.Flags().String("search", "", "search names, descriptions and texts instead of listing")
	cmd.Flags().Int("limit", 20, "most results of a search")
	return cmd
}

func newSkillGetCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "get <name>",
		Short: "Print the SKILL.md of a published version, or one of its files",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			version, _ := cmd.Flags().GetInt("version")
			file, _ := cmd.Flags().GetString("file")
			return run(cmd, func(ctx context.Context, svc skills.Service, p skills.Principal) error {
				if file != "" {
					f, err := svc.GetFile(ctx, p, args[0], file, version)
					if err != nil {
						return err
					}
					return printResult(cmd, f, func(w io.Writer) error { _, err := w.Write(f.Content); return err })
				}
				doc, err := svc.GetSkill(ctx, p, args[0], version)
				if err != nil {
					return err
				}
				return printResult(cmd, doc, func(w io.Writer) error { _, err := io.WriteString(w, doc.Markdown); return err })
			})
		},
	}
	cmd.Flags().Int("version", 0, "a published version (default: the current one)")
	cmd.Flags().String("file", "", "print this supporting file instead of SKILL.md")
	return cmd
}

func newSkillPutCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "put <name> <SKILL.md | folder | ->",
		Short: "Create a skill or replace its text from a file, a skill folder or stdin, and publish it",
		Long: `Create the skill, or replace the draft of an existing one, and publish it as one
new version. The source is a SKILL.md file, "-" for stdin, or a folder that holds
SKILL.md and the supporting files of the skill (files not in the folder stay).

A new skill needs a category; its description comes from --description or from
the header of the file. An existing skill needs --draft-rev, the revision of its
draft as shown by 'skill list --drafts -o json' or in the refusal of this
command, so a put never overwrites changes it has not seen.`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runPut(cmd, args[0], args[1])
		},
	}
	cmd.Flags().String("description", "", "description (default: the one in the file's header)")
	cmd.Flags().String("trigger", "", "trigger line")
	cmd.Flags().String("category", "", "category (required for a new skill)")
	cmd.Flags().Int("draft-rev", 0, "revision of the existing draft to replace")
	cmd.Flags().String("note", "", "note of the new version")
	return cmd
}

// putFile is one supporting file read from a skill folder.
type putFile struct {
	path       string
	content    []byte
	executable bool
}

func runPut(cmd *cobra.Command, name, source string) error {
	description, _ := cmd.Flags().GetString("description")
	trigger, _ := cmd.Flags().GetString("trigger")
	category, _ := cmd.Flags().GetString("category")
	draftRev, _ := cmd.Flags().GetInt("draft-rev")
	note, _ := cmd.Flags().GetString("note")
	markdown, files, err := readSkillSource(cmd, source)
	if err != nil {
		return err
	}
	if description == "" {
		if doc, perr := skillmd.Parse(markdown, name); perr == nil {
			if h, herr := skillmd.ReadHeader(doc.Header); herr == nil {
				description = h.Description
			}
		}
	}
	in := skills.PutInput{SkillInput: skills.SkillInput{Name: name, Description: description, Trigger: trigger, Category: category, Markdown: markdown}, DraftRev: draftRev, Note: note}
	return run(cmd, func(ctx context.Context, svc skills.Service, p skills.Principal) error {
		var v skills.Version
		if len(files) == 0 {
			var err error
			if v, err = svc.PutSkill(ctx, p, in); err != nil {
				return err
			}
		} else {
			var err error
			if v, err = putWithFiles(ctx, svc, p, in, files); err != nil {
				return err
			}
		}
		return printResult(cmd, v, func(w io.Writer) error {
			_, err := fmt.Fprintf(w, "published %s version %d\n", v.Skill, v.Version)
			return err
		})
	})
}

// putWithFiles stores the files in the draft first and the text last, so the
// one publish of PutSkill holds both and no version lacks the files. If
// anything fails, the draft is put back as it was: files this put added are
// deleted, files it replaced get their old content, a skill it created is
// deleted.
func putWithFiles(ctx context.Context, svc skills.Service, p skills.Principal, in skills.PutInput, files []putFile) (v skills.Version, err error) {
	d, err := svc.GetDraft(ctx, p, in.Name)
	isNew := errors.Is(err, skills.ErrNotFound)
	switch {
	case isNew:
		// A new skill: create it from the text, add the files, publish once.
		if in.Category == "" || in.Description == "" {
			return v, svcInvalid("give a category and a description: " + in.Name + " is a new skill")
		}
		d, err = svc.CreateSkill(ctx, p, in.SkillInput)
		if err != nil {
			return v, err
		}
	case err != nil:
		return v, err
	case in.DraftRev == 0:
		return v, svcConflict(fmt.Sprintf("%s exists: pass draft_rev (now %d) to replace its draft", in.Name, d.DraftRev))
	}
	before := map[string]skills.FileInfo{}
	for _, f := range d.Files {
		before[f.Path] = f
	}
	old := map[string][]byte{} // content of the files this put replaced
	var added []string
	touched := false
	defer func() {
		if err == nil || (!touched && !isNew) {
			return
		}
		err = &keptNothing{err: err, undoFail: undoPut(ctx, svc, p, in.Name, isNew, old, before, added) != nil}
	}()
	rev := in.DraftRev
	if isNew {
		rev = d.DraftRev
	}
	for _, f := range files {
		if _, ok := before[f.path]; ok {
			prev, ferr := svc.DraftFile(ctx, p, in.Name, f.path)
			if ferr != nil {
				return v, ferr
			}
			old[f.path] = prev.Content
		}
		if d, err = svc.PutFile(ctx, p, in.Name, skills.FileInput{Path: f.path, Content: f.content, Executable: f.executable, DraftRev: rev}); err != nil {
			return v, err
		}
		touched = true
		if _, ok := before[f.path]; !ok {
			added = append(added, f.path)
		}
		rev = d.DraftRev
	}
	if isNew {
		return svc.Publish(ctx, p, in.Name, skills.PublishInput{DraftRev: rev, Note: in.Note})
	}
	return svc.PutSkill(ctx, p, skills.PutInput{SkillInput: in.SkillInput, DraftRev: rev, Note: in.Note})
}

// undoPut puts the draft back as it was before putWithFiles; what it cannot
// undo is returned.
func undoPut(ctx context.Context, svc skills.Service, p skills.Principal, name string, isNew bool, old map[string][]byte, before map[string]skills.FileInfo, added []string) error {
	d, err := svc.GetDraft(ctx, p, name)
	if err != nil {
		return err
	}
	if isNew {
		return svc.DeleteSkill(ctx, p, name, d.Rev)
	}
	var errs []error
	rev := d.DraftRev
	for _, path := range added {
		if d, err = svc.DeleteFile(ctx, p, name, path, rev); err != nil {
			errs = append(errs, err)
			continue
		}
		rev = d.DraftRev
	}
	for path, content := range old {
		if d, err = svc.PutFile(ctx, p, name, skills.FileInput{Path: path, Content: content, Executable: before[path].Executable, DraftRev: rev}); err != nil {
			errs = append(errs, err)
			continue
		}
		rev = d.DraftRev
	}
	return errors.Join(errs...)
}

func svcInvalid(text string) error  { return skills.Refused(skills.ErrInvalid, text) }
func svcConflict(text string) error { return skills.Refused(skills.ErrConflict, text) }

// readSkillSource reads SKILL.md from a file, stdin ("-") or a skill folder.
func readSkillSource(cmd *cobra.Command, source string) (string, []putFile, error) {
	if source == "-" {
		b, err := io.ReadAll(cmd.InOrStdin())
		return string(b), nil, localWrap(err)
	}
	st, err := os.Stat(source)
	if err != nil {
		return "", nil, &localError{err}
	}
	if !st.IsDir() {
		b, err := os.ReadFile(source)
		return string(b), nil, localWrap(err)
	}
	b, err := os.ReadFile(filepath.Join(source, "SKILL.md"))
	if err != nil {
		return "", nil, &localError{err}
	}
	var files []putFile
	err = filepath.WalkDir(source, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "SKILL.md" {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s is not a regular file; skill folders hold regular files only", rel)
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		files = append(files, putFile{path: rel, content: content, executable: info.Mode()&0o111 != 0})
		return nil
	})
	if err != nil {
		return "", nil, &localError{err}
	}
	return string(b), files, nil
}

func localWrap(err error) error {
	if err == nil {
		return nil
	}
	return &localError{err}
}

func newSkillPublishCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "publish <name>",
		Short: "Publish the draft of a skill as the next version",
		Long: `Publish the draft as the next version. Without --draft-rev the draft as it is now
is published. --override publishes over a failed publish check and needs the
admin role.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rev, _ := cmd.Flags().GetInt("draft-rev")
			note, _ := cmd.Flags().GetString("note")
			override, _ := cmd.Flags().GetBool("override")
			return run(cmd, func(ctx context.Context, svc skills.Service, p skills.Principal) error {
				if rev == 0 {
					d, err := svc.GetDraft(ctx, p, args[0])
					if err != nil {
						return err
					}
					rev = d.DraftRev
				}
				v, err := svc.Publish(ctx, p, args[0], skills.PublishInput{DraftRev: rev, Note: note, Override: override})
				if err != nil {
					return err
				}
				return printResult(cmd, v, func(w io.Writer) error {
					_, err := fmt.Fprintf(w, "published %s version %d\n", v.Skill, v.Version)
					return err
				})
			})
		},
	}
	cmd.Flags().Int("draft-rev", 0, "revision of the draft to publish (default: the current one)")
	cmd.Flags().String("note", "", "note of the new version")
	cmd.Flags().Bool("override", false, "publish over a failed publish check (admin only)")
	return cmd
}

func newSkillDeleteCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete <name>",
		Short: "Delete a skill; its cards, files and versions are kept",
		Long: `Delete a skill. Nothing is lost: its cards, files and versions are kept, and an
admin can bring it back in the web UI. A skill that other skills mention cannot
be deleted until the mentions are gone.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rev, _ := cmd.Flags().GetInt("rev")
			return run(cmd, func(ctx context.Context, svc skills.Service, p skills.Principal) error {
				if rev == 0 {
					d, err := svc.GetDraft(ctx, p, args[0])
					if err != nil {
						return err
					}
					rev = d.Rev
				}
				if err := svc.DeleteSkill(ctx, p, args[0], rev); err != nil {
					return err
				}
				return printResult(cmd, map[string]string{"deleted": args[0]}, func(w io.Writer) error {
					_, err := fmt.Fprintf(w, "deleted %s (kept; an admin can bring it back in the web UI)\n", args[0])
					return err
				})
			})
		},
	}
	cmd.Flags().Int("rev", 0, "revision of the skill (default: the current one)")
	return cmd
}

func newSkillVersionsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "versions <name>",
		Short: "List the published versions of a skill, newest first",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return run(cmd, func(ctx context.Context, svc skills.Service, p skills.Principal) error {
				vs, err := svc.Versions(ctx, p, args[0])
				if err != nil {
					return err
				}
				if vs == nil {
					vs = []skills.Version{}
				}
				return printResult(cmd, vs, func(w io.Writer) error {
					for _, v := range vs {
						if _, err := fmt.Fprintf(w, "v%d\t%s\t%s\t%s\n", v.Version, v.At.UTC().Format(time.RFC3339), v.By, v.Note); err != nil {
							return err
						}
					}
					return nil
				})
			})
		},
	}
}

func newSkillRestoreCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "restore <name> --version N",
		Short: "Load an older version into the draft (publish it to make it current)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			version, _ := cmd.Flags().GetInt("version")
			rev, _ := cmd.Flags().GetInt("draft-rev")
			if version <= 0 {
				return usagef("--version is required")
			}
			return run(cmd, func(ctx context.Context, svc skills.Service, p skills.Principal) error {
				if rev == 0 {
					d, err := svc.GetDraft(ctx, p, args[0])
					if err != nil {
						return err
					}
					rev = d.DraftRev
				}
				d, err := svc.Restore(ctx, p, args[0], version, rev)
				if err != nil {
					return err
				}
				return printResult(cmd, d, func(w io.Writer) error {
					_, err := fmt.Fprintf(w, "version %d of %s is in the draft (draft_rev %d); publish it to make it current\n", version, args[0], d.DraftRev)
					return err
				})
			})
		},
	}
	cmd.Flags().Int("version", 0, "the version to load (required)")
	cmd.Flags().Int("draft-rev", 0, "revision of the draft (default: the current one)")
	return cmd
}

func newSkillExportCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "export <name> <folder>",
		Short: "Write SKILL.md and the files of a published version into a new folder",
		Long: `Write the published SKILL.md and every supporting file of a skill into a folder
that does not exist yet. Files are written only inside that folder: a path that
could leave it, a name that two files share on a case-insensitive disk, and a
symlink in the way are refused before anything is written. With --overwrite the
folder may exist and files of the same name are replaced; other files stay.`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			version, _ := cmd.Flags().GetInt("version")
			overwrite, _ := cmd.Flags().GetBool("overwrite")
			return run(cmd, func(ctx context.Context, svc skills.Service, p skills.Principal) error {
				if err := checkTarget(args[1], overwrite); err != nil {
					return err
				}
				doc, err := svc.GetSkill(ctx, p, args[0], version)
				if err != nil {
					return err
				}
				out := []putFile{{path: "SKILL.md", content: []byte(doc.Markdown)}}
				for _, fi := range doc.Files {
					f, err := svc.GetFile(ctx, p, args[0], fi.Path, doc.Version)
					if err != nil {
						return err
					}
					out = append(out, putFile{path: fi.Path, content: f.Content, executable: fi.Executable})
				}
				if err := writeExport(args[1], out, overwrite); err != nil {
					return err
				}
				return printResult(cmd, map[string]any{"folder": args[1], "version": doc.Version, "files": len(out)}, func(w io.Writer) error {
					_, err := fmt.Fprintf(w, "wrote %d files of %s version %d to %s\n", len(out), args[0], doc.Version, args[1])
					return err
				})
			})
		},
	}
	cmd.Flags().Int("version", 0, "a published version (default: the current one)")
	cmd.Flags().Bool("overwrite", false, "write into an existing folder and replace files of the same name")
	return cmd
}

// checkTarget refuses an existing folder unless overwrite is set.
func checkTarget(dir string, overwrite bool) error {
	st, err := os.Lstat(dir)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil
	case err != nil:
		return &localError{err}
	case !overwrite:
		return &localError{fmt.Errorf("%s already exists; pass --overwrite to write into it", dir)}
	case !st.IsDir():
		return &localError{fmt.Errorf("%s exists and is not a folder", dir)}
	}
	return nil
}

// exportPathOK reports whether p may be written below the target folder.
func exportPathOK(p string) bool {
	if !skills.ValidFilePath(p) && p != "SKILL.md" {
		return false
	}
	local := filepath.FromSlash(p)
	if !filepath.IsLocal(local) {
		return false
	}
	// Names that mean something else on Windows are refused everywhere, so an
	// exported folder is the same on every system: "C:x" is a drive-relative
	// path, "a:b" a stream, "nul" a device, "a." and "a " lose their end.
	segs := strings.Split(p, "/")
	for i, seg := range segs {
		if i < len(segs)-1 && strings.EqualFold(seg, "SKILL.md") {
			return false
		}
		base, _, _ := strings.Cut(seg, ".")
		base = strings.TrimRight(base, " ")
		if strings.ContainsAny(seg, ":<>\"|?*") || strings.HasSuffix(seg, ".") || strings.HasSuffix(seg, " ") || windowsDevice[strings.ToLower(base)] {
			return false
		}
	}
	return true
}

var windowsDevice = map[string]bool{"conin$": true, "conout$": true, "con": true, "prn": true, "aux": true, "nul": true,
	"com1": true, "com2": true, "com3": true, "com4": true, "com5": true, "com6": true, "com7": true, "com8": true, "com9": true,
	"lpt1": true, "lpt2": true, "lpt3": true, "lpt4": true, "lpt5": true, "lpt6": true, "lpt7": true, "lpt8": true, "lpt9": true}

// writeExport writes files below dir after checking every path.
func writeExport(dir string, files []putFile, overwrite bool) (err error) {
	seen := map[string]string{}
	for _, f := range files {
		if !exportPathOK(f.path) {
			return &localError{fmt.Errorf("the file name %q cannot be written safely", f.path)}
		}
		// Every prefix counts: "a" the file and "A/b" collide on a case-insensitive disk.
		parts := strings.Split(f.path, "/")
		for i := range parts {
			prefix := strings.Join(parts[:i+1], "/")
			key := strings.ToLower(prefix)
			if other, ok := seen[key]; ok && other != prefix {
				return &localError{fmt.Errorf("%q and %q are the same name on a case-insensitive disk", other, prefix)}
			}
			seen[key] = prefix
		}
	}
	created := false
	if _, serr := os.Lstat(dir); errors.Is(serr, os.ErrNotExist) {
		if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
			return &localError{err}
		}
		if err := os.Mkdir(dir, 0o755); err != nil {
			return &localError{err}
		}
		created = true
	}
	defer func() {
		if err != nil && created {
			_ = os.RemoveAll(dir)
		}
	}()
	for _, f := range files {
		if err := writeOne(dir, f, overwrite); err != nil {
			return &localError{err}
		}
	}
	return nil
}

// writeOne writes one file, creating its folders, never through a symlink.
func writeOne(root string, f putFile, overwrite bool) error {
	target := filepath.Join(root, filepath.FromSlash(f.path))
	rel, err := filepath.Rel(root, target)
	if err != nil || !filepath.IsLocal(rel) {
		return fmt.Errorf("the file name %q cannot be written safely", f.path)
	}
	// Each folder on the way must be a real folder, made here or already there.
	cur := root
	parts := strings.Split(f.path, "/")
	for _, part := range parts[:len(parts)-1] {
		cur = filepath.Join(cur, part)
		st, err := os.Lstat(cur)
		switch {
		case errors.Is(err, os.ErrNotExist):
			if err := os.Mkdir(cur, 0o755); err != nil {
				return err
			}
		case err != nil:
			return err
		case !st.IsDir():
			return fmt.Errorf("%s is not a folder (a symlink or file is in the way)", cur)
		}
	}
	mode := os.FileMode(0o644)
	if f.executable {
		mode = 0o755
	}
	if st, err := os.Lstat(target); err == nil {
		if !overwrite {
			return fmt.Errorf("%s already exists", target)
		}
		if !st.Mode().IsRegular() {
			return fmt.Errorf("%s exists and is not a regular file", target)
		}
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), ".any-skills-export-*")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(f.content)
	if err := errors.Join(werr, tmp.Chmod(mode), tmp.Close()); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), target); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return nil
}

func newSkillScanCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "scan <repo>",
		Short: "List the skills a GitHub repository holds at one version, and what an import would do",
		Long: `Read a public GitHub repository at a tag, branch or commit and list its skills with
the status each would get: new, unchanged, update, edited, taken or blocked. Nothing
is stored. <repo> is owner/name, or the https://github.com/ address of the repository. The output names
the commit sha; give it to 'skill import' so a moved tag cannot change what is
imported.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			version, _ := cmd.Flags().GetString("version")
			folder, _ := cmd.Flags().GetString("folder")
			if version == "" {
				return usagef("--version is required: pin a tag or a commit")
			}
			return run(cmd, func(ctx context.Context, svc skills.Service, p skills.Principal) error {
				scan, err := svc.RepoScan(ctx, p, skills.RepoScanInput{Repo: args[0], Version: version, Folder: folder})
				if err != nil {
					return err
				}
				return printResult(cmd, scan, func(w io.Writer) error {
					if _, err := fmt.Fprintf(w, "%s at %s (sha %s)\n", scan.Repo, scan.Version, scan.SHA); err != nil {
						return err
					}
					for _, s := range scan.Skills {
						if _, err := fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", s.Path, s.Name, s.Status, strings.Join(s.Problems, "; ")); err != nil {
							return err
						}
					}
					for _, pr := range scan.Problems {
						if _, err := fmt.Fprintf(w, "problem: %s\n", pr); err != nil {
							return err
						}
					}
					return nil
				})
			})
		},
	}
	cmd.Flags().String("version", "", "tag, branch or commit (required)")
	cmd.Flags().String("folder", "", "only skills below this folder of the repository")
	return cmd
}

func newSkillImportCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "import <repo>",
		Short: "Import skills from a GitHub repository at a pinned version as drafts",
		Long: `Import the picked skills of a public GitHub repository. Run 'skill scan' first and
pass its sha with --sha, so exactly the scanned commit is imported. Each --path is
the path of one skill in the repository ("." for a skill at the root). A skill that
was changed here since the last import is refused unless --overwrite is given for
all picks. --publish publishes after the normal publish check.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			version, _ := cmd.Flags().GetString("version")
			sha, _ := cmd.Flags().GetString("sha")
			paths, _ := cmd.Flags().GetStringArray("path")
			category, _ := cmd.Flags().GetString("category")
			publish, _ := cmd.Flags().GetBool("publish")
			overwrite, _ := cmd.Flags().GetBool("overwrite")
			if version == "" || sha == "" || len(paths) == 0 {
				return usagef("--version, --sha and at least one --path are required")
			}
			picks := make([]skills.RepoPick, len(paths))
			for i, pth := range paths {
				picks[i] = skills.RepoPick{Path: pth, Overwrite: overwrite}
			}
			return run(cmd, func(ctx context.Context, svc skills.Service, p skills.Principal) error {
				res, err := svc.RepoImport(ctx, p, skills.RepoImportInput{Repo: args[0], Version: version, SHA: sha, Skills: picks, Category: category, Publish: publish})
				if err != nil {
					return err
				}
				return printResult(cmd, res, func(w io.Writer) error {
					for _, r := range res.Results {
						line := fmt.Sprintf("%s\t%s\t%s", r.Path, r.Skill, r.Result)
						if r.Version > 0 {
							line += fmt.Sprintf(" v%d", r.Version)
						}
						if r.Reason != "" {
							line += "\t" + r.Reason
						}
						if _, err := fmt.Fprintln(w, line); err != nil {
							return err
						}
					}
					return nil
				})
			})
		},
	}
	cmd.Flags().String("version", "", "tag, branch or commit that was scanned (required)")
	cmd.Flags().String("sha", "", "commit sha from 'skill scan' (required)")
	cmd.Flags().StringArray("path", nil, "path of a skill in the repository; repeat for several")
	cmd.Flags().String("category", "", "category for new skills that have none of their own")
	cmd.Flags().Bool("publish", false, "publish the imported skills")
	cmd.Flags().Bool("overwrite", false, "replace skills that were changed here since the last import")
	return cmd
}
