package skills

import (
	"fmt"
	"strings"
)

// Satisfied reports whether a node in this status no longer blocks dependents.
func Satisfied(t NodeType, status string) bool {
	switch t {
	case NodeTask:
		return status == string(TaskDone) || status == string(TaskDropped)
	case NodeSpec:
		return status == string(SpecDone) || status == string(SpecArchived)
	}
	return false
}

// BlockedBy returns, per source node, its depends_on targets that are not
// Satisfied; status holds every target's status. Only blocked sources appear.
func BlockedBy(edges []Edge, status map[Ref]string) map[Ref][]Ref {
	out := map[Ref][]Ref{}
	for _, e := range edges {
		if e.Relation != RelDependsOn || Satisfied(e.To.Type, status[e.To]) {
			continue
		}
		out[e.From] = append(out[e.From], e.To)
	}
	return out
}

// Rollup counts leaves (tasks with no part_of child) for the whole spec and
// for the subtree of every task. A leaf counts itself; dropped leaves are
// excluded from Total.
func Rollup(tasks []Task, edges []Edge, blocked map[Ref][]Ref) (Progress, map[TaskID]Progress) {
	byID := make(map[TaskID]Task, len(tasks))
	for _, t := range tasks {
		byID[t.ID] = t
	}
	children := map[TaskID][]TaskID{}
	for _, e := range edges {
		if e.Relation != RelPartOf || e.From.Type != NodeTask || e.To.Type != NodeTask {
			continue
		}
		child, parent := TaskID(e.From.ID), TaskID(e.To.ID)
		if _, ok := byID[child]; !ok {
			continue
		}
		if _, ok := byID[parent]; !ok {
			continue
		}
		children[parent] = append(children[parent], child)
	}
	build := func(root []TaskID) Progress {
		p := Progress{ByStatus: map[TaskStatus]int{}, Blocked: []Ref{}}
		seen := map[TaskID]bool{}
		var walk func(id TaskID)
		walk = func(id TaskID) {
			if seen[id] {
				return
			}
			seen[id] = true
			t := byID[id]
			p.ByStatus[t.Status]++
			if len(blocked[t.Ref()]) > 0 {
				p.Blocked = append(p.Blocked, t.Ref())
			}
			if len(children[id]) == 0 && t.Status != TaskDropped {
				p.Total++
				if t.Status == TaskDone {
					p.Done++
				}
			}
			for _, c := range children[id] {
				walk(c)
			}
		}
		for _, id := range root {
			walk(id)
		}
		if p.Total > 0 {
			p.Percent = p.Done * 100 / p.Total
		}
		return p
	}
	all := make([]TaskID, 0, len(tasks))
	per := make(map[TaskID]Progress, len(tasks))
	for _, t := range tasks {
		all = append(all, t.ID)
		per[t.ID] = build([]TaskID{t.ID})
	}
	return build(all), per
}

// HasCycle reports whether adding e closes a cycle among edges of e.Relation.
func HasCycle(edges []Edge, e Edge) bool {
	if e.From == e.To {
		return true
	}
	next := map[Ref][]Ref{}
	for _, x := range edges {
		if x.Relation == e.Relation {
			next[x.From] = append(next[x.From], x.To)
		}
	}
	seen := map[Ref]bool{}
	stack := []Ref{e.To}
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if n == e.From {
			return true
		}
		if seen[n] {
			continue
		}
		seen[n] = true
		stack = append(stack, next[n]...)
	}
	return false
}

func mermaidID(r Ref) string {
	if r.Type == NodeSpec {
		return fmt.Sprintf("S%d", r.ID)
	}
	return fmt.Sprintf("T%d", r.ID)
}

var mermaidEscaper = strings.NewReplacer(`"`, "#quot;", "\r", " ", "\n", " ")

// Contains returns the containment edges the graph leaves implicit: from the
// spec (its first non-external spec node) to each of its tasks that has no
// part_of parent. A task with a parent hangs under it through part_of.
func Contains(g Graph) []Edge {
	var root Ref
	for _, n := range g.Nodes {
		if n.Ref.Type == NodeSpec && !n.External {
			root = n.Ref
			break
		}
	}
	if root.ID == 0 {
		return nil
	}
	child := map[Ref]bool{}
	for _, e := range g.Edges {
		if e.Relation == RelPartOf {
			child[e.From] = true
		}
	}
	var out []Edge
	for _, n := range g.Nodes {
		if n.Ref.Type == NodeTask && !n.External && !child[n.Ref] {
			out = append(out, Edge{From: root, Relation: RelContains, To: n.Ref})
		}
	}
	return out
}

// Mermaid renders the graph as a top-down flowchart; containment of the
// spec's top-level tasks is an undirected link.
func Mermaid(g Graph) string {
	var b strings.Builder
	b.WriteString("flowchart TD\n")
	for _, n := range g.Nodes {
		label := fmt.Sprintf("%s %s [%s]", n.Ref, n.Title, n.Status)
		fmt.Fprintf(&b, "  %s[\"%s\"]\n", mermaidID(n.Ref), mermaidEscaper.Replace(label))
	}
	for _, e := range g.Edges {
		fmt.Fprintf(&b, "  %s -->|%s| %s\n", mermaidID(e.From), e.Relation, mermaidID(e.To))
	}
	for _, e := range Contains(g) {
		fmt.Fprintf(&b, "  %s --- %s\n", mermaidID(e.From), mermaidID(e.To))
	}
	return b.String()
}
