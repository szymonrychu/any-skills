package skills

import "time"

// Comment is an append-only remark on a spec or one of its tasks.
type Comment struct {
	ID        int64     `json:"id"`
	Spec      string    `json:"spec"`
	Task      *Ref      `json:"task,omitempty"` // nil for a comment on the spec
	Body      string    `json:"body"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
}

// Decision is a question with options on a spec or one of its tasks.
// Recommended and Chosen index Options; -1 means none (Chosen -1 is open).
// ReplacedBy (another decision of the spec, 0 for none) and Withdrawn retire
// a question without an answer.
type Decision struct {
	ID          int64      `json:"id"`
	Spec        string     `json:"spec"`
	Task        *Ref       `json:"task,omitempty"`
	Question    string     `json:"question"`
	Options     []string   `json:"options"`
	Recommended int        `json:"recommended"`
	Chosen      int        `json:"chosen"`
	Note        string     `json:"note,omitempty"`
	ReplacedBy  int64      `json:"replaced_by,omitempty"`
	Withdrawn   bool       `json:"withdrawn,omitempty"`
	DecidedBy   string     `json:"decided_by,omitempty"`
	DecidedAt   *time.Time `json:"decided_at,omitempty"`
	CreatedBy   string     `json:"created_by"`
	CreatedAt   time.Time  `json:"created_at"`
}

// Open reports whether the question waits for an answer: no option is chosen
// and it is neither replaced nor withdrawn.
func (d Decision) Open() bool { return d.Chosen < 0 && d.ReplacedBy == 0 && !d.Withdrawn }

// Retired reports whether the question was replaced or withdrawn.
func (d Decision) Retired() bool { return d.ReplacedBy != 0 || d.Withdrawn }

// DecisionInput creates a decision; Chosen set records one already taken
// (an import), else it stays open. Card, when not 0, is a card of the same
// spec that gets the decision marker appended to its body in the same write.
// Replaces, when not 0, is an older decision of the same spec that is marked
// as replaced by this one in the same write.
type DecisionInput struct {
	Question    string   `json:"question"`
	Options     []string `json:"options"`
	Recommended int      `json:"recommended"`
	Chosen      int      `json:"chosen"`
	Note        string   `json:"note"`
	Card        int      `json:"card,omitempty"`
	Replaces    int64    `json:"replaces,omitempty"`
}

// DecideInput is one action on a decision: choose an option (Chosen), mark it
// replaced by another decision of the spec (ReplacedBy) or withdraw it. Exactly
// one of the three is set. Note, when not empty, replaces the stored note.
type DecideInput struct {
	Chosen     *int   `json:"chosen,omitempty"`
	Note       string `json:"note,omitempty"`
	ReplacedBy int64  `json:"replaced_by,omitempty"`
	Withdraw   bool   `json:"withdraw,omitempty"`
}

// Validate checks that exactly one action is given and the note fits.
func (in DecideInput) Validate() error {
	n := 0
	if in.Chosen != nil {
		n++
		if *in.Chosen < 0 {
			return invalid("chosen must be an option index")
		}
	}
	if in.ReplacedBy != 0 {
		n++
		if in.ReplacedBy < 0 {
			return invalid("replaced_by must be a decision id")
		}
	}
	if in.Withdraw {
		n++
	}
	if n != 1 {
		return invalid("give exactly one of chosen, replaced_by and withdraw")
	}
	return runesBetween("note", in.Note, 0, 2000)
}

// DecisionFilter narrows ListDecisions; Open nil means any.
type DecisionFilter struct {
	Spec string `json:"spec"`
	Open *bool  `json:"open"`
}

// Validate checks the question, 2 to 10 options and both indexes.
func (in DecisionInput) Validate() error {
	if err := runesBetween("question", in.Question, 1, 500); err != nil {
		return err
	}
	if len(in.Options) < 2 || len(in.Options) > 10 {
		return invalid("a decision has 2 to 10 options")
	}
	for _, o := range in.Options {
		if err := runesBetween("option", o, 1, 500); err != nil {
			return err
		}
	}
	if err := validChoice("recommended", in.Recommended, len(in.Options)); err != nil {
		return err
	}
	if err := validChoice("chosen", in.Chosen, len(in.Options)); err != nil {
		return err
	}
	if in.Card < 0 || in.Replaces < 0 {
		return invalid("card and replaces must not be negative")
	}
	return runesBetween("note", in.Note, 0, 2000)
}

// validChoice allows -1 (none) or an index into n options.
func validChoice(field string, i, n int) error {
	if i < -1 || i >= n {
		return invalid("%s must be -1 (none) or an option index 0 to %d", field, n-1)
	}
	return nil
}

// ValidComment checks a comment body.
func ValidComment(body string) error {
	if len(body) > MaxBody {
		return invalid("body exceeds %d bytes", MaxBody)
	}
	return runesBetween("body", body, 1, MaxBody)
}
