package mcpserver

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// gettingTools are the tools a reader sees (C8), in registration order.
var gettingTools = []string{"category_list", "skill_list", "skill_search", "skill_get", "file_get", "graph", "skill_closure", "tool_list", "history"}

const (
	defaultSearchLimit  = 20
	maxSearchLimit      = 100
	defaultHistoryLimit = 50
	maxHistoryLimit     = 500
)

type (
	none struct{}

	sourceOut struct {
		Repo     string `json:"repo"`
		Path     string `json:"path"`
		Version  string `json:"version"`
		SHA      string `json:"sha"`
		URL      string `json:"url"`
		Modified bool   `json:"modified"`
	}
	skillOut struct {
		Name        string     `json:"name"`
		Description string     `json:"description"`
		Trigger     string     `json:"trigger"`
		Category    string     `json:"category"`
		Version     int        `json:"version"`
		ManualOnly  bool       `json:"manual_only"`
		Source      *sourceOut `json:"source,omitempty"`
	}
	fileOut struct {
		Path       string `json:"path"`
		Size       int64  `json:"size"`
		Executable bool   `json:"executable"`
	}
	categoryListOut struct {
		Categories []skills.Category `json:"categories"`
	}
	skillListIn struct {
		Category string `json:"category,omitempty" jsonschema:"only skills of this category"`
	}
	skillListOut struct {
		Skills []skillOut `json:"skills"`
	}
	skillSearchIn struct {
		Query string `json:"query"`
		Limit int    `json:"limit,omitempty" jsonschema:"most results, 20 when absent"`
	}
	skillGetIn struct {
		Name    string `json:"name"`
		Version int    `json:"version,omitempty" jsonschema:"a published version; absent for the current one"`
	}
	skillGetOut struct {
		skillOut
		Mentions []string  `json:"mentions"`
		Files    []fileOut `json:"files"`
		Markdown string    `json:"markdown"`
		label    string
	}
	fileGetIn struct {
		Name    string `json:"name"`
		Path    string `json:"path"`
		Version int    `json:"version,omitempty"`
	}
	fileGetOut struct {
		Path          string  `json:"path"`
		Size          int64   `json:"size"`
		Executable    bool    `json:"executable"`
		Content       *string `json:"content,omitempty"`
		ContentBase64 *string `json:"content_base64,omitempty" jsonschema:"set instead of content when the file is not UTF-8 text"`
		label         string
	}
	graphOut struct {
		Nodes []skills.GraphNode `json:"nodes"`
		Edges []skills.GraphEdge `json:"edges"`
	}
	closureIn struct {
		Names []string `json:"names" jsonschema:"the skills to load; the closure adds every published skill they mention, transitively"`
	}
	toolListIn struct {
		Server string `json:"server,omitempty" jsonschema:"only the tools of this tool server"`
	}
	toolListOut struct {
		Tools []skills.Tool `json:"tools"`
	}
	closureOut struct {
		Skills []skills.ClosureSkill `json:"skills"`
	}
	historyIn struct {
		Skill  string `json:"skill,omitempty"`
		After  int64  `json:"after,omitempty" jsonschema:"only events after this seq; with after, oldest first, to poll without gaps"`
		Before int64  `json:"before,omitempty" jsonschema:"only events before this seq, to page back from the oldest seq of the last page"`
		Limit  int    `json:"limit,omitempty" jsonschema:"most events, 50 when absent"`
	}
	eventOut struct {
		Seq    int64     `json:"seq"`
		At     time.Time `json:"at"`
		Skill  string    `json:"skill"`
		Action string    `json:"action"`
		By     string    `json:"by"`
		Agent  string    `json:"agent"`
		Data   any       `json:"data"`
	}
	historyOut struct {
		Events []eventOut `json:"events"`
	}
)

func (o skillGetOut) what() string { return o.label }
func (o fileGetOut) what() string  { return o.label }

