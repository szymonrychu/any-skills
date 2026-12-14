// Package skills is the domain model and the one seam (Service) of any-skills.
// It is pure: no I/O and no dependency on configuration.
package skills

import (
	"encoding/json"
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

// Headers carrying the tenant and the kagent agent on HTTP requests.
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
	// Agent is the kagent agent, only from a trusted login (C9).
	Agent string `json:"agent,omitempty"`
	// AgentClient is true when the token's azp is a key of auth.agent_clients,
	// also when the agent header is missing or bad (C9).
	AgentClient bool     `json:"agent_client,omitempty"`
	TenantID    TenantID `json:"tenant_id"`
	Groups      []string `json:"groups"`
	Admin       bool     `json:"admin"`
	AllGroups   bool     `json:"-"` // set only by the local principal loader from "*"
}

// By is how the caller is named in versions and events: "kagent-agents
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
	Principal
	Roles []Role `json:"roles"`
}

// Category groups skills. Skills counts the live ones.
type Category struct {
	Name   string
	Rev    int
	Skills int
}

// Source says where an imported skill came from.
type Source struct {
	Repo     string
	Path     string
	Version  string
	SHA      string
	Modified bool
}

// URL is the GitHub page of the imported folder at the imported commit.
func (s Source) URL() string {
	u := "https://github.com/" + s.Repo + "/tree/" + s.SHA
	if s.Path != "" && s.Path != "." {
		u += "/" + s.Path
	}
	return u
}

// SkillSummary is the list form of a skill.
type SkillSummary struct {
	Name        string
	Description string
	Trigger     string // as set; Line applies the fallback
	Category    string
	Version     int  // published version, 0 when none
	Changed     bool // the draft differs from the published version
	ManualOnly  bool // header key disable-model-invocation: true
	PublishedAt time.Time
	PublishedBy string
	Source      *Source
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
	Path       string
	Size       int64
	SHA256     string
	Executable bool
}

// File is a supporting file with its bytes.
type File struct {
	FileInfo
	Content []byte
}

// SkillDoc is a published version in read form: mentions are plain names in backticks.
type SkillDoc struct {
	SkillSummary
	Markdown string
	Files    []FileInfo
	Mentions []string
	Note     string
}

// Draft is the editing form: mentions are [[skill:name]].
type Draft struct {
	SkillSummary
	Rev, DraftRev int
	Header        string // raw header block with the current name
	Cards         []Card // tree order
	Files         []FileInfo
	Mentions      []string
	MentionedBy   []Mention
}

// Card is one node of a skill's text tree.
type Card struct {
	ID, Parent           CardID
	Position, Depth, Rev int
	Title, Body          string
	NoHeading            bool
	Mentions             []string
}

// Mention is one place that mentions a skill: a draft card, or Version > 0 for a published version.
type Mention struct {
	Skill     string
	Card      CardID
	CardTitle string
	Version   int
}

// Version is one published version of a skill.
type Version struct {
	Skill    string
	Version  int
	Note, By string
	At       time.Time
	Override bool
	Source   *Source
}

// DeletedSkill is a soft-deleted skill, for the admin page and call that bring it back.
type DeletedSkill struct {
	ID             SkillID
	Name, Category string // the name and category of the skill_deleted event
	Version        int    // last published, 0 when none
	DeletedAt      time.Time
	By, Agent      string
}

// Event is one line of the history.
type Event struct {
	Seq                                    int64
	Skill, Action, Actor, ActorName, Agent string
	At                                     time.Time
	Data                                   json.RawMessage
}

// Graph is the skills and the mentions between them.
type Graph struct {
	Nodes []GraphNode
	Edges []GraphEdge
}

// GraphNode is one skill of the graph.
type GraphNode struct {
	Name, Category, Description string
	Degree                      int
	Published, Changed          bool
}

// GraphEdge says that From mentions To.
type GraphEdge struct{ From, To string }

// Finding is one thing the publish check refused. Kind comes from C10 and is
// never the text itself.
type Finding struct {
	File string
	Line int
	Kind string
}

// Changes is what a publish would change.
type Changes struct {
	Version                int
	Diff                   string        // unified diff of SKILL.md, editing form
	Added, Removed, Edited []string      // file paths
	Fields                 []FieldChange // description, trigger
	Findings               []Finding
	Unpublished            []string // mentioned skills without a published version
}

// FieldChange is one changed field of the header data.
type FieldChange struct{ Field, From, To string }

// Inputs.

// SkillInput creates a skill.
type SkillInput struct{ Name, Description, Trigger, Category, Markdown string }

// SkillPatch changes the record of a skill; nil leaves a field as it is.
type SkillPatch struct {
	Rev                                  int
	Name, Description, Trigger, Category *string
}

// PutInput creates or replaces a skill's text and publishes it.
type PutInput struct {
	SkillInput
	DraftRev int
	Note     string
}

// CardInput adds a card.
type CardInput struct {
	Parent      CardID
	Position    *int
	Title, Body string
}

// CardNode is one node of a card tree to add.
type CardNode struct {
	Title, Body string
	Children    []CardNode
}

// CardPatch changes a card; nil leaves a field as it is.
type CardPatch struct {
	Rev         int
	Title, Body *string
}

// CardMove moves a card under Parent.
type CardMove struct {
	Rev      int
	Parent   CardID
	Position *int
}

// PublishInput publishes the draft.
type PublishInput struct {
	DraftRev int
	Note     string
	Override bool
}

// FileInput stores a supporting file in the draft.
type FileInput struct {
	Path       string
	Content    []byte
	Executable bool
	DraftRev   int
}

// SkillFilter narrows Skills.
type SkillFilter struct {
	Category string
	Drafts   bool
}

// UndeleteInput brings a deleted skill back; both fields are optional.
type UndeleteInput struct{ Name, Category string }

// HistoryFilter narrows History.
type HistoryFilter struct {
	Skill string
	After int64
	Limit int
}

// Import from GitHub (C12).

// RepoScanInput asks what skills a repository holds.
type RepoScanInput struct{ Repo, Version, Folder string }

// RepoScan is what a repository holds at one commit.
type RepoScan struct {
	Repo, Version, SHA, Folder string
	Skills                     []RepoSkill
	Problems                   []string // not tied to one skill, such as a SKILL.md that is a symlink
}

// RepoSkill is one skill found in a repository.
type RepoSkill struct {
	Path, Name, Description, Category string // Category as proposed
	ManualOnly                        bool
	Files                             []FileInfo
	Problems                          []string // files left out, or the reason it cannot be imported
	Status                            string   // new, unchanged, update, edited, taken, blocked
	Skill                             string   // the skill here: the one to update, or the one that has the name
	UpstreamChanged                   bool     // only for edited
}

// RepoImportInput imports picked skills of one commit.
type RepoImportInput struct {
	Repo, Version, SHA string
	Skills             []RepoPick // path required
	Category           string     // for new skills without their own
	Publish            bool
}

// RepoPick is one skill to import.
type RepoPick struct {
	Path, Name, Category string
	Overwrite            bool
}

// RepoImport is the outcome of an import.
type RepoImport struct {
	SHA     string
	Results []RepoResult
}

// RepoResult is the outcome for one picked skill.
type RepoResult struct {
	Path, Skill, Result, Reason string // Result: imported, updated, unchanged, refused
	Version                     int
	Problems                    []string
}
