package mcpserver

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/szymonrychu/any-skills/internal/skills"
)

func TestRepoToolDescriptionsEndWithTheAgentNote(t *testing.T) {
	cs := connect(t, Fixed(skills.Principal{}), Options{})
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, tl := range res.Tools {
		if tl.Name == "repo_scan" || tl.Name == "repo_import" {
			seen++
			if !strings.HasSuffix(tl.Description, "Agents may import only from the repositories the owner listed.") {
				t.Errorf("%s: %q", tl.Name, tl.Description)
			}
		}
	}
	if seen != 2 {
		t.Errorf("saw %d repo tools", seen)
	}
}

func TestRepoScanNamesTwentyFilesAndKeepsListsNotNull(t *testing.T) {
	svc := writerSvc()
	svc.RepoScanFunc = func(_ context.Context, _ skills.Principal, in skills.RepoScanInput) (skills.RepoScan, error) {
		files := make([]skills.FileInfo, 25)
		for i := range files {
			files[i].Path = fmt.Sprintf("f%02d.txt", i)
		}
		return skills.RepoScan{Repo: in.Repo, Version: in.Version, SHA: strings.Repeat("a", 40),
			Skills: []skills.RepoSkill{{Path: "a", Name: "a", Files: files, Status: "new"}, {Path: "b", Name: "b", Status: "new"}}}, nil
	}
	srv := New(context.Background(), svc, Fixed(skills.Principal{}), quiet, Options{})
	res := callTool(t, srv, "repo_scan", map[string]any{"repo": "o/r", "version": "v1"})
	if res.IsError {
		t.Fatal(resultText(res))
	}
	out, _ := res.StructuredContent.(map[string]any)
	list, _ := out["skills"].([]any)
	if len(list) != 2 {
		t.Fatalf("out = %v", out)
	}
	a, b := list[0].(map[string]any), list[1].(map[string]any)
	if len(a["files"].([]any)) != 20 || fmt.Sprint(a["files_total"]) != "25" {
		t.Errorf("a = %v", a)
	}
	if b["files"] == nil || len(b["files"].([]any)) != 0 || b["problems"] == nil || out["problems"] == nil {
		t.Errorf("lists are null: %v %v", b, out)
	}
}

func TestRepoResultsAreRefusedWhenTooLarge(t *testing.T) {
	svc := writerSvc()
	svc.RepoScanFunc = func(context.Context, skills.Principal, skills.RepoScanInput) (skills.RepoScan, error) {
		return skills.RepoScan{Problems: []string{strings.Repeat("x", MaxResult)}}, nil
	}
	svc.RepoImportFunc = func(context.Context, skills.Principal, skills.RepoImportInput) (skills.RepoImport, error) {
		return skills.RepoImport{Results: []skills.RepoResult{{Reason: strings.Repeat("x", MaxResult)}}}, nil
	}
	srv := New(context.Background(), svc, Fixed(skills.Principal{}), quiet, Options{})
	for _, c := range []struct {
		tool string
		args map[string]any
		what string
	}{
		{"repo_scan", map[string]any{"repo": "o/r", "version": "v1"}, "this scan"},
		{"repo_import", map[string]any{"repo": "o/r", "version": "v1", "sha": strings.Repeat("a", 40), "skills": []any{map[string]any{"path": "a"}}}, "this import result"},
	} {
		res := callTool(t, srv, c.tool, c.args)
		if !res.IsError || !strings.HasPrefix(resultText(res), c.what+" is too large to send over MCP (") {
			t.Errorf("%s: %+v", c.tool, res)
		}
	}
}

func TestUnavailableTextReachesTheCaller(t *testing.T) {
	const text = "GitHub did not answer in time; try again"
	svc := writerSvc()
	svc.RepoScanFunc = func(context.Context, skills.Principal, skills.RepoScanInput) (skills.RepoScan, error) {
		return skills.RepoScan{}, skills.Refused(skills.ErrUnavailable, text)
	}
	var log safeBuffer
	srv := New(context.Background(), svc, Fixed(skills.Principal{}), slogInfo(&log), Options{})
	res := callTool(t, srv, "repo_scan", map[string]any{"repo": "o/r", "version": "v1"})
	if !res.IsError || resultText(res) != text || !strings.Contains(log.String(), "result=unavailable") {
		t.Errorf("%+v\n%s", res, log.String())
	}
}

var _ = mcp.Implementation{}
