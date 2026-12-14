package skillmd

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// Header is what the service reads from the header block. Raw is the text given
// to ReadHeader, and the With methods change nothing else in it.
type Header struct {
	Raw, Name, Description string // Description without surrounding white space
	ManualOnly             bool   // disable-model-invocation is true
	HasName                bool   // the block has the key name
	Found                  bool   // there is a block between --- lines

	name, desc place
}

// place is where a value stands in Raw, or where its line is to be added.
type place struct {
	start, stop   int
	before, after string // text around a value that is added
}

func (p place) put(raw, value string) string {
	return raw[:p.start] + p.before + value + p.after + raw[p.stop:]
}

// ReadHeader reads a header block, with or without a byte order mark and blank
// lines around it. Text without a block gives a Header with nothing Found.
// Malformed YAML, a block that is not a mapping and a name or description that
// is not plain text are refused.
func ReadHeader(raw string) (Header, error) {
	h := Header{Raw: raw}
	start, stop, _, ok := block(raw)
	if !ok {
		return h, nil
	}
	h.Found = true
	m, err := readMapping(raw[start:stop])
	if err != nil {
		return Header{}, headerError("%v", err)
	}
	if v := m.value("disable-model-invocation"); v != nil {
		var on any
		h.ManualOnly = v.Decode(&on) == nil && on == true
	}

	_, name := m.find("name")
	_, desc := m.find("description")
	for key, n := range map[string]*yaml.Node{"name": name, "description": desc} {
		if n != nil && n.Kind != yaml.ScalarNode {
			return Header{}, headerError("%s is not text", key)
		}
	}
	b := blockText{raw: raw, start: start, stop: stop, indent: m.indent()}
	if name != nil {
		h.HasName, h.Name = true, scalarText(name)
		h.name = b.place(m, "name")
		if !m.reads(raw, h.name, "name") {
			return Header{}, headerError("the name is written in a way that cannot be edited; write it as name: %s", strconv.Quote(h.Name))
		}
	}
	if desc != nil {
		h.Description = strings.TrimSpace(scalarText(desc))
		h.desc = b.place(m, "description")
	} else {
		h.desc = b.newLine(h, "description")
	}
	if !m.reads(raw, h.desc, "description") {
		return Header{}, headerError("the description cannot be edited; write one key per line")
	}
	return h, nil
}

func headerError(format string, a ...any) error {
	return fmt.Errorf("%w: the header of SKILL.md cannot be read: %s", skills.ErrInvalid, fmt.Sprintf(format, a...))
}

// WithName returns the header with the name in place of the old one. A header
// without a name stays without one.
func (h Header) WithName(name string) string {
	if !h.HasName || h.Name == name {
		return h.Raw
	}
	return h.name.put(h.Raw, scalar(name, h.Raw[h.name.start:h.name.stop]))
}

// WithDescription returns the header with another description, written the way
// the old one was if that can hold it. Text without a block stays as it is:
// NewHeader makes one.
func (h Header) WithDescription(d string) string {
	d = strings.TrimSpace(lf(d))
	if !h.Found || h.Description == d {
		return h.Raw
	}
	old := h.Raw[h.desc.start:h.desc.stop]
	if v, ok := blockScalar(d, old); ok {
		raw := h.desc.put(h.Raw, v)
		if got, err := ReadHeader(raw); err == nil && got.Description == d && got.Name == h.Name {
			return raw
		}
	}
	return h.desc.put(h.Raw, scalar(d, old))
}

// NewHeader makes a header block with a blank line after it.
func NewHeader(name, description, eol string) string {
	d := strings.TrimSpace(lf(description))
	return strings.Join([]string{"---", "name: " + scalar(name, ""), "description: " + scalar(d, ""), "---", "", ""}, eol)
}

