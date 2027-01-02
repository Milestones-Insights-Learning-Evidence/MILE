package authz

import (
	"errors"
	"slices"
)

var (
	// ErrNotFound means the caller may not know that the record exists. The API
	// answers 404, exactly as for a record that does not exist.
	ErrNotFound = errors.New("not found")
	// ErrForbidden means the caller can see the record but may not do this to
	// it. The API answers 403.
	ErrForbidden = errors.New("not allowed")
)

// ID is a record's UUID. The zero ID means "none" and never matches anything.
type ID = [16]byte

// Grant is a role a person holds. Every role is held for one department, except
// SystemAdmin, which has none. Intern is not granted: it comes from a membership.
type Grant struct {
	Role       Role
	Department ID
}

// Caller is the signed-in person, read from the database on every request.
type Caller struct {
	ID     ID
	Grants []Grant
}

// Record is what the caller wants to act on. The service fills it from the
// database, never from the request.
type Record struct {
	Department ID
	// Intern is the person the record is about. It is zero for a record about
	// nobody, such as a cohort or a setting.
	Intern ID
	// NamesCaller: the intern's membership names the caller as a mentor, now or
	// when the membership ended.
	NamesCaller bool
	// CreatedByCaller: the caller created this task.
	CreatedByCaller bool
	// Ended: the membership has ended.
	Ended bool
	// Overdue: the mentors had the configured working days to settle this
	// reason or block, and did not (DEC53).
	Overdue bool
}

// needsActive lists what nobody can do once the membership has ended. Its last
// mentors can still settle what was pending and finish the review.
var needsActive = map[Permission]bool{
	TaskCreate: true, TaskEdit: true, TaskEditTerms: true, TaskSchedule: true, TaskSetLimits: true, TaskReassign: true, TaskMove: true, TaskComment: true,
	TaskBlock: true, TaskMarkScope: true, TaskClose: true, TaskImport: true, ReviewSelfAppraise: true,
}

// Check reports whether the caller may do p to the record: nil, ErrForbidden or
// ErrNotFound. Accounts and roles have rules of their own, so Check always
// refuses those permissions: use CheckAccount and CheckGrant.
//
// Moving a task from one intern to another needs a Check for each of them.
func Check(c Caller, p Permission, r Record) error {
	if forAccounts[p] {
		return ErrForbidden
	}
	if allowed(c, p, r) {
		return nil
	}
	// A refusal must not reveal a record about an intern the caller cannot see,
	// nor that a private note exists.
	if r.Intern != (ID{}) && (!allowed(c, TaskRead, r) || p == NotebookReadShared || p == NotebookOverride) {
		return ErrNotFound
	}
	return ErrForbidden
}

func allowed(c Caller, p Permission, r Record) bool {
	if c.ID == (ID{}) {
		return false
	}
	if r.Intern != (ID{}) {
		if r.Ended && needsActive[p] {
			return false
		}
		// About yourself you are only an intern, whatever other roles you hold
		// (docs/permissions.md, section 5, rule 1).
		if r.Intern == c.ID {
			s := roles[Intern][p]
			if p == TaskAnswerTiming && r.Ended { // the last mentors answer instead
				return false
			}
			return s == own || s == ownCreated && r.CreatedByCaller
		}
	}
	return slices.ContainsFunc(c.Grants, func(g Grant) bool {
		switch roles[g.Role][p] {
		case installation:
			return true
		case department:
			return sameDepartment(g, r.Department)
		case departmentLate:
			return sameDepartment(g, r.Department) && r.Overdue
		case named:
			return r.Intern != (ID{}) && r.NamesCaller
		default: // own is handled above: it never comes from a grant
			return false
		}
	})
}

func sameDepartment(g Grant, department ID) bool {
	return department != (ID{}) && g.Department == department
}

// Scope returns where the caller holds p, for queries that list records: in the
// whole installation, or in some departments. Nowhere is no departments.
func Scope(c Caller, p Permission) (everywhere bool, departments []ID) {
	for _, g := range c.Grants {
		switch roles[g.Role][p] {
		case installation:
			everywhere = true
		case department:
			departments = append(departments, g.Department)
		}
	}
	return everywhere, departments
}
