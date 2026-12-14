package skills

import "slices"

// Role is a permission level.
type Role string

// Roles.
const (
	RoleRead    Role = "read"
	RoleWrite   Role = "write"
	RoleApprove Role = "approve"
	RoleAdmin   Role = "admin"
)

// Access lists the groups holding each role on a spec.
type Access struct{ Readers, Writers, Approvers, Admins []string }

// Allows reports whether p holds role r. Admin implies approve and write;
// write and approve imply read.
func (a Access) Allows(p Principal, r Role) bool {
	in := func(groups []string) bool {
		return slices.ContainsFunc(p.Groups, func(g string) bool { return slices.Contains(groups, g) })
	}
	admin := p.Admin || p.AllGroups || in(a.Admins)
	switch r {
	case RoleAdmin:
		return admin
	case RoleApprove:
		return admin || in(a.Approvers)
	case RoleWrite:
		return admin || in(a.Writers)
	case RoleRead:
		return admin || in(a.Readers) || in(a.Writers) || in(a.Approvers)
	}
	return false
}