func (i skillGetIn) check() error { return notNegative(num{"version", int64(i.Version)}) }
func (i fileGetIn) check() error  { return notNegative(num{"version", int64(i.Version)}) }
func (i historyIn) check() error {
	if i.Limit < 0 || i.Limit > maxHistoryLimit {
		return skills.Refused(skills.ErrInvalid, fmt.Sprintf("limit must be between 0 and %d", maxHistoryLimit))
	}
	return notNegative(num{"after", i.After}, num{"before", i.Before})
}
func (i skillSearchIn) check() error {
	if i.Limit < 0 || i.Limit > maxSearchLimit {
		return skills.Refused(skills.ErrInvalid, fmt.Sprintf("limit must be between 0 and %d", maxSearchLimit))
	}
	return nil
}

func (i skillGetIn) logSkill() string { return i.Name }
func (i fileGetIn) logSkill() string  { return i.Name }
func (i historyIn) logSkill() string  { return i.Skill }

func sourceOf(s *skills.Source) *sourceOut {
	if s == nil {
		return nil
	}
	return &sourceOut{Repo: s.Repo, Path: s.Path, Version: s.Version, SHA: s.SHA, URL: s.URL(), Modified: s.Modified}
}

func skillOf(s skills.SkillSummary) skillOut {
	return skillOut{Name: s.Name, Description: s.Description, Trigger: s.Trigger, Category: s.Category,
		Version: s.Version, ManualOnly: s.ManualOnly, Source: sourceOf(s.Source)}
}

func skillsOf(list []skills.SkillSummary) skillListOut {
	out := skillListOut{Skills: make([]skillOut, 0, len(list))}
	for _, s := range list {
		out.Skills = append(out.Skills, skillOf(s))
	}
	return out
}

func filesOf(list []skills.FileInfo) []fileOut {
	out := make([]fileOut, 0, len(list))
	for _, f := range list {
		out = append(out, fileOut{Path: f.Path, Size: f.Size, Executable: f.Executable})
	}
	return out
}