func lf(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

// mapping is the one YAML document of a header block; its node is nil when the
// block is empty.
type mapping struct{ *yaml.Node }

func readMapping(s string) (mapping, error) {
	dec := yaml.NewDecoder(strings.NewReader(s))
	var doc, more yaml.Node
	if err := dec.Decode(&doc); errors.Is(err, io.EOF) {
		return mapping{}, nil
	} else if err != nil {
		return mapping{}, err
	}
	if err := dec.Decode(&more); !errors.Is(err, io.EOF) {
		return mapping{}, errors.New("there is text after the end of the YAML")
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return mapping{}, errors.New("it is not a list of keys and values")
	}
	var all map[any]any // refuses a key that is there twice
	if err := doc.Decode(&all); err != nil {
		return mapping{}, err
	}
	return mapping{doc.Content[0]}, nil
}

func (m mapping) find(key string) (k, v *yaml.Node) {
	if m.Node == nil {
		return nil, nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if k := m.Content[i]; k.Kind == yaml.ScalarNode && k.Value == key {
			return k, m.Content[i+1]
		}
	}
	return nil, nil
}

func (m mapping) value(key string) *yaml.Node {
	_, v := m.find(key)
	return v
}

// indent is how far the keys are indented.
func (m mapping) indent() int {
	if m.Node == nil || len(m.Content) == 0 {
		return 0
	}
	return m.Content[0].Column - 1
}

// reads reports whether raw with a word put at p is a header in which key has
// that word as its value and everything else is as in m. It proves that a value
// can be replaced.
func (m mapping) reads(raw string, p place, key string) bool {
	const word = "x"
	raw = p.put(raw, word)
	start, stop, _, ok := block(raw)
	if !ok {
		return false
	}
	got, err := readMapping(raw[start:stop])
	if err != nil {
		return false
	}
	if v := got.value(key); v == nil || v.Kind != yaml.ScalarNode || v.Value != word {
		return false
	}
	return sameExcept(m, got, key)
}

func sameExcept(a, b mapping, key string) bool {
	rest := func(m mapping) (out []*yaml.Node) {
		if m.Node == nil {
			return nil
		}
		skip, _ := m.find(key)
		for i := 0; i+1 < len(m.Content); i += 2 {
			if m.Content[i] != skip {
				out = append(out, m.Content[i], m.Content[i+1])
			}
		}
		return out
	}
	return sameNodes(rest(a), rest(b))
}

func sameNodes(a, b []*yaml.Node) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Kind != b[i].Kind || a[i].Tag != b[i].Tag || a[i].Value != b[i].Value || a[i].Anchor != b[i].Anchor || !sameNodes(a[i].Content, b[i].Content) {
			return false
		}
	}
	return true
}

// scalarText is the text of a scalar; the YAML null, written or not, is none.
func scalarText(n *yaml.Node) string {
	if n.Tag == "!!null" {
		return ""
	}
	return n.Value
}

// blockText finds values in the YAML raw[start:stop], whose keys are indented by
// indent spaces. yaml.v3 says where a value starts but not where it ends. A
// wrong answer is harmless: ReadHeader tries every place before it is used.
type blockText struct {
	raw                 string
	start, stop, indent int
}

func (b blockText) place(m mapping, key string) place {
	k, v := m.find(key)
	start := b.offset(v)
	if v.Value == "" && v.Tag == "!!null" { // nothing is written
		at := b.offset(k)
		at += strings.IndexByte(b.raw[at:], ':') + 1
		return place{start: at, stop: at, before: " "}
	}
	p := place{start: start, stop: start}
	s := b.raw[start:b.stop]
	switch {
	case strings.HasPrefix(s, `"`):
		p.stop += quotedLen(s, '"')
	case strings.HasPrefix(s, "'"):
		p.stop += quotedLen(s, '\'')
	case strings.HasPrefix(s, "|"), strings.HasPrefix(s, ">"):
		p.stop += b.blockScalarLen(s)
	default:
		p.stop += b.plainLen(s)
	}
	return p
}

// newLine is the place of a new key: the line after the name, else the last line
// of the block.
func (b blockText) newLine(h Header, key string) place {
	at := b.stop
	if h.HasName {
		ls := splitLines(b.raw[h.name.stop:b.stop])
		at = h.name.stop + len(ls[0].text) + len(ls[0].end)
	}
	return place{start: at, stop: at, before: strings.Repeat(" ", b.indent) + key + ": ", after: mainEOL(b.raw)}
}

