package web

import (
	"html/template"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// blockedStatus is the pseudo-status of the spec filter and icons: blocked is
// derived from depends_on edges, never stored.
const blockedStatus = "blocked"

// statusShapes holds the inner SVG of each status icon (16x16 viewBox, drawn
// in currentColor). Each shape differs so the status reads without colour.
var statusShapes = map[string]template.HTML{
	string(skills.SpecDraft):      `<circle cx="8" cy="8" r="6" stroke-dasharray="2.4 1.9"/>`,
	string(skills.SpecReview):     `<circle cx="8" cy="8" r="6"/><path d="M8 4a4 4 0 0 1 0 8z" class="fill"/>`,
	string(skills.SpecApproved):   `<circle cx="8" cy="8" r="6"/><path d="M5.3 8.2l1.9 1.9 3.6-3.8"/>`,
	string(skills.SpecInProgress): `<circle cx="8" cy="8" r="6"/><path d="M8 4a4 4 0 1 1-4 4h4z" class="fill"/>`,
	string(skills.SpecDone):       `<circle cx="8" cy="8" r="6.5" class="fill"/><path d="M5.3 8.2l1.9 1.9 3.6-3.8" class="knock"/>`,
	string(skills.SpecArchived):   `<rect x="2" y="3" width="12" height="3" rx="1"/><path d="M3 6v6.5a1 1 0 0 0 1 1h8a1 1 0 0 0 1-1V6M6.5 9h3"/>`,
	blockedStatus:              `<circle cx="8" cy="8" r="6"/><path d="M3.8 12.2l8.4-8.4"/>`,
}

// statusIcon renders the small icon of a spec status (or "blocked"), labelled
// with label for tooltips and screen readers.
func statusIcon(status, label string) template.HTML {
	shape, ok := statusShapes[status]
	if !ok {
		shape = `<circle cx="8" cy="8" r="6"/>`
	}
	l := template.HTMLEscapeString(label)
	return template.HTML(`<svg class="si si-` + template.HTMLEscapeString(status) +
		`" viewBox="0 0 16 16" width="14" height="14" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" role="img" aria-label="` +
		l + `"><title>` + l + `</title>` + string(shape) + `</svg>`)
}

// specIcon is the icon of a spec: blocked wins over the stored status of an
// unfinished spec, and the label names both.
func specIcon(s skills.Spec) template.HTML {
	if specBlocked(s) {
		return statusIcon(blockedStatus, "blocked ("+string(s.Status)+")")
	}
	return statusIcon(string(s.Status), string(s.Status))
}

// specBlocked is true for an unfinished spec with an unsatisfied depends_on
// target; a done or archived spec is no longer waiting on anything.
func specBlocked(s skills.Spec) bool {
	return s.Blocked && s.Status != skills.SpecDone && s.Status != skills.SpecArchived
}
