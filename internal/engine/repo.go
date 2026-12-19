package engine

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/szymonrychu/any-skills/internal/ghskills"
	"github.com/szymonrychu/any-skills/internal/skillmd"
	"github.com/szymonrychu/any-skills/internal/skills"
	"github.com/szymonrychu/any-skills/internal/store"
)

const (
	// repoBudget is what one scan or import may take in all, the wait for the
	// fetch slot included. The gateway in front cuts a request at 60 s.
	repoBudget = 50 * time.Second
	// startBudget is the time after which an import starts no further skill.
	startBudget = 45 * time.Second

	timeoutText = "GitHub did not answer in time; try again"

	// Statuses of RepoSkill (C12).
	statusNew       = "new"
	statusUnchanged = "unchanged"
	statusUpdate    = "update"
	statusEdited    = "edited"
	statusTaken     = "taken"
	statusBlocked   = "blocked"
)

// upstream turns what ghskills (or the context) answered into an error whose
// text may reach the caller: the plain text of C12 with the kind it has, and
// kind ErrUnavailable for what GitHub cannot answer now.
func upstream(parent context.Context, err error) error {
	var ge *ghskills.Error
	switch {
	case err == nil:
		return nil
	case parent.Err() != nil && errors.Is(err, parent.Err()):
		return err // the caller gave up: a plain cancel, not a GitHub timeout
	case errors.As(err, &ge):
		if ge.Kind != nil {
			return skills.Refused(ge.Kind, ge.Msg)
		}
		return skills.Refused(skills.ErrUnavailable, ge.Msg)
	case errors.Is(err, context.DeadlineExceeded):
		return skills.Refused(skills.ErrUnavailable, timeoutText) // our own deadline
	}
	return err
}

// agentMay refuses an agent client that asks about a repository the owner has
// not listed (C12, C7). repo is owner/name in lower case. Nothing has been
// fetched when it is called.
func (e *Engine) agentMay(p skills.Principal, repo string) error {
	if !p.AgentClient {
		return nil
	}
	owner, _, _ := strings.Cut(repo, "/")
	for _, r := range e.agentRepos {
		if r == "*" || r == repo || r == owner+"/*" {
			return nil
		}
	}
	if len(e.agentRepos) == 0 {
		return skills.Refused(skills.ErrForbidden, "agents may import only from the repositories listed in import.agent_repos, and none is listed; ask the owner to import it in the web UI or to list it")
	}
	return skills.Refused(skills.ErrForbidden, fmt.Sprintf("agents may import only from the repositories listed in import.agent_repos, and %s is not one of them; ask the owner to import it in the web UI or to add it to the list", repo))
}

// repoCall is what RepoScan and RepoImport do first: the role, the repository
// name, the agent list, the input, and the one context the whole call runs
// under. Nothing is requested from GitHub before it has passed.
func (e *Engine) repoCall(ctx context.Context, p skills.Principal, repo, version string, valid func() error) (string, context.Context, context.CancelFunc, error) {
	if err := e.allow(p, skills.RoleWrite); err != nil {
		return "", nil, nil, err
	}
	if e.gh == nil {
		return "", nil, nil, fmt.Errorf("%w: import from GitHub is not set up on this server", skills.ErrNotImplemented)
	}
	name, err := ghskills.ParseRepo(repo)
	if err != nil {
		return "", nil, nil, upstream(ctx, err)
	}
	if err := e.agentMay(p, name); err != nil {
		return "", nil, nil, err
	}
	if p.AgentClient && hexVersion(version) {
		// GitHub serves the commits of forks under the parent's name, so a raw
		// sha (also an abbreviated one, which /commits/<x> accepts) says
		// nothing about the repository the owner listed.
		return "", nil, nil, skills.Refused(skills.ErrForbidden, "agents name a tag or branch; a commit sha is for people")
	}
	if err := valid(); err != nil {
		return "", nil, nil, err
	}
	cctx, cancel := context.WithTimeout(ctx, e.budget)
	return name, cctx, cancel, nil
}

