package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// maxScanFiles is how many files of one skill repo_scan names; files_total
// says how many there are.
const maxScanFiles = 20

const agentsNote = " Agents may import only from the repositories the owner listed."

type (
	repoScanIn struct {
		Repo    string `json:"repo" jsonschema:"owner/name or https://github.com/owner/name"`
		Version string `json:"version" jsonschema:"a tag, branch or commit"`
		Folder  string `json:"folder,omitempty" jsonschema:"only skills at or below this folder of the repository"`
	}
	repoScanSkill struct {
		Path            string            `json:"path"`
		Name            string            `json:"name"`
		Description     string            `json:"description"`
		Category        string            `json:"category"`
		ManualOnly      bool              `json:"manual_only"`
		Files           []skills.FileInfo `json:"files"`
		FilesTotal      int               `json:"files_total"`
		Problems        []string          `json:"problems"`
		Status          string            `json:"status"`
		Skill           string            `json:"skill"`
		UpstreamChanged bool              `json:"upstream_changed"`
	}
	repoScanOut struct {
		Repo     string          `json:"repo"`
		Version  string          `json:"version"`
		SHA      string          `json:"sha"`
		Folder   string          `json:"folder"`
		Skills   []repoScanSkill `json:"skills"`
		Problems []string        `json:"problems"`
	}
	repoPickIn struct {
		Path      string `json:"path" jsonschema:"the skill's folder as repo_scan shows it, . for the root"`
		Name      string `json:"name,omitempty" jsonschema:"another name, for a skill whose name is taken"`
		Category  string `json:"category,omitempty"`
		Overwrite bool   `json:"overwrite,omitempty" jsonschema:"replace a skill that was changed here since it was imported"`
	}
	repoImportIn struct {
		Repo     string       `json:"repo"`
		Version  string       `json:"version" jsonschema:"the version the scan was made at; stored with the skills"`
		SHA      string       `json:"sha" jsonschema:"the full commit sha that repo_scan returned"`
		Skills   []repoPickIn `json:"skills"`
		Category string       `json:"category,omitempty" jsonschema:"category for new skills that have none of their own"`
		Publish  bool         `json:"publish,omitempty" jsonschema:"publish after the publish check; a refused one stays a draft"`
	}
	repoResultOut struct {
		Path     string   `json:"path"`
		Skill    string   `json:"skill"`
		Result   string   `json:"result"`
		Reason   string   `json:"reason"`
		Version  int      `json:"version"`
		Problems []string `json:"problems"`
	}
	repoImportOut struct {
		SHA     string          `json:"sha"`
		Results []repoResultOut `json:"results"`
	}
)

func (i repoScanIn) logSkill() string   { return i.Repo }
func (i repoImportIn) logSkill() string { return i.Repo }

func (repoScanOut) what() string   { return "this scan" }
func (repoImportOut) what() string { return "this import result" }

func strList(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func scanOf(r skills.RepoScan) repoScanOut {
	out := repoScanOut{Repo: r.Repo, Version: r.Version, SHA: r.SHA, Folder: r.Folder,
		Skills: make([]repoScanSkill, 0, len(r.Skills)), Problems: strList(r.Problems)}
	for _, s := range r.Skills {
		files := s.Files
		if len(files) > maxScanFiles {
			files = files[:maxScanFiles]
		}
		if files == nil {
			files = []skills.FileInfo{}
		}
		out.Skills = append(out.Skills, repoScanSkill{Path: s.Path, Name: s.Name, Description: s.Description, Category: s.Category,
			ManualOnly: s.ManualOnly, Files: files, FilesTotal: len(s.Files), Problems: strList(s.Problems), Status: s.Status,
			Skill: s.Skill, UpstreamChanged: s.UpstreamChanged})
	}
	return out
}

func registerRepo(s *mcp.Server, t tools) {
	svc := t.svc
	add(s, t, &mcp.Tool{Name: "repo_scan", Description: "List the skills of a public GitHub repository at a version (tag, branch or commit) and say what repo_import would do with each: new, unchanged, update, edited, taken or blocked. Changes nothing. Names at most 20 files per skill; files_total has the count. repo_import needs the sha this returns." + agentsNote},
		func(ctx context.Context, p skills.Principal, in repoScanIn) (repoScanOut, error) {
			r, err := svc.RepoScan(ctx, p, skills.RepoScanInput{Repo: in.Repo, Version: in.Version, Folder: in.Folder})
			return scanOf(r), err
		})
	add(s, t, &mcp.Tool{Name: "repo_import", Description: "Import the picked skills of a GitHub repository at the commit sha that repo_scan returned, as drafts with their files; with publish they are published after the publish check. Each skill is imported or refused on its own and the result says why. Importing again updates the skills and keeps the ones changed here unless overwrite is set for them." + agentsNote},
		func(ctx context.Context, p skills.Principal, in repoImportIn) (repoImportOut, error) {
			picks := make([]skills.RepoPick, len(in.Skills))
			for i, k := range in.Skills {
				picks[i] = skills.RepoPick{Path: k.Path, Name: k.Name, Category: k.Category, Overwrite: k.Overwrite}
			}
			r, err := svc.RepoImport(ctx, p, skills.RepoImportInput{Repo: in.Repo, Version: in.Version, SHA: in.SHA, Skills: picks, Category: in.Category, Publish: in.Publish})
			out := repoImportOut{SHA: r.SHA, Results: make([]repoResultOut, 0, len(r.Results))}
			for _, x := range r.Results {
				out.Results = append(out.Results, repoResultOut{Path: x.Path, Skill: x.Skill, Result: x.Result, Reason: x.Reason, Version: x.Version, Problems: strList(x.Problems)})
			}
			return out, err
		})
}
