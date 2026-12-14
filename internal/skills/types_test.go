package skills

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestParseRefRoundTrip(t *testing.T) {
	for _, s := range []string{"S-1", "T-34", "S-9223372036854775807"} {
		r, err := ParseRef(s)
		if err != nil || r.String() != s {
			t.Errorf("%s: %v %v", s, r, err)
		}
		b, _ := json.Marshal(map[string]Ref{"r": r})
		var back map[string]Ref
		if err := json.Unmarshal(b, &back); err != nil || back["r"] != r {
			t.Errorf("json %s: %s %v", s, b, err)
		}
	}
	for _, s := range []string{"", "S-0", "X-1", "T-", "T-1x", "S--1", "T-+1", "s-1", "S1"} {
		if _, err := ParseRef(s); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: want ErrInvalid, got %v", s, err)
		}
	}
}