// hexVersion reports whether v is 4 to 40 hex digits, a full or abbreviated
// commit sha, in either case.
func hexVersion(v string) bool {
	if len(v) < 4 || len(v) > 40 {
		return false
	}
	for _, r := range v {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
			return false
		}
	}
	return true
}

// candidate is one skill of an archive, read as far as can be without the
// database.
type candidate struct {
	found    ghskills.Found
	name     string
	desc     string
	category string
	manual   bool
	blocked  string // why it cannot be imported, "" when it can
	problems []string
}

// slug turns s into a name of lowercase letters, digits and single hyphens, at
// most 64 characters; "" when nothing is left.
func slug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			dash = false
			b.WriteRune(r)
		} else {
			dash = true
		}
	}
	out := b.String()
	if len(out) > skills.MaxName {
		out = strings.TrimRight(out[:skills.MaxName], "-")
	}
	return out
}

// plainReason is the text of an invalid-input error written for the caller.
func plainReason(err error) string {
	prefix := skills.ErrInvalid.Error() + ": "
	var r *skills.Refusal
	if errors.As(err, &r) {
		return strings.TrimPrefix(r.Text, prefix)
	}
	return strings.TrimPrefix(err.Error(), prefix)
}

// analyse reads the SKILL.md of f and decides name, description and category,
// or why the skill is blocked (C12).
func analyse(f ghskills.Found, repo string) candidate {
	c := candidate{found: f, problems: slices.Clone(f.Problems)}
	block := func(format string, a ...any) candidate {
		c.blocked = fmt.Sprintf(format, a...)
		return c
	}
	md := string(f.Markdown)
	switch {
	case len(md) > skills.MaxMarkdown:
		return block("SKILL.md is over 1 MiB")
	case !utf8.ValidString(md):
		return block("SKILL.md is not valid UTF-8")
	case strings.ContainsRune(md, 0):
		return block("SKILL.md holds a NUL byte")
	}
	doc, err := skillmd.Parse(md, "skill")
	if err != nil {
		return block("%s", plainReason(err))
	}
	h, err := skillmd.ReadHeader(doc.Header)
	if err != nil {
		return block("%s", plainReason(err))
	}
	if !h.Found {
		return block("SKILL.md has no header with a description")
	}
	if h.Lenient {
		c.problems = append(c.problems, skillmd.LenientNote)
	}
	c.desc, c.manual = h.Description, h.ManualOnly
	if err := (skills.SkillPatch{Rev: 1, Description: &c.desc}).Validate(); err != nil {
		return block("%s", plainReason(err))
	}
	switch {
	case h.HasName && h.Name != "":
		c.name = h.Name
	case f.Folder != "":
		c.name = slug(f.Folder)
	default:
		_, c.name, _ = strings.Cut(repo, "/")
		c.name = slug(c.name)
	}
	if !skills.ValidSkillName(c.name) {
		return block("no valid skill name can be made; the name %s must use lowercase letters, digits and single hyphens", quoted(c.name))
	}
	c.category = slug(f.Parent)
	if f.Parent == "" {
		_, r, _ := strings.Cut(repo, "/")
		c.category = slug(r)
	}
	if c.category == "" {
		c.category = "imported"
	}
	return c
}

func quoted(s string) string {
	r := []rune(s)
	if len(r) > 64 {
		s = string(r[:64]) + "..."
	}
	return `"` + s + `"`
}

// adapted is the SKILL.md of c with the header naming the skill name; every
// other byte is as found.
func adapted(c candidate, name string) (string, error) {
	return renamed(string(c.found.Markdown), name)
}

// renamed is the text with the name in its header, if it has one, set to name.
func renamed(markdown, name string) (string, error) {
	doc, err := skillmd.Parse(markdown, name)
	if err != nil {
		return "", public(err)
	}
	h, err := skillmd.ReadHeader(doc.Header)
	if err != nil {
		return "", public(err)
	}
	if h.HasName && h.Name != name {
		doc.Header = h.WithName(name)
	}
	return doc.Compile(), nil
}

