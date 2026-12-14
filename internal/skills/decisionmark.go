package skills

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var markerLine = regexp.MustCompile(`^\s*\[\[decision:([0-9]+)\]\]\s*$`)

// DecisionMarker is the line that places decision id in a card body.
func DecisionMarker(id int64) string { return "[[decision:" + strconv.FormatInt(id, 10) + "]]" }

// BodyPart is a run of text or, when Decision is not 0, one decision marker.
type BodyPart struct {
	Text     string
	Decision int64
}

// SplitDecisions cuts body at the lines holding only a decision marker, outside
// fenced code. Text parts keep their line breaks, so joining them with the
// marker lines gives the body back; an empty body has no parts.
func SplitDecisions(body string) []BodyPart {
	var (
		parts []BodyPart
		text  strings.Builder
		fence string
	)
	flush := func() {
		if text.Len() > 0 {
			parts = append(parts, BodyPart{Text: text.String()})
			text.Reset()
		}
	}
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	for i, line := range lines {
		nl := "\n"
		if i == len(lines)-1 {
			nl = ""
		}
		if !fenceLine(&fence, line) {
			if m := markerLine.FindStringSubmatch(line); m != nil {
				if id, err := strconv.ParseInt(m[1], 10, 64); err == nil && id > 0 {
					flush()
					parts = append(parts, BodyPart{Decision: id})
					continue
				}
			}
		}
		text.WriteString(line + nl)
	}
	flush()
	return parts
}

// OpenFence returns the fence (for example "```") that body ends inside, or ""
// when it ends outside fenced code. A marker appended inside a fence would be
// code, so the caller closes the fence first.
func OpenFence(body string) string {
	fence := ""
	for _, line := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		fenceLine(&fence, line)
	}
	return fence
}

// fenceLine reports whether line opens, closes or is inside fenced code and
// tracks the open fence in fence. Markdown parsing here shares it.
func fenceLine(fence *string, line string) bool {
	if *fence != "" {
		if strings.HasPrefix(strings.TrimLeft(line, " "), *fence) {
			*fence = ""
		}
		return true
	}
	if m := fenceOpen.FindStringSubmatch(line); m != nil {
		*fence = m[1]
		return true
	}
	return false
}

// ResolveDecision returns the decision a marker of id shows: a replaced one
// gives way to the newest decision of its chain, a withdrawn one is shown as
// it is. replaces lists, ascending, the decisions the shown one replaced
// directly. ok is false for an unknown id and for a chain that does not end.
func ResolveDecision(byID map[int64]Decision, id int64) (d Decision, replaces []int64, ok bool) {
	d, ok = byID[id]
	for hops := 0; ok && d.ReplacedBy != 0; hops++ {
		if hops > len(byID) {
			return Decision{}, nil, false
		}
		d, ok = byID[d.ReplacedBy]
	}
	if !ok {
		return Decision{}, nil, false
	}
	for _, o := range byID {
		if o.ReplacedBy == d.ID {
			replaces = append(replaces, o.ID)
		}
	}
	slices.Sort(replaces)
	return d, replaces, true
}