// offset is the place in raw that a node's line and column name. YAML counts
// characters, and takes more characters than splitLines for line endings.
func (b blockText) offset(n *yaml.Node) int {
	pos, s := b.start, b.raw[b.start:b.stop]
	for row, col := 1, 1; row < n.Line || row == n.Line && col < n.Column; {
		r, size := utf8.DecodeRuneInString(s)
		switch {
		case size == 0:
			return pos
		case strings.HasPrefix(s, "\r\n"):
			size = 2
			fallthrough
		case r == '\r', r == '\n', r == '\u0085', r == '\u2028', r == '\u2029':
			row, col = row+1, 1
		default:
			col++
		}
		pos, s = pos+size, s[size:]
	}
	return pos
}

// quotedLen is the length of the quoted value that s starts with.
func quotedLen(s string, quote byte) int {
	for i := 1; i < len(s); i++ {
		switch {
		case quote == '"' && s[i] == '\\':
			i++
		case s[i] != quote:
		case quote == '\'' && i+1 < len(s) && s[i+1] == quote:
			i++
		default:
			return i + 1
		}
	}
	return len(s)
}

// plainLen is the length of the value without quotes that s starts with: up to
// a comment or the next line that is not indented deeper than the keys.
func (b blockText) plainLen(s string) int {
	stop, pos := 0, 0
	for i, l := range splitLines(s) {
		t := strings.TrimLeft(l.text, " \t")
		if i > 0 && t != "" && (len(l.text)-len(t) <= b.indent || t[0] == '#') {
			break
		}
		t = l.text
		comment := strings.Index(strings.ReplaceAll(t, "\t#", " #"), " #")
		if comment >= 0 {
			t = t[:comment]
		}
		if t = strings.TrimRight(t, " \t"); t != "" {
			stop = pos + len(t)
		}
		if comment >= 0 {
			break
		}
		pos += len(l.text) + len(l.end)
	}
	return stop
}

// blockScalarLen is the length of the | or > value that s starts with, up to the
// end of its last line of text.
func (b blockText) blockScalarLen(s string) int {
	ls := splitLines(s)
	stop, pos := len(ls[0].text), len(ls[0].text)+len(ls[0].end)
	deep := b.indent + 1
	for _, l := range ls[1:] {
		if !l.blank() {
			in := len(l.text) - len(strings.TrimLeft(l.text, " "))
			if in < deep {
				break
			}
			if stop == len(ls[0].text) && !strings.ContainsAny(strings.Fields(ls[0].text)[0], "123456789") {
				deep = in
			}
			stop = pos + len(l.text)
		}
		pos += len(l.text) + len(l.end)
	}
	return stop
}

var newlines = regexp.MustCompile(`\n+`)

// blockScalar writes s as the | or > value that old is, with its first line and
// indentation. It does not check that the value reads back as s.
func blockScalar(s, old string) (string, bool) {
	if s == "" || old == "" || old[0] != '|' && old[0] != '>' {
		return "", false
	}
	ls := splitLines(old)
	indent := ""
	for _, l := range ls[1:] {
		if !l.blank() {
			indent = l.text[:len(l.text)-len(strings.TrimLeft(l.text, " "))]
			break
		}
	}
	if indent == "" {
		return "", false
	}
	eol := ls[0].end
	// Folding turns one line ending into a space, so a paragraph needs one more
	// than the text has.
	if old[0] == '>' {
		s = newlines.ReplaceAllString(s, "$0\n")
	}
	var out strings.Builder
	out.WriteString(ls[0].text)
	for _, t := range strings.Split(s, "\n") {
		out.WriteString(eol)
		if t != "" {
			out.WriteString(indent + t)
		}
	}
	return out.String(), true
}

// scalar writes s on one line the way old was written, in double quotes when
// that cannot hold it.
func scalar(s, old string) string {
	var v string
	switch {
	case strings.HasPrefix(old, `"`):
	case strings.HasPrefix(old, "'"):
		v = "'" + strings.ReplaceAll(s, "'", "''") + "'"
	default:
		// yaml.v3 adds quotes to a text that is not plain, like true and 123.
		if b, err := yaml.Marshal(s); err == nil && string(b) == s+"\n" {
			v = s
		}
	}
	var back map[string]any
	if v != "" && yaml.Unmarshal([]byte("v: "+v), &back) == nil && back["v"] == s {
		return v
	}
	return doubleQuoted(s)
}

func doubleQuoted(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x20 || r >= 0x7f && r <= 0x9f || r == '\u2028' || r == '\u2029' || r == '\ufeff' || r == '\ufffe' || r == '\uffff':
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