func fileRefs(files []skills.File) []skillmd.FileRef {
	out := make([]skillmd.FileRef, len(files))
	for i, f := range files {
		out[i] = skillmd.FileRef{Path: f.Path, SHA256: f.SHA256, Executable: f.Executable}
	}
	return out
}

// upstreamDigest is the digest the draft would have after importing c as the
// skill name: the text in stored form (a mention of a skill that exists is its
// id), with the same header the import writes. It takes no lock and writes
// nothing. A text that cannot be turned into the stored form gets the digest of
// its own bytes, which equals no draft.
func (e *Engine) upstreamDigest(ctx context.Context, tx *store.Tx, t skills.TenantID, c candidate, name string) (string, error) {
	md, err := adapted(c, name)
	if err != nil {
		return "", err
	}
	if refs, err := skillmd.FindUserRefs(md); err == nil && len(refs) > 0 {
		ids := map[string]skills.SkillID{}
		for _, r := range refs {
			s, err := tx.SkillByName(ctx, t, r.Name)
			if err != nil {
				if errorsIsNotFound(err) {
					ids = nil
					break
				}
				return "", err
			}
			ids[r.Name] = s.ID
		}
		if ids != nil {
			if out, err := skillmd.ReplaceRefs(md, func(r skillmd.Ref) string { return fmt.Sprintf("[[skill:@%d]]", ids[r.Name]) }); err == nil {
				md = out
			}
		}
	}
	doc, err := skillmd.Parse(md, name)
	if err != nil {
		return "", public(err)
	}
	h, err := skillmd.ReadHeader(doc.Header)
	if err != nil {
		return "", public(err)
	}
	doc.Header = h.WithDescription(c.desc)
	return doc.Digest(fileRefs(c.found.Files)), nil
}

// draftDigest is the digest of the draft of s as it is stored now.
func (e *Engine) draftDigest(ctx context.Context, tx *store.Tx, t skills.TenantID, s store.Skill) (string, error) {
	doc, _, err := e.loadDoc(ctx, tx, t, s)
	if err != nil {
		return "", err
	}
	files, err := tx.ListDraftFiles(ctx, t, s.ID)
	if err != nil {
		return "", err
	}
	return doc.Digest(digestFiles(files)), nil
}

