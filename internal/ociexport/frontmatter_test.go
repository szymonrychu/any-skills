package ociexport_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/szymonrychu/any-skills/internal/ociexport"
	"gopkg.in/yaml.v3"
)

type specHeader struct {
	Name          string            `yaml:"name"`
	Description   string            `yaml:"description"`
	License       string            `yaml:"license"`
	Compatibility string            `yaml:"compatibility"`
	Metadata      map[string]string `yaml:"metadata"`
	AllowedTools  any               `yaml:"allowed-tools"`
}

func decodeSpec(t *testing.T, out []byte) specHeader {
	t.Helper()
	rest, ok := bytes.CutPrefix(out, []byte("---\n"))
	if !ok {
		t.Fatalf("no header in %q", out)
	}
	head, _, ok := strings.Cut(string(rest), "\n---\n")
	if !ok {
		t.Fatalf("no closing line in %q", out)
	}
	var h specHeader
	dec := yaml.NewDecoder(strings.NewReader(head))
	dec.KnownFields(true)
	if err := dec.Decode(&h); err != nil {
		t.Fatalf("header does not decode strictly: %v\n%s", err, head)
	}
	return h
}

func TestNormalize(t *testing.T) {
	const body = "\n# Title\r\n\r\nText: with `code`.\n"
	doc := func(head string) []byte { return []byte("---\n" + head + "---\n" + body) }

	t.Run("folds unknown keys into metadata", func(t *testing.T) {
		out, err := ociexport.Normalize(doc("name: pr\ndescription: d\ndisable-model-invocation: true\nargument-hint: \"<x>\"\nmetadata:\n  credits:\n    author: a\n    url: u\n"))
		if err != nil {
			t.Fatal(err)
		}
		m := decodeSpec(t, out).Metadata
		if m["disable-model-invocation"] != "true" || m["argument-hint"] != "<x>" || m["credits.author"] != "a" || m["credits.url"] != "u" {
			t.Fatalf("metadata = %v", m)
		}
		if !strings.HasSuffix(string(out), "---\n"+body) {
			t.Fatalf("body changed: %q", out)
		}
	})
	t.Run("spec clean header keeps its values", func(t *testing.T) {
		out, err := ociexport.Normalize(doc("name: tdd\ndescription: d\nlicense: MIT\ncompatibility: any\nmetadata:\n  k: v\nallowed-tools: Bash Read\n"))
		if err != nil {
			t.Fatal(err)
		}
		h := decodeSpec(t, out)
		if h.Name != "tdd" || h.License != "MIT" || h.Compatibility != "any" || h.Metadata["k"] != "v" || h.AllowedTools != "Bash Read" || len(h.Metadata) != 1 {
			t.Fatalf("header = %+v", h)
		}
	})
	t.Run("cuts long description and keeps a tool list", func(t *testing.T) {
		out, err := ociexport.Normalize(doc("name: a\ndescription: " + strings.Repeat("x", 2000) + "\nallowed-tools: [Bash, Read]\n"))
		if err != nil {
			t.Fatal(err)
		}
		h := decodeSpec(t, out)
		if len(h.Description) != 1024 {
			t.Fatalf("description = %d characters", len(h.Description))
		}
		if l, ok := h.AllowedTools.([]any); !ok || len(l) != 2 {
			t.Fatalf("allowed-tools = %#v", h.AllowedTools)
		}
	})
	t.Run("reads a header that is not strict yaml", func(t *testing.T) {
		out, err := ociexport.Normalize(doc("name: a\ndescription: Use when: the user asks\nargument-hint: <x>\n"))
		if err != nil {
			t.Fatal(err)
		}
		h := decodeSpec(t, out)
		if h.Description != "Use when: the user asks" || h.Metadata["argument-hint"] != "<x>" {
			t.Fatalf("header = %+v", h)
		}
	})
	t.Run("refuses a bad name", func(t *testing.T) {
		if _, err := ociexport.Normalize(doc("name: Bad_Name\ndescription: d\n")); err == nil {
			t.Fatal("no error")
		}
	})
}