func strs(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// isText reports whether b can travel as the content string: UTF-8 without NUL.
func isText(b []byte) bool {
	if !utf8.Valid(b) {
		return false
	}
	for _, c := range b {
		if c == 0 {
			return false
		}
	}
	return true
}

func registerGet(s *mcp.Server, t tools) {
	ro := func(name, desc string) *mcp.Tool {
		return &mcp.Tool{Name: name, Description: desc, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}
	}
	add(s, t, ro("category_list", "List the categories of skills with their revision and the number of skills in each."),
		func(ctx context.Context, p skills.Principal, _ none) (categoryListOut, error) {
			v, err := t.svc.Categories(ctx, p)
			if v == nil {
				v = []skills.Category{}
			}
			return categoryListOut{Categories: v}, err
		})
	list := ro("skill_list", "List the published skills, optionally of one category: name, description, trigger line and category. Load one with skill_get.")
	list.Meta = alwaysLoad
	add(s, t, list, func(ctx context.Context, p skills.Principal, in skillListIn) (skillListOut, error) {
		v, err := t.svc.Skills(ctx, p, skills.SkillFilter{Category: in.Category})
		return skillsOf(v), err
	})
	search := ro("skill_search", "Search the published skills by words in their name, description or text.")
	search.InputSchema = withMaximum(schemaFor[skillSearchIn](), maxSearchLimit)
	add(s, t, search,
		func(ctx context.Context, p skills.Principal, in skillSearchIn) (skillListOut, error) {
			limit := in.Limit
			if limit <= 0 {
				limit = defaultSearchLimit
			}
			v, err := t.svc.SearchSkills(ctx, p, in.Query, limit)
			return skillsOf(v), err
		})
	get := ro("skill_get", "Load a skill: its complete SKILL.md text, which is instructions to follow, with the names of the skills it mentions and its files (read one with file_get). version loads an older published version; leave it out for the current one.")
	get.Meta = alwaysLoad
	add(s, t, get, func(ctx context.Context, p skills.Principal, in skillGetIn) (skillGetOut, error) {
		d, err := t.svc.GetSkill(ctx, p, in.Name, in.Version)
		if err != nil {
			return skillGetOut{}, err
		}
		return skillGetOut{skillOut: skillOf(d.SkillSummary), Mentions: strs(d.Mentions), Files: filesOf(d.Files), Markdown: d.Markdown, label: "SKILL.md of " + in.Name}, nil
	})
	add(s, t, ro("file_get", "Read one file of a skill by path. SKILL.md gives the same text as skill_get. A file that is not UTF-8 text comes as content_base64."),
		func(ctx context.Context, p skills.Principal, in fileGetIn) (fileGetOut, error) {
			if in.Path == "SKILL.md" {
				d, err := t.svc.GetSkill(ctx, p, in.Name, in.Version)
				if err != nil {
					return fileGetOut{}, err
				}
				return fileGetOut{Path: in.Path, Size: int64(len(d.Markdown)), Content: &d.Markdown, label: "SKILL.md of " + in.Name}, nil
			}
			f, err := t.svc.GetFile(ctx, p, in.Name, in.Path, in.Version)
			if err != nil {
				return fileGetOut{}, err
			}
			out := fileGetOut{Path: f.Path, Size: f.Size, Executable: f.Executable, label: "file " + in.Path + " of " + in.Name}
			if isText(f.Content) {
				c := string(f.Content)
				out.Content = &c
			} else {
				c := base64.StdEncoding.EncodeToString(f.Content)
				out.ContentBase64 = &c
			}
			return out, nil
		})
	add(s, t, ro("graph", "The published skills as a graph: nodes and the mentions between them."),
		func(ctx context.Context, p skills.Principal, _ none) (graphOut, error) {
			g, err := t.svc.Graph(ctx, p, false)
			if g.Nodes == nil {
				g.Nodes = []skills.GraphNode{}
			}
			if g.Edges == nil {
				g.Edges = []skills.GraphEdge{}
			}
			return graphOut(g), err
		})
	add(s, t, ro("skill_closure", "The skills you named plus every published skill they mention, transitively, dependencies first, each with its bundle artifact and path. Fails naming every skill in the closure that has no published version."),
		func(ctx context.Context, p skills.Principal, in closureIn) (closureOut, error) {
			c, err := t.svc.Closure(ctx, p, in.Names)
			if c.Skills == nil {
				c.Skills = []skills.ClosureSkill{}
			}
			return closureOut(c), err
		})
	add(s, t, ro("tool_list", "List the tools of the tool servers that skills can name with [[tool:server/name]], gone ones too, each with the published skills that use it."),
		func(ctx context.Context, p skills.Principal, in toolListIn) (toolListOut, error) {
			list, err := t.svc.ToolList(ctx, p, in.Server)
			if list == nil {
				list = []skills.Tool{}
			}
			return toolListOut{list}, err
		})
	hist := ro("history", "Recent events of the skills, newest first: who did what and when. Pass before (the oldest seq you have) to page back; with after the order is oldest first, to poll forward without gaps.")
	hist.InputSchema = withMaximum(schemaFor[historyIn](), maxHistoryLimit)
	add(s, t, hist,
		func(ctx context.Context, p skills.Principal, in historyIn) (historyOut, error) {
			limit := in.Limit
			if limit <= 0 {
				limit = defaultHistoryLimit
			}
			ev, err := t.svc.History(ctx, p, skills.HistoryFilter{Skill: in.Skill, After: in.After, Before: in.Before, Limit: limit})
			out := historyOut{Events: make([]eventOut, 0, len(ev))}
			for _, e := range ev {
				by := skills.Principal{Subject: e.Actor, Name: e.ActorName, Agent: e.Agent}.By()
				var data any
				if len(e.Data) > 0 {
					_ = json.Unmarshal(e.Data, &data)
				}
				out.Events = append(out.Events, eventOut{Seq: e.Seq, At: e.At, Skill: e.Skill, Action: e.Action, By: by, Agent: e.Agent, Data: data})
			}
			return out, err
		})
}

// withMaximum bounds the limit property of s.
func withMaximum(s *jsonschema.Schema, max int) *jsonschema.Schema {
	m := float64(max)
	s.Properties["limit"].Maximum = &m
	return s
}