// RepoScan implements skills.Service: it lists what a repository holds at one
// version and what an import would do with each skill. It changes nothing.
func (e *Engine) RepoScan(ctx context.Context, p skills.Principal, in skills.RepoScanInput) (out skills.RepoScan, err error) {
	parent := ctx
	repo, ctx, cancel, err := e.repoCall(ctx, p, in.Repo, in.Version, in.Validate)
	if err != nil {
		return out, err
	}
	defer cancel()
	sha, err := e.gh.Resolve(ctx, repo, in.Version)
	if err != nil {
		return out, upstream(parent, err)
	}
	tree, err := e.gh.Fetch(ctx, repo, sha, in.Folder, nil)
	if err != nil {
		return out, upstream(parent, err)
	}
	out = skills.RepoScan{Repo: repo, Version: in.Version, SHA: sha, Folder: in.Folder,
		Skills: []skills.RepoSkill{}, Problems: slices.Clone(tree.Problems)}
	if out.Problems == nil {
		out.Problems = []string{}
	}
	if ghskills.IsSHA(strings.ToLower(in.Version)) {
		out.Problems = append(out.Problems, "a commit sha is taken as given and may belong to a fork of the repository: GitHub serves the commits of forks under the parent's name")
	}
	err = e.st.Read(ctx, func(tx *store.Tx) error {
		t := p.TenantID
		all, err := tx.ListSkills(ctx, t, store.SkillFilter{})
		if err != nil {
			return err
		}
		bySource := map[string]store.Skill{}
		byName := map[string]store.Skill{}
		for _, s := range all {
			byName[s.Name] = s
			if s.Source != nil {
				bySource[s.Source.Repo+"\x00"+s.Source.Path] = s
			}
		}
		seen := map[string]bool{}
		for _, f := range tree.Skills {
			seen[f.Path] = true
			c := analyse(f, repo)
			rs := skills.RepoSkill{Path: f.Path, Name: c.name, Description: c.desc, Category: c.category, ManualOnly: c.manual,
				Files: infosOf(f.Files), Problems: nonNilStrings(c.problems), Status: statusNew}
			here, isHere := bySource[repo+"\x00"+f.Path]
			switch {
			case c.blocked != "":
				rs.Status = statusBlocked
				rs.Problems = append([]string{c.blocked}, rs.Problems...)
				rs.Name, rs.Description, rs.Category = nameOrEmpty(c), c.desc, ""
			case isHere:
				rs.Skill = here.Name
				cur, err := e.draftDigest(ctx, tx, t, here)
				if err != nil {
					return err
				}
				up, err := e.upstreamDigest(ctx, tx, t, c, here.Name)
				if err != nil {
					return err
				}
				switch cur {
				case up:
					rs.Status = statusUnchanged
				case here.Source.Digest:
					rs.Status = statusUpdate
				default:
					rs.Status = statusEdited
					rs.UpstreamChanged = up != here.Source.Digest
				}
			default:
				if other, taken := byName[c.name]; taken {
					rs.Status, rs.Skill = statusTaken, other.Name
				}
			}
			out.Skills = append(out.Skills, rs)
		}
		// Skills imported from this repository (and folder) that this version no
		// longer has stay as they are; say so.
		for _, s := range all {
			if s.Source == nil || s.Source.Repo != repo || seen[s.Source.Path] || !inFolder(s.Source.Path, in.Folder) {
				continue
			}
			out.Problems = append(out.Problems, fmt.Sprintf("%s (skill %s) does not exist at %s; it stays here unchanged", s.Source.Path, s.Name, in.Version))
		}
		return nil
	})
	return out, err
}

func nameOrEmpty(c candidate) string {
	if skills.ValidSkillName(c.name) {
		return c.name
	}
	return ""
}

func inFolder(p, folder string) bool {
	return folder == "" || p == folder || strings.HasPrefix(p, folder+"/")
}

