// Package skills is the domain model and the one seam (Service) of any-skills.
// It is pure: no I/O and no dependency on configuration.
package skills

import (
	"encoding/json"
	"net/url"
	"strings"
	"time"
)

// TenantID names one tenant.
type TenantID string

// SkillID identifies a skill within its tenant. It never changes, whatever the
// skill is called, and survives a soft delete.
type SkillID int64

// CardID identifies a card within its tenant.
type CardID int64

// Headers carrying the tenant and the agent on HTTP requests.
const (
	TenantHeader = "X-Any-Skills-Tenant"
	AgentHeader  = "X-Any-Skills-Agent"
)

// WildcardGroup in a principal file grants every group.
const WildcardGroup = "*"

// Principal is the authenticated caller.
type Principal struct {
	Subject string `json:"subject"`
	// Name is shown to people: the auth.agent_clients value, else
	// preferred_username, else Subject.
	Name string `json:"name,omitempty"`
	// Agent is the agent, only from a trusted login (C9).
	Agent string `json:"agent,omitempty"`
	// AgentClient is true when the token's azp is a key of auth.agent_clients,
	// also when the agent header is missing or bad (C9).
	AgentClient bool     `json:"agent_client,omitempty"`
	TenantID    TenantID `json:"tenant_id"`
	Groups      []string `json:"groups"`
	Admin       bool     `json:"admin"`
	AllGroups   bool     `json:"-"` // set only by the local principal loader from "*"
	// ToolSync is true when the token's azp is listed in auth.tool_sync_clients:
	// the caller may sync the tool registry without being an admin.
	ToolSync bool `json:"-"`
}

// By is how the caller is named in versions and events: "agents
// (implementor)" for an agent, "alice" for a person.
func (p Principal) By() string {
	by := p.Name
	if by == "" {
		by = p.Subject
	}
	if p.Agent != "" {
		by += " (" + p.Agent + ")"
	}
	return by
}

// Whoami is a caller's view of itself: the principal as the server resolved it
// and the roles it holds.
type Whoami struct {
	Principal `json:",omitempty"`
	Roles     []Role `json:"roles"`
}

// Category groups skills. Skills counts the live ones.
type Category struct {
	Name   string `json:"name"`
	Rev    int    `json:"rev"`
	Skills int    `json:"skills"`
}

// Source says where an imported skill came from. Its JSON form carries one more
// key, url (URL()), added by MarshalJSON and ignored when reading, so every
// frontend shows the same link.
type Source struct {
	Repo     string `json:"repo"`
	Path     string `json:"path"`
	Version  string `json:"version"`
	SHA      string `json:"sha"`
	Modified bool   `json:"modified"`
}

