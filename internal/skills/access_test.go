package skills

import "testing"

func TestAccessAllows(t *testing.T) {
	a := Access{Readers: []string{"r"}, Writers: []string{"w"}, Approvers: []string{"p"}, Admins: []string{"a"}}
	g := func(gs ...string) Principal { return Principal{Groups: gs} }
	roles := []Role{RoleRead, RoleWrite, RoleApprove, RoleAdmin}
	tests := []struct {
		name string
		p    Principal
		want [4]bool // read write approve admin
	}{
		{"nobody", g("x"), [4]bool{}},
		{"reader", g("r"), [4]bool{true, false, false, false}},
		{"writer", g("w"), [4]bool{true, true, false, false}},
		{"approver", g("p"), [4]bool{true, false, true, false}},
		{"admin group", g("a"), [4]bool{true, true, true, true}},
		{"admin flag", Principal{Admin: true}, [4]bool{true, true, true, true}},
		{"all groups", Principal{AllGroups: true}, [4]bool{true, true, true, true}},
	}
	for _, tc := range tests {
		for i, r := range roles {
			if got := a.Allows(tc.p, r); got != tc.want[i] {
				t.Errorf("%s %s: got %v", tc.name, r, got)
			}
		}
	}
	if a.Allows(Principal{Admin: true}, "bogus") {
		t.Error("unknown role must be denied")
	}
}