func infosOf(files []skills.File) []skills.FileInfo {
	out := make([]skills.FileInfo, len(files))
	for i, f := range files {
		out[i] = f.FileInfo
	}
	return out
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// reasonOf is the text of an error that is written for the caller, and whether
// err is one. Anything else may wrap store or driver text.
func reasonOf(err error) (string, bool) {
	var (
		r   *skills.Refusal
		u   *skills.UnknownSkillError
		s   *skills.StaleError
		c   *skills.CheckError
		m   *skills.MentionedError
		sub *skills.SubjectError
	)
	switch {
	case errors.As(err, &r), errors.As(err, &u), errors.As(err, &s), errors.As(err, &c), errors.As(err, &m), errors.As(err, &sub):
		return err.Error(), true
	}
	return "", false
}

// RepoImport implements skills.Service: it imports the picked skills of the
// commit in.SHA, each in a transaction of its own. The version is never
// resolved again, so a tag that moved since the scan cannot slip in.
func (e *Engine) RepoImport(ctx context.Context, p skills.Principal, in skills.RepoImportInput) (out skills.RepoImport, err error) {
	parent := ctx
	repo, ctx, cancel, err := e.repoCall(ctx, p, in.Repo, in.Version, func() error {
		if err := in.Validate(); err != nil {
			return err
		}
		if !ghskills.IsSHA(strings.ToLower(in.SHA)) {
			return skills.Refused(skills.ErrInvalid, "give the full 40 digit commit sha that the scan showed")
		}
		return upstream(ctx, ghskills.CheckVersion(in.Version))
	})
	if err != nil {
		return out, err
	}
	defer cancel()
	start := e.now()
	sha := strings.ToLower(in.SHA)
	if p.AgentClient {
		// An agent's sha must be what its version names now, or a fork's commit
		// could ride in under a listed repository's name.
		now, err := e.gh.Resolve(ctx, repo, in.Version)
		if err != nil {
			return out, upstream(parent, err)
		}
		if now != sha {
			return out, skills.Refused(skills.ErrConflict, quoted(in.Version)+" no longer points at the commit that was scanned (the tag or branch moved); scan again")
		}
	}
	only := make([]string, len(in.Skills))
	for i, pick := range in.Skills {
		only[i] = pick.Path
	}
	tree, err := e.gh.Fetch(ctx, repo, sha, "", only)
	if err != nil {
		return out, upstream(parent, err)
	}
	found := map[string]ghskills.Found{}
	for _, f := range tree.Skills {
		found[f.Path] = f
	}
	admin := e.access(p.TenantID).Allows(p, skills.RoleAdmin)
	out = skills.RepoImport{SHA: sha, Results: make([]skills.RepoResult, len(in.Skills))}
	for _, i := range pickOrder(in.Skills, found, repo) {
		pick := in.Skills[i]
		res := skills.RepoResult{Path: pick.Path, Problems: []string{}}
		f, ok := found[pick.Path]
		switch {
		case ctx.Err() != nil && parent.Err() == nil:
			// Our own deadline ended: what was committed stays, the rest is
			// reported, not dropped behind one error.
			res.Result, res.Reason = "refused", timeoutText
		case e.now().Sub(start) >= startBudget:
			res.Result, res.Reason = "refused", "not reached in time; run the import again"
		case !ok:
			res.Result, res.Reason = "refused", fmt.Sprintf("%s has no skill at %s at %s", repo, quoted(pick.Path), in.Version)
		default:
			err := e.st.Tx(ctx, func(tx *store.Tx) (err error) {
				res, err = e.importOne(ctx, tx, p, admin, repo, sha, in, pick, f)
				return err
			})
			if err != nil {
				reason, shown := reasonOf(err)
				switch {
				case parent.Err() != nil:
					return out, err // the caller gave up
				case !shown && ctx.Err() != nil:
					reason = timeoutText // our deadline ended in this skill
				case !shown:
					return out, err
				}
				res = skills.RepoResult{Path: pick.Path, Result: "refused", Reason: reason, Problems: []string{}}
			}
		}
		out.Results[i] = res
	}
	if slices.ContainsFunc(out.Results, func(r skills.RepoResult) bool { return r.Result != "refused" }) {
		err = e.st.Tx(parent, func(tx *store.Tx) error {
			_, err := e.relinkRepo(parent, tx, p.TenantID, repo)
			return err
		})
	}
	return out, err
}

// relinkRepo makes the mention rows of every live skill imported from repo match
// the skills of that repo, whatever the order they were imported in. It returns
// those skills.
func (e *Engine) relinkRepo(ctx context.Context, tx *store.Tx, t skills.TenantID, repo string) ([]store.Skill, error) {
	list, err := tx.SkillsBySourceRepo(ctx, t, repo)
	if err != nil {
		return nil, err
	}
	for _, s := range list {
		links, err := importLinksOf(ctx, tx, t, list, s.ID)
		if err != nil {
			return nil, err
		}
		if err := e.relink(ctx, tx, t, s, links); err != nil {
			return nil, err
		}
	}
	return list, nil
}

// pickOrder is the order to import picks in: a pick whose text names another
// pick of the batch with [[skill:NAME]] comes after it, so the name exists by
// then. Otherwise the given order stands, also for the members of a cycle.
func pickOrder(picks []skills.RepoPick, found map[string]ghskills.Found, repo string) []int {
	names := make([]string, len(picks))
	for i, pick := range picks {
		if f, ok := found[pick.Path]; ok {
			names[i] = cmpFirst(pick.Name, analyse(f, repo).name)
		}
	}
	needs := make([][]string, len(picks))
	for i, pick := range picks {
		if f, ok := found[pick.Path]; ok {
			refs, _ := skillmd.FindUserRefs(string(f.Markdown))
			for _, r := range refs {
				if r.Name != names[i] {
					needs[i] = append(needs[i], r.Name)
				}
			}
		}
	}
	order := make([]int, 0, len(picks))
	placed := make([]bool, len(picks))
	ready := func(i int) bool {
		for _, n := range needs[i] {
			if j := slices.Index(names, n); j >= 0 && !placed[j] {
				return false
			}
		}
		return true
	}
	for len(order) < len(picks) {
		first, next := -1, -1
		for i := range picks {
			if placed[i] {
				continue
			}
			if first < 0 {
				first = i
			}
			if ready(i) {
				next = i
				break
			}
		}
		if next < 0 {
			next = first
		}
		placed[next] = true
		order = append(order, next)
	}
	return order
}

// importOne imports one picked skill in the transaction of the caller; an error
// that is written for the caller is the refusal of this skill and rolls the
// transaction back, so nothing of it stays half-written.
func (e *Engine) importOne(ctx context.Context, tx *store.Tx, p skills.Principal, admin bool, repo, sha string, in skills.RepoImportInput, pick skills.RepoPick, f ghskills.Found) (skills.RepoResult, error) {
	t := p.TenantID
	c := analyse(f, repo)
	res := skills.RepoResult{Path: f.Path, Problems: nonNilStrings(c.problems)}
	if c.blocked != "" {
		return skills.RepoResult{Path: f.Path, Result: "refused", Reason: c.blocked, Problems: res.Problems}, nil
	}
	var s store.Skill
	result := "imported"
	here, err := tx.SkillBySource(ctx, t, repo, f.Path)
	switch {
	case err == nil:
		if s, err = e.lockedSkill(ctx, tx, t, here.Name); err != nil {
			return res, err
		}
		if s.Source == nil || s.Source.Repo != repo || s.Source.Path != f.Path {
			return res, skills.Refused(skills.ErrConflict, here.Name+" changed while it was imported; run the import again")
		}
		cur, err := e.draftDigest(ctx, tx, t, s)
		if err != nil {
			return res, err
		}
		up, err := e.upstreamDigest(ctx, tx, t, c, s.Name)
		if err != nil {
			return res, err
		}
		if cur == up {
			result = statusUnchanged
		} else {
			result = "updated"
		}
		if err := e.importUpdate(ctx, tx, p, &s, c, pick, result); err != nil {
			return res, err
		}
	case errorsIsNotFound(err):
		if s, err = e.importNew(ctx, tx, p, c, in, pick); err != nil {
			return res, err
		}
	default:
		return res, err
	}
	src := &store.SkillSource{Repo: repo, Path: f.Path, Version: in.Version, SHA: sha}
	if src.Digest, err = e.draftDigest(ctx, tx, t, s); err != nil {
		return res, err
	}
	s.Source = src
	if err := tx.UpdateSkillRow(ctx, t, s); err != nil {
		return res, err
	}
	if err := e.event(ctx, tx, p, &s.ID, "repo_imported", map[string]any{"name": s.Name, "result": result,
		"source": map[string]string{"repo": repo, "path": f.Path, "version": in.Version, "sha": sha}}); err != nil {
		return res, err
	}
	res.Skill, res.Result = s.Name, result
	if in.Publish {
		note := fmt.Sprintf("imported from %s at %s", repo, in.Version)
		_, err := e.publishTx(ctx, tx, p, &s, skills.PublishInput{DraftRev: s.DraftRev, Note: note}, admin)
		if reason, shown := reasonOf(err); err != nil {
			if !shown {
				return res, err
			}
			res.Reason = reason
		}
	}
	res.Version = s.PublishedVersion
	return res, nil
}

// importNew creates the skill of c as a draft with its files.
func (e *Engine) importNew(ctx context.Context, tx *store.Tx, p skills.Principal, c candidate, in skills.RepoImportInput, pick skills.RepoPick) (store.Skill, error) {
	t := p.TenantID
	name := c.name
	if pick.Name != "" {
		name = pick.Name
	}
	if _, err := tx.SkillByName(ctx, t, name); err == nil {
		return store.Skill{}, skills.Refused(skills.ErrExists, fmt.Sprintf("the name %s is taken by a skill from elsewhere; give another name", name))
	} else if !errorsIsNotFound(err) {
		return store.Skill{}, err
	}
	category := cmpFirst(pick.Category, in.Category, c.category)
	cat, err := e.categoryFor(ctx, tx, p, category)
	if err != nil {
		return store.Skill{}, err
	}
	s, err := tx.InsertSkill(ctx, t, store.Skill{Name: name, Description: c.desc, CategoryID: cat.ID, CreatedBy: p.By()})
	if errorsIsExists(err) {
		return store.Skill{}, skills.Refused(skills.ErrExists, fmt.Sprintf("the name %s is taken by a skill from elsewhere; give another name", name))
	}
	if err != nil {
		return store.Skill{}, err
	}
	md, err := adapted(c, name)
	if err != nil {
		return s, err
	}
	if err := e.fillDraft(ctx, tx, t, &s, md); err != nil {
		var unknown *skills.UnknownSkillError
		if errors.As(err, &unknown) {
			unknown.Valid = slices.DeleteFunc(unknown.Valid, func(n string) bool { return n == s.Name })
		}
		return s, err
	}
	if _, err := e.setFiles(ctx, tx, t, s.ID, c.found.Files); err != nil {
		return s, err
	}
	if err := e.event(ctx, tx, p, &s.ID, "skill_created", map[string]any{"name": s.Name, "category": cat.Name}); err != nil {
		return s, err
	}
	return s, nil
}

func cmpFirst(list ...string) string {
	for _, s := range list {
		if s != "" {
			return s
		}
	}
	return ""
}

// importUpdate writes the upstream text and files into the draft of s, which
// keeps its name, trigger line and category (a category in the pick moves it).
// Nothing is written for result "unchanged": the source moves on and that is
// all.
func (e *Engine) importUpdate(ctx context.Context, tx *store.Tx, p skills.Principal, s *store.Skill, c candidate, pick skills.RepoPick, result string) error {
	t := p.TenantID
	moved := false
	if pick.Category != "" && pick.Category != s.Category {
		cat, err := e.categoryFor(ctx, tx, p, pick.Category)
		if err != nil {
			return err
		}
		s.CategoryID, s.Category, moved = cat.ID, cat.Name, true
	}
	if result == statusUnchanged {
		if moved {
			s.Rev++
		}
		return nil
	}
	md, err := adapted(c, s.Name)
	if err != nil {
		return err
	}
	fields := s.Description != c.desc
	s.Description = c.desc
	if err := e.fillDraft(ctx, tx, t, s, md); err != nil {
		return err
	}
	old, err := tx.ListDraftFiles(ctx, t, s.ID)
	if err != nil {
		return err
	}
	var drop []string
	for _, f := range old {
		if err := tx.DeleteDraftFile(ctx, t, s.ID, f.Path); err != nil {
			return err
		}
		drop = append(drop, f.SHA256)
	}
	if _, err := e.setFiles(ctx, tx, t, s.ID, c.found.Files); err != nil {
		return err
	}
	if err := dropBlobs(ctx, tx, t, drop...); err != nil {
		return err
	}
	if fields || moved {
		s.Rev++
	}
	s.DraftRev++
	s.Changed = true
	return nil
}

// setFiles stores files as the draft files of skill, which has none.
func (e *Engine) setFiles(ctx context.Context, tx *store.Tx, t skills.TenantID, skill skills.SkillID, files []skills.File) ([]store.FileRef, error) {
	var have []store.FileRef
	for _, f := range files {
		in := skills.FileInput{Path: f.Path, Content: f.Content, Executable: f.Executable}
		if err := checkFileRoom(have, in); err != nil {
			return nil, err
		}
		sha, err := putBlob(ctx, tx, t, f.Content)
		if err != nil {
			return nil, err
		}
		ref := store.FileRef{Path: path.Clean(f.Path), SHA256: sha, Size: int64(len(f.Content)), Executable: f.Executable}
		if err := tx.SetDraftFile(ctx, t, skill, ref); err != nil {
			return nil, err
		}
		have = append(have, ref)
	}
	return have, nil
}
