package authz

import "slices"

// forAccounts lists the permissions that CheckAccount and CheckGrant decide.
var forAccounts = map[Permission]bool{
	AccountRead: true, AccountInvite: true, AccountReset: true, AccountDeactivate: true, AccountReactivate: true,
	RoleGrantMentor: true, RoleGrantEvidence: true, RoleGrantSystem: true,
}

// Account is someone's account as the target of an action. For an invitation it
// is the account about to be created, with the roles and memberships it will have.
type Account struct {
	ID     ID
	Grants []Grant
	// InternIn lists the departments of the person's memberships, active or ended.
	InternIn []ID
	// NamesCaller: one of those memberships names the caller as a mentor.
	NamesCaller bool
}

// CheckAccount reports whether the caller may do p, one of the account.*
// permissions, to the account.
//
// It cannot see whether this is the last active HR or system administrator. The
// service checks that in the transaction that makes the change (rule 9).
func CheckAccount(c Caller, p Permission, a Account) error {
	switch p {
	case AccountRead, AccountDeactivate, AccountReset, AccountReactivate:
		if !reaches(c, AccountRead, a) {
			return ErrNotFound
		}
	case AccountInvite: // there is no account yet, so nothing to hide
	default:
		return ErrForbidden
	}
	if !reaches(c, p, a) {
		return ErrForbidden
	}
	// Changing your own password takes the one you have. A reset link for your own
	// account would be a way around that for whoever finds your computer unlocked.
	if p == AccountReset && a.ID == c.ID {
		return ErrForbidden
	}
	// Inviting, resetting or reactivating an account gives someone the use of
	// every role it holds, so the caller must be allowed to grant each one.
	// Without this, a system administrator could reset an HR administrator's
	// password, sign in as them and read evidence (rule 8). Deactivating is held
	// to the same rule, except for those who appoint administrators (PM-8).
	if p != AccountRead && !(p == AccountDeactivate && deactivatesAnyone(c, a)) {
		for _, g := range a.Grants {
			if !mayGrant(c, g) {
				return ErrForbidden
			}
		}
		for _, d := range a.InternIn {
			if !holds(c, MembershipManage, d) {
				return ErrForbidden
			}
		}
	}
	return nil
}

// deactivatesAnyone reports whether the caller reaches the account through a
// role that also appoints administrators. Each role is looked at alone, so being
// HR in one department gives nothing extra in another.
func deactivatesAnyone(c Caller, a Account) bool {
	return slices.ContainsFunc(c.Grants, func(g Grant) bool {
		appoints := roles[g.Role][RoleGrantEvidence] != none || roles[g.Role][RoleGrantSystem] != none
		return appoints && reaches(Caller{ID: c.ID, Grants: []Grant{g}}, AccountDeactivate, a)
	})
}

// CheckGrant reports whether the caller may give the role to a person, or take
// it away. The service also keeps the last administrators, as for CheckAccount.
func CheckGrant(c Caller, person ID, g Grant) error {
	if person == c.ID || !mayGrant(c, g) { // no one changes their own roles (rule 9)
		return ErrForbidden
	}
	return nil
}

func mayGrant(c Caller, g Grant) bool {
	switch g.Role {
	case Mentor:
		return holds(c, RoleGrantMentor, g.Department)
	case DepartmentAdmin, HRAdmin:
		return holds(c, RoleGrantEvidence, g.Department)
	case SystemAdmin:
		return g.Department == (ID{}) && holds(c, RoleGrantSystem, ID{})
	default: // an intern is made by a membership, and an unknown role by nobody
		return false
	}
}

// holds reports whether one of the caller's roles has p for the department.
func holds(c Caller, p Permission, department ID) bool {
	return allowed(c, p, Record{Department: department})
}

// reaches reports whether the account is in the scope the caller has for p. An
// account is in every department where it holds a role or has a membership.
func reaches(c Caller, p Permission, a Account) bool {
	if c.ID == (ID{}) {
		return false
	}
	if p == AccountRead && a.ID == c.ID {
		return true
	}
	return slices.ContainsFunc(c.Grants, func(g Grant) bool {
		switch roles[g.Role][p] {
		case installation:
			return true
		case department:
			return slices.ContainsFunc(a.InternIn, func(d ID) bool { return sameDepartment(g, d) }) ||
				slices.ContainsFunc(a.Grants, func(held Grant) bool { return sameDepartment(g, held.Department) })
		case named:
			return a.NamesCaller
		default:
			return false
		}
	})
}
