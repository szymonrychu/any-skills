package ociexport

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/szymonrychu/any-skills/internal/skills"
	"gopkg.in/yaml.v3"
)

const (
	maxDescription   = 1024
	maxCompatibility = 500
)

var lenientLine = regexp.MustCompile(`^([A-Za-z0-9_][A-Za-z0-9_.-]*):(?:[ \t]+(.*?))?[ \t]*$`)

type pair struct {
	key string
	val *yaml.Node
}

// Normalize rewrites the header of a SKILL.md to the Agent Skills spec: name,
// description, license, compatibility, allowed-tools and metadata (string to
// string). Every other key is folded into metadata, nested maps flattened to
// dotted keys; a key metadata already has wins. The body is left as it is. A
// header whose name is not a valid skill name is an error.
func Normalize(markdown []byte) ([]byte, error) {
	head, body, ok := splitHeader(string(markdown))
	if !ok {
		return nil, errors.New("SKILL.md has no header block")
	}
	pairs, err := readPairs(head)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	meta := map[string]string{}
	var folded []pair
	for _, p := range pairs {
		text := p.val.Value
		scalar := p.val.Kind == yaml.ScalarNode
		switch {
		case p.key == "name" && scalar:
			out["name"] = text
		case p.key == "description" && scalar:
			out["description"] = truncate(strings.TrimSpace(text), maxDescription)
		case p.key == "license" && scalar:
			out["license"] = text
		case p.key == "compatibility" && scalar:
			out["compatibility"] = truncate(text, maxCompatibility)
		case p.key == "allowed-tools" && (scalar || stringList(p.val) != nil):
			if scalar {
				out["allowed-tools"] = text
			} else {
				out["allowed-tools"] = stringList(p.val)
			}
		case p.key == "metadata" && p.val.Kind == yaml.MappingNode:
			flatten("", p.val, meta, true)
		default:
			folded = append(folded, p)
		}
	}
	for _, p := range folded {
		flatten(p.key, p.val, meta, false)
	}
	if name, _ := out["name"].(string); !skills.ValidName(name) {
		return nil, fmt.Errorf("name %q is not a valid skill name", name)
	}
	if len(meta) > 0 {
		out["metadata"] = meta
	}
	enc, err := yaml.Marshal(out)
	if err != nil {
		return nil, err
	}
	return []byte("---\n" + string(enc) + "---\n" + body), nil
}

// splitHeader returns the YAML between the first line, which must be ---, and
// the next --- line, and everything after that line.
func splitHeader(s string) (head, body string, ok bool) {
	s = strings.TrimPrefix(s, "\xef\xbb\xbf")
	pos, start := 0, -1
	for i := 0; pos < len(s); i++ {
		end := strings.IndexByte(s[pos:], '\n')
		next := len(s)
		if end >= 0 {
			next = pos + end + 1
		}
		dashes := strings.TrimRight(s[pos:next], " \t\r\n") == "---"
		switch {
		case i == 0 && !dashes:
			return "", "", false
		case i == 0:
			start = next
		case dashes:
			return s[start:pos], s[next:], true
		}
		pos = next
	}
	return "", "", false
}

// readPairs reads the top-level keys of a header as YAML, else line by line as
// Claude Code does, for a header that is not strict YAML.
func readPairs(head string) ([]pair, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(head), &doc); err == nil && len(doc.Content) == 1 && doc.Content[0].Kind == yaml.MappingNode {
		m := doc.Content[0].Content
		pairs := make([]pair, 0, len(m)/2)
		for i := 0; i+1 < len(m); i += 2 {
			pairs = append(pairs, pair{m[i].Value, m[i+1]})
		}
		return pairs, nil
	}
	var pairs []pair
	for _, l := range strings.Split(head, "\n") {
		l = strings.TrimRight(l, "\r")
		if t := strings.TrimSpace(l); t == "" || t[0] == '#' {
			continue
		}
		m := lenientLine.FindStringSubmatch(l)
		if m == nil {
			return nil, fmt.Errorf("header line %q is not a key and a value", l)
		}
		n := &yaml.Node{Kind: yaml.ScalarNode, Value: m[2]}
		var one yaml.Node
		if yaml.Unmarshal([]byte("v: "+m[2]), &one) == nil && len(one.Content) == 1 && len(one.Content[0].Content) == 2 {
			n = one.Content[0].Content[1]
		}
		pairs = append(pairs, pair{m[1], n})
	}
	return pairs, nil
}

func stringList(n *yaml.Node) []string {
	if n.Kind != yaml.SequenceNode {
		return nil
	}
	out := make([]string, 0, len(n.Content))
	for _, c := range n.Content {
		if c.Kind != yaml.ScalarNode {
			return nil
		}
		out = append(out, c.Value)
	}
	return out
}

// flatten writes n under key into meta: scalars as their text, lists comma
// joined, maps one level per dot. With overwrite false an existing key stays.
func flatten(key string, n *yaml.Node, meta map[string]string, overwrite bool) {
	set := func(k, v string) {
		if _, has := meta[k]; overwrite || !has {
			meta[k] = v
		}
	}
	switch n.Kind {
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			k := n.Content[i].Value
			if key != "" {
				k = key + "." + k
			}
			flatten(k, n.Content[i+1], meta, overwrite)
		}
	case yaml.SequenceNode:
		parts := make([]string, 0, len(n.Content))
		for _, c := range n.Content {
			if c.Kind == yaml.ScalarNode {
				parts = append(parts, c.Value)
				continue
			}
			sub := map[string]string{}
			flatten("", c, sub, true)
			b, _ := yaml.Marshal(sub)
			parts = append(parts, strings.TrimSpace(string(b)))
		}
		set(key, strings.Join(parts, ","))
	case yaml.AliasNode:
		if n.Alias != nil {
			flatten(key, n.Alias, meta, overwrite)
		}
	default:
		set(key, n.Value)
	}
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