// escapePath escapes each segment of a "/" separated path.
func escapePath(p string) string {
	parts := strings.Split(p, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

// MarshalJSON adds url to the fields.
func (s Source) MarshalJSON() ([]byte, error) {
	type plain Source
	return json.Marshal(struct {
		plain
		URL string `json:"url"`
	}{plain(s), s.URL()})
}

// URL is the GitHub page of the imported folder at the imported commit.
func (s Source) URL() string {
	u := "https://github.com/" + escapePath(s.Repo) + "/tree/" + url.PathEscape(s.SHA)
	if s.Path != "" && s.Path != "." {
		u += "/" + escapePath(s.Path)
	}
	return u
}

// SkillSummary is the list form of a skill.
type SkillSummary struct {
	Name         string    `json:"name"`
	Description  string    `json:"description"`
	Trigger      string    `json:"trigger"` // as set; Line applies the fallback
	Category     string    `json:"category"`
	Version      int       `json:"version"`     // published version, 0 when none
	Changed      bool      `json:"changed"`     // the draft differs from the published version
	ManualOnly   bool      `json:"manual_only"` // header key disable-model-invocation: true
	PublishedAt  time.Time `json:"published_at,omitzero"`
	PublishedBy  string    `json:"published_by"`
	Source       *Source   `json:"source,omitempty"`
	Artifact     string    `json:"artifact,omitempty"`      // bundle image that holds the version, empty until exported
	ArtifactPath string    `json:"artifact_path,omitempty"` // directory of the skill in the bundle
}

// MaxLine is the length of a trigger line, and of the description cut that
// stands in for it.
const MaxLine = 120

// Line is the one line that tells an agent when to load the skill: the trigger,
// else the first 120 characters of the description, whitespace collapsed.
func (s SkillSummary) Line() string {
	if t := strings.Join(strings.Fields(s.Trigger), " "); t != "" {
		return t
	}
	d := strings.Join(strings.Fields(s.Description), " ")
	if r := []rune(d); len(r) > MaxLine {
		d = strings.TrimSpace(string(r[:MaxLine]))
	}
	return d
}

// FileInfo describes one supporting file.
type FileInfo struct {
	Path       string `json:"path"`
	Size       int64  `json:"size"`
	SHA256     string `json:"sha256"`
	Executable bool   `json:"executable"`
}

// File is a supporting file with its bytes.
type File struct {
	FileInfo `json:",omitempty"`
	Content  []byte `json:"content"`
}

// SkillDoc is a published version in read form: mentions are plain names in backticks.
type SkillDoc struct {
	SkillSummary `json:",omitempty"`
	Markdown     string     `json:"markdown"`
	Files        []FileInfo `json:"files"`
	Mentions     []string   `json:"mentions"`
	Note         string     `json:"note"`
}

// Draft is the editing form: mentions are [[skill:name]].
type Draft struct {
	SkillSummary `json:",omitempty"`
	Rev          int        `json:"rev"`
	DraftRev     int        `json:"draft_rev"`
	Header       string     `json:"header"` // raw header block with the current name
	Cards        []Card     `json:"cards"`  // tree order
	Files        []FileInfo `json:"files"`
	Mentions     []string   `json:"mentions"`
	MentionedBy  []Mention  `json:"mentioned_by"`
}

// Card is one node of a skill's text tree.
type Card struct {
	ID        CardID   `json:"id"`
	Parent    CardID   `json:"parent"`
	Position  int      `json:"position"`
	Depth     int      `json:"depth"`
	Rev       int      `json:"rev"`
	Title     string   `json:"title"`
	Body      string   `json:"body"`
	NoHeading bool     `json:"no_heading"`
	Mentions  []string `json:"mentions"`
}

// Mention is one place that mentions a skill: a draft card, or Version > 0 for a published version.
type Mention struct {
	Skill     string `json:"skill"`
	Card      CardID `json:"card"`
	CardTitle string `json:"card_title"`
	Version   int    `json:"version"`
}

// Version is one published version of a skill.
type Version struct {
	Skill        string    `json:"skill"`
	Version      int       `json:"version"`
	Note         string    `json:"note"`
	By           string    `json:"by"`
	At           time.Time `json:"at"`
	Override     bool      `json:"override"`
	Source       *Source   `json:"source,omitempty"`
	Artifact     string    `json:"artifact,omitempty"`
	ArtifactPath string    `json:"artifact_path,omitempty"`
}

// DeletedSkill is a soft-deleted skill, for the admin page and call that bring it back.
type DeletedSkill struct {
	ID        SkillID   `json:"id"`
	Name      string    `json:"name"`     // the name and category of the skill_deleted event
	Category  string    `json:"category"` // the name and category of the skill_deleted event
	Version   int       `json:"version"`  // last published, 0 when none
	DeletedAt time.Time `json:"deleted_at"`
	By        string    `json:"by"`
	Agent     string    `json:"agent"`
}

// Event is one line of the history.
type Event struct {
	Seq       int64           `json:"seq"`
	Skill     string          `json:"skill"`
	Action    string          `json:"action"`
	Actor     string          `json:"actor"`
	ActorName string          `json:"actor_name"`
	Agent     string          `json:"agent"`
	At        time.Time       `json:"at"`
	Data      json.RawMessage `json:"data"`
}

// Graph is the skills and the mentions between them.
type Graph struct {
	Nodes []GraphNode `json:"nodes"`
	Edges []GraphEdge `json:"edges"`
}

// GraphNode is one skill of the graph.
type GraphNode struct {
	Name        string `json:"name"`
	Category    string `json:"category"`
	Description string `json:"description"`
	Degree      int    `json:"degree"`
	Published   bool   `json:"published"`
	Changed     bool   `json:"changed"`
}

// GraphEdge says that From mentions To.
type GraphEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Closure is the skills a set of skills needs, dependencies first.
type Closure struct {
	Skills []ClosureSkill `json:"skills"`
}

// ClosureSkill is one skill of a closure. Requested is true for a skill the
// caller asked for; RequiredBy names the skills of the closure that mention it.
type ClosureSkill struct {
	Name         string   `json:"name"`
	Category     string   `json:"category"`
	Version      int      `json:"version"`
	Artifact     string   `json:"artifact,omitempty"`
	ArtifactPath string   `json:"artifact_path,omitempty"`
	Requested    bool     `json:"requested"`
	RequiredBy   []string `json:"required_by"`
	Tools        []string `json:"tools"`
}

// ToolID identifies a tool; it stays when the tool is renamed.
type ToolID int64

// ToolIn is one tool a tool server offers. Formerly lists the names it had
// before, so a renamed tool keeps its id and the skills that name it.
type ToolIn struct {
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Formerly    []string `json:"formerly,omitempty"`
}

// Tool is a tool of a tool server. GoneAt is set once a sync no longer lists
// it; UsedBy names the skills, by draft or published version, of the caller's tenant that name it.
type Tool struct {
	ID          ToolID    `json:"id"`
	Server      string    `json:"server"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	GoneAt      time.Time `json:"gone_at,omitzero"`
	UsedBy      []string  `json:"used_by"`
}

// Finding is one thing the publish check refused. Kind comes from C10 and is
// never the text itself.
type Finding struct {
	File string `json:"file"`
	Line int    `json:"line"`
	Kind string `json:"kind"`
}

// Changes is what a publish would change.
type Changes struct {
	Version     int           `json:"version"`
	Diff        string        `json:"diff"`    // unified diff of SKILL.md, editing form
	Added       []string      `json:"added"`   // file paths
	Removed     []string      `json:"removed"` // file paths
	Edited      []string      `json:"edited"`  // file paths
	Fields      []FieldChange `json:"fields"`  // description, trigger
	Findings    []Finding     `json:"findings"`
	Unpublished []string      `json:"unpublished"` // mentioned skills without a published version
}

// FieldChange is one changed field of the header data.
type FieldChange struct {
	Field string `json:"field"`
	From  string `json:"from"`
	To    string `json:"to"`
}

// Inputs.

// SkillInput creates a skill.
type SkillInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Trigger     string `json:"trigger"`
	Category    string `json:"category"`
	Markdown    string `json:"markdown"`
}

// SkillPatch changes the record of a skill; nil leaves a field as it is.
type SkillPatch struct {
	Rev         int     `json:"rev"`
	Name        *string `json:"name,omitempty"`
	Description *string `json:"description,omitempty"`
	Trigger     *string `json:"trigger,omitempty"`
	Category    *string `json:"category,omitempty"`
}

// PutInput creates or replaces a skill's text and publishes it.
type PutInput struct {
	SkillInput `json:",omitempty"`
	DraftRev   int    `json:"draft_rev"`
	Note       string `json:"note"`
}

// CardInput adds a card.
type CardInput struct {
	Parent   CardID `json:"parent"`
	Position *int   `json:"position,omitempty"`
	Title    string `json:"title"`
	Body     string `json:"body"`
}

// CardNode is one node of a card tree to add.
type CardNode struct {
	Title    string     `json:"title"`
	Body     string     `json:"body"`
	Children []CardNode `json:"children"`
}

// CardPatch changes a card; nil leaves a field as it is.
type CardPatch struct {
	Rev   int     `json:"rev"`
	Title *string `json:"title,omitempty"`
	Body  *string `json:"body,omitempty"`
}

// CardMove moves a card under Parent.
type CardMove struct {
	Rev      int    `json:"rev"`
	Parent   CardID `json:"parent"`
	Position *int   `json:"position,omitempty"`
}

// PublishInput publishes the draft.
type PublishInput struct {
	DraftRev int    `json:"draft_rev"`
	Note     string `json:"note"`
	Override bool   `json:"override"`
}

// FileInput stores a supporting file in the draft.
type FileInput struct {
	Path       string `json:"path"`
	Content    []byte `json:"content"`
	Executable bool   `json:"executable"`
	DraftRev   int    `json:"draft_rev"`
}

// SkillFilter narrows Skills.
type SkillFilter struct {
	Category string `json:"category"`
	Drafts   bool   `json:"drafts"`
}

// UndeleteInput brings a deleted skill back; both fields are optional.
type UndeleteInput struct {
	Name     string `json:"name"`
	Category string `json:"category"`
}

// HistoryFilter narrows History. Events come newest first; with After and no
// Before they come oldest first, the oldest Limit above After, to poll forward
// without gaps. After and Before together are refused.
type HistoryFilter struct {
	Skill  string `json:"skill"`
	After  int64  `json:"after"`
	Before int64  `json:"before"` // above 0: only events with a seq below it
	Limit  int    `json:"limit"`
}

// Import from GitHub (C12).

// RepoScanInput asks what skills a repository holds.
type RepoScanInput struct {
	Repo    string `json:"repo"`
	Version string `json:"version"`
	Folder  string `json:"folder"`
}

// RepoScan is what a repository holds at one commit.
type RepoScan struct {
	Repo     string      `json:"repo"`
	Version  string      `json:"version"`
	SHA      string      `json:"sha"`
	Folder   string      `json:"folder"`
	Skills   []RepoSkill `json:"skills"`
	Problems []string    `json:"problems"` // not tied to one skill, such as a SKILL.md that is a symlink
}

// RepoSkill is one skill found in a repository.
type RepoSkill struct {
	Path            string     `json:"path"`
	Name            string     `json:"name"`
	Description     string     `json:"description"`
	Category        string     `json:"category"` // as proposed
	ManualOnly      bool       `json:"manual_only"`
	Files           []FileInfo `json:"files"`
	Problems        []string   `json:"problems"`         // files left out, or the reason it cannot be imported
	Status          string     `json:"status"`           // new, unchanged, update, edited, taken, blocked
	Skill           string     `json:"skill"`            // the skill here: the one to update, or the one that has the name
	UpstreamChanged bool       `json:"upstream_changed"` // only for edited
}

// RepoImportInput imports picked skills of one commit.
type RepoImportInput struct {
	Repo     string     `json:"repo"`
	Version  string     `json:"version"`
	SHA      string     `json:"sha"`
	Skills   []RepoPick `json:"skills"`   // path required
	Category string     `json:"category"` // for new skills without their own
	Publish  bool       `json:"publish"`
}

// RepoPick is one skill to import.
type RepoPick struct {
	Path     string `json:"path"`
	Name     string `json:"name"`
	Category string `json:"category"`
}

// RepoImport is the outcome of an import.
type RepoImport struct {
	SHA     string       `json:"sha"`
	Results []RepoResult `json:"results"`
}

// RepoResult is the outcome for one picked skill.
type RepoResult struct {
	Path     string   `json:"path"`
	Skill    string   `json:"skill"`
	Result   string   `json:"result"` // imported, updated, unchanged, refused
	Reason   string   `json:"reason"`
	Version  int      `json:"version"`
	Problems []string `json:"problems"`
}
