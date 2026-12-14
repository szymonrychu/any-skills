// Package skills is the domain model and the one seam (Service) of any-skills.
// It is pure: no I/O and no dependency on configuration.
package skills

import (
	"errors"
	"fmt"
)

// TenantID names one tenant.
type TenantID string

// TenantHeader carries the tenant on HTTP requests.
const TenantHeader = "X-Any-Skills-Tenant"

// WildcardGroup in a principal file grants every group.
const WildcardGroup = "*"

// Principal is the authenticated caller.
type Principal struct {
	Subject   string   `json:"subject"`
	TenantID  TenantID `json:"tenant_id"`
	Groups    []string `json:"groups"`
	Admin     bool     `json:"admin"`
	AllGroups bool     `json:"-"` // set only by the local principal loader from "*"
}

// SubjectError is a sentinel (ErrNotFound or ErrExists) naming the entity the
// caller asked for, such as "skill git-workflow". The subject comes from the
// caller's own input, so frontends may show it where they hide other wrapped
// detail.
type SubjectError struct {
	Err     error
	Subject string
}

func (e *SubjectError) Error() string { return e.Err.Error() + ": " + e.Subject }
func (e *SubjectError) Unwrap() error { return e.Err }

// NotFound is ErrNotFound naming the missing entity.
func NotFound(format string, args ...any) error {
	return &SubjectError{Err: ErrNotFound, Subject: fmt.Sprintf(format, args...)}
}

// Exists is ErrExists naming the taken entity.
func Exists(format string, args ...any) error {
	return &SubjectError{Err: ErrExists, Subject: fmt.Sprintf(format, args...)}
}

// Sentinel errors; wrap with fmt.Errorf("%w: detail", ErrX) and test with errors.Is.
var (
	ErrNotFound        = errors.New("not found")
	ErrExists          = errors.New("already exists")
	ErrInvalid         = errors.New("invalid input")
	ErrForbidden       = errors.New("forbidden")
	ErrConflict        = errors.New("conflict")
	ErrUnauthenticated = errors.New("unauthenticated")
	ErrNotImplemented  = errors.New("not implemented yet")
)

// Unauthenticated is an ErrUnauthenticated carrying a reason.
type Unauthenticated struct{ Reason string }

func (u *Unauthenticated) Error() string { return "unauthenticated: " + u.Reason }

// Is reports whether target is ErrUnauthenticated.
func (u *Unauthenticated) Is(target error) bool { return target == ErrUnauthenticated }

// Whoami is a caller's view of itself: the principal as the server resolved it
// and the roles it holds.
type Whoami struct {
	Principal
	Roles []Role `json:"roles"`
}
