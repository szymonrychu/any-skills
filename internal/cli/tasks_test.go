package cli_test

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/szymonrychu/any-skills/internal/cli"
	"github.com/szymonrychu/any-skills/internal/skills"
)

func TestTaskFlowThroughCLI(t *testing.T) {
	s := newSession(t, "")
	s.mustRun("spec", "create", "alpha", "--title", "A")
	s.stdin = "details"
	s.mustRun("task", "create", "alpha", "--title", "one", "--body-file", "-", "--assignee", "bob")
	s.mustRun("task", "create", "alpha", "--title", "two", "--kind", "blocker")
	s.mustRun("edge", "add", "T-1", "depends_on", "T-2")
	if out := s.mustRun("task", "list", "--blocked"); !strings.Contains(out, "T-1") || strings.Contains(out, "T-2") {
		t.Fatalf("blocked list %q", out)
	}
	for _, st := range []string{"in_progress", "review", "done"} {
		s.mustRun("task", "update", "T-2", "--status", st)
	}
	if out := s.mustRun("task", "list", "--blocked"); out != "" {
		t.Fatalf("blocked list after done %q", out)
	}
	var task skills.Task
	if err := json.Unmarshal([]byte(s.mustRun("-o", "json", "task", "get", "T-1")), &task); err != nil {
		t.Fatal(err)
	}
	if task.Body != "details" || task.Assignee != "bob" || task.Blocked {
		t.Fatalf("task %+v", task)
	}
	s.mustRun("task", "update", "T-1", "--title", "uno")
	if out := s.mustRun("task", "list", "--assignee", "bob", "--status", "todo"); !strings.Contains(out, "uno") {
		t.Fatalf("list %q", out)
	}
	if _, err := s.run("task", "get", "S-1"); cli.ExitCode(err) != cli.ExitUsage {
		t.Fatalf("spec ref as task err %v", err)
	}
}

func TestEdgeAddCycleIsRuntimeError(t *testing.T) {
	s := newSession(t, "")
	s.mustRun("spec", "create", "alpha", "--title", "A")
	s.mustRun("task", "create", "alpha", "--title", "one")
	s.mustRun("task", "create", "alpha", "--title", "two")
	s.mustRun("edge", "add", "T-1", "depends_on", "T-2")
	_, err := s.run("edge", "add", "T-2", "depends_on", "T-1")
	if err == nil || cli.ExitCode(err) != cli.ExitRuntime {
		t.Fatalf("cycle err %v", err)
	}
	s.mustRun("edge", "rm", "T-1", "depends_on", "T-2")
	s.mustRun("edge", "add", "T-2", "depends_on", "T-1")
}

func TestGraphMermaidOutput(t *testing.T) {
	s := newSession(t, "")
	s.mustRun("spec", "create", "alpha", "--title", "A")
	s.mustRun("task", "create", "alpha", "--title", "one")
	s.mustRun("task", "create", "alpha", "--title", "two", "--part-of", "T-1")
	if out := s.mustRun("graph", "alpha", "--mermaid"); !strings.HasPrefix(out, "flowchart TD") {
		t.Fatalf("mermaid %q", out)
	}
	out := s.mustRun("graph", "alpha")
	if !strings.Contains(out, "T-1") || !strings.Contains(out, "0/1") {
		t.Fatalf("text graph %q", out)
	}
}

func TestHistoryAfterCursor(t *testing.T) {
	s := newSession(t, "")
	s.mustRun("spec", "create", "alpha", "--title", "A")
	s.mustRun("task", "create", "alpha", "--title", "one")
	s.mustRun("task", "create", "alpha", "--title", "two")
	var all []skills.Event
	if err := json.Unmarshal([]byte(s.mustRun("-o", "json", "history", "--spec", "alpha")), &all); err != nil || len(all) < 3 {
		t.Fatalf("history %v %v", all, err)
	}
	var rest []skills.Event
	after := all[0].Seq
	if err := json.Unmarshal([]byte(s.mustRun("-o", "json", "history", "--after", strconv.FormatInt(after, 10), "--limit", "1")), &rest); err != nil {
		t.Fatal(err)
	}
	if len(rest) != 1 || rest[0].Seq != all[1].Seq {
		t.Fatalf("after cursor %v", rest)
	}
	if out := s.mustRun("history", "--task", "T-2"); !strings.Contains(out, "task_created") || strings.Contains(out, "spec_created") {
		t.Fatalf("task history %q", out)
	}
}
