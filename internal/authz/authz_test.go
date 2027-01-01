package authz

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

var (
	me, someone    = ID{1}, ID{2}
	engineering    = ID{10}
	sales          = ID{11}
	columnRoles    = []Role{Intern, Mentor, DepartmentAdmin, HRAdmin, SystemAdmin}
	documentScopes = map[scope]string{
		none: "-", own: "own", ownCreated: "own, if created", named: "named", department: "dept",
		departmentLate: "dept, after 5 working days", installation: "all",
	}
)

func as(held ...Role) Caller {
	c := Caller{ID: me}
	for _, r := range held {
		g := Grant{Role: r, Department: engineering}
		if r == SystemAdmin {
			g.Department = ID{}
		}
		c.Grants = append(c.Grants, g)
	}
	return c
}

// readMatrix returns the table in section 4 of docs/permissions.md.
func readMatrix(t *testing.T) map[Permission]map[Role]string {
	t.Helper()
	document, err := os.ReadFile("../../docs/permissions.md")
	if err != nil {
		t.Fatal(err)
	}
	_, after, found := strings.Cut(string(document), "<!-- matrix:start -->")
	table, _, closed := strings.Cut(after, "<!-- matrix:end -->")
	if !found || !closed {
		t.Fatal("docs/permissions.md has no matrix markers")
	}
	matrix := map[Permission]map[Role]string{}
	for line := range strings.Lines(table) {
		cells := strings.Split(strings.TrimSpace(line), "|")
		if len(cells) < 2 || !strings.Contains(cells[1], "`") {
			continue // the heading, or not a row
		}
		if len(cells) != 10 {
			t.Fatalf("row with %d cells; want 10: %s", len(cells), line)
		}
		p := Permission(strings.Trim(cells[1], " `"))
		if matrix[p] != nil {
			t.Fatalf("%s is in the document twice", p)
		}
		matrix[p] = map[Role]string{}
		for i, r := range columnRoles {
			matrix[p][r] = strings.TrimSpace(cells[4+i])
		}
	}
	if len(matrix) == 0 {
		t.Fatal("docs/permissions.md has an empty matrix")
	}
	return matrix
}

func TestTheCodeMatchesTheDocument(t *testing.T) {
	matrix := readMatrix(t)
	if len(roles) != len(columnRoles) {
		t.Errorf("the code has %d roles; the document has %d", len(roles), len(columnRoles))
	}
	for p, row := range matrix {
		for r, want := range row {
			if got := documentScopes[roles[r][p]]; got != want {
				t.Errorf("%s as %s: the code says %q, the document %q", p, r, got, want)
			}
		}
	}
	for r, set := range roles {
		for p := range set {
			if matrix[p] == nil {
				t.Errorf("%s has %s, which is not in the document", r, p)
			}
		}
	}
}

// Every permission, as every role, on records inside and outside its scope. The
// expected answer comes from the document, not from the code.
func TestEveryPermissionAsEveryRole(t *testing.T) {
	records := []struct {
		name string
		r    Record
		// covers lists the document's scopes that include the record.
		covers []string
	}{
		{"the caller's own", Record{Department: engineering, Intern: me}, []string{"own", "all"}},
		{"the caller's own, which they created", Record{Department: engineering, Intern: me, CreatedByCaller: true}, []string{"own", "own, if created", "all"}},
		{"an intern they mentor", Record{Department: engineering, Intern: someone, NamesCaller: true}, []string{"named", "dept", "all"}},
		{"another intern in the department", Record{Department: engineering, Intern: someone}, []string{"dept", "all"}},
		{"the same, overdue", Record{Department: engineering, Intern: someone, Overdue: true}, []string{"dept", "dept, after 5 working days", "all"}},
		{"an intern in another department", Record{Department: sales, Intern: someone, Overdue: true}, []string{"all"}},
		{"the department itself", Record{Department: engineering}, []string{"dept", "all"}},
		{"another department", Record{Department: sales}, []string{"all"}},
		{"nothing in particular", Record{}, []string{"all"}},
	}
	checks := 0
	for p, row := range readMatrix(t) {
		if forAccounts[p] {
			continue // TestAccounts and TestGrants
		}
		for r, cell := range row {
			c := as(r)
			if r == Intern {
				c = as() // an intern has a membership and no grant
			}
			for _, tc := range records {
				want := slices.Contains(tc.covers, cell)
				// Rule 1: on their own records an administrator has intern rights only.
				if tc.r.Intern == me {
					want = slices.Contains(tc.covers, row[Intern])
				}
				if err := Check(c, p, tc.r); (err == nil) != want {
					t.Errorf("%s as %s on %s: err %v; want allowed = %v", p, r, tc.name, err, want)
				}
				checks++
			}
		}
	}
	if want := 36 * len(columnRoles) * len(records); checks != want {
		t.Errorf("%d checks ran; want %d", checks, want)
	}
}

func TestRefusalsDoNotRevealRecords(t *testing.T) {
	mine := Record{Department: engineering, Intern: me}
	mentee := Record{Department: engineering, Intern: someone, NamesCaller: true}
	stranger := Record{Department: engineering, Intern: someone}
	for _, tc := range []struct {
		name string
		c    Caller
		p    Permission
		r    Record
		want error
	}{
		{"an intern opens another intern's task", as(), TaskRead, stranger, ErrNotFound},
		{"an intern moves another intern's card", as(), TaskMove, stranger, ErrNotFound},
		{"a mentor opens a task of an intern who is not theirs", as(Mentor), TaskRead, stranger, ErrNotFound},
		{"a system administrator opens a task", as(SystemAdmin), TaskRead, stranger, ErrNotFound},
		{"an intern asks for the limits on their own task", as(), TaskReadLimits, mine, ErrForbidden},
		{"a department administrator asks for the limits on their own task", as(DepartmentAdmin), TaskReadLimits, mine, ErrForbidden},
		{"an intern sets the due date of a task a mentor gave them", as(), TaskSchedule, mine, ErrForbidden},
		{"an intern closes their own task", as(), TaskClose, mine, ErrForbidden},
		{"HR moves a card they can see", as(HRAdmin), TaskMove, stranger, ErrForbidden},
		{"an administrator settles too early", as(DepartmentAdmin), ConfirmationSettle, stranger, ErrForbidden},
		{"a mentor tries another mentor's private note", as(Mentor), NotebookReadShared, mentee, ErrNotFound},
		{"a mentor changes the reason list", as(Mentor), CodeSetPublish, Record{}, ErrForbidden},
	} {
		if err := Check(tc.c, tc.p, tc.r); !errors.Is(err, tc.want) {
			t.Errorf("%s: err %v; want %v", tc.name, err, tc.want)
		}
	}
}

// Rule 1: about yourself you are only an intern, whatever else you hold.
func TestNoRoleHelpsWithOnesOwnRecords(t *testing.T) {
	everything := as(Mentor, DepartmentAdmin, HRAdmin, SystemAdmin)
	r := Record{Department: engineering, Intern: me, NamesCaller: true, Overdue: true}
	for p := range readMatrix(t) {
		if forAccounts[p] {
			continue
		}
		want := roles[Intern][p] == own
		if err := Check(everything, p, r); (err == nil) != want {
			t.Errorf("%s: err %v; want allowed = %v", p, err, want)
		}
	}
}

func TestSeveralRolesAddUp(t *testing.T) {
	c := Caller{ID: me, Grants: []Grant{{Mentor, sales}, {HRAdmin, engineering}}}
	if err := Check(c, TaskMove, Record{Department: sales, Intern: someone, NamesCaller: true}); err != nil {
		t.Errorf("moving a mentee's card: %v", err)
	}
	if err := Check(c, TaskRead, Record{Department: engineering, Intern: someone}); err != nil {
		t.Errorf("reading as HR: %v", err)
	}
	// The mentor's right to move cards must not borrow the HR role's scope.
	if err := Check(c, TaskMove, Record{Department: engineering, Intern: someone}); !errors.Is(err, ErrForbidden) {
		t.Errorf("moving a card seen as HR: err %v; want ErrForbidden", err)
	}
}

// Section 3: after a membership ends the tasks are fixed, but what was pending
// can be settled and the review finished.
func TestAnEndedMembership(t *testing.T) {
	theirs := Record{Department: engineering, Intern: someone, NamesCaller: true, Ended: true, Overdue: true}
	mine := Record{Department: engineering, Intern: me, Ended: true}
	everything := as(Mentor, DepartmentAdmin, HRAdmin, SystemAdmin)
	for p := range readMatrix(t) {
		if strings.HasPrefix(string(p), "task.") && !strings.Contains(string(p), ".read") && p != TaskAnswerTiming {
			if err := Check(everything, p, theirs); !errors.Is(err, ErrForbidden) {
				t.Errorf("%s: err %v; want ErrForbidden", p, err)
			}
		}
	}
	for _, p := range []Permission{TaskRead, ProgressRead, ReviewRead, ReviewAssess, ConfirmationSettle, TaskReadLimits, TaskAnswerTiming} {
		if err := Check(as(Mentor), p, theirs); err != nil {
			t.Errorf("the last mentor, %s: %v", p, err)
		}
	}
	// The intern keeps every right to read (rule 4) and changes nothing.
	for p, s := range roles[Intern] {
		if s != own || forAccounts[p] {
			continue
		}
		reads := strings.Contains(string(p), ".read")
		if err := Check(as(), p, mine); (err == nil) != reads {
			t.Errorf("the intern, %s: err %v; want allowed = %v", p, err, reads)
		}
	}
}

// Rule 7: a role that runs the system cannot also open evidence.
func TestNoRoleRunsTheSystemAndReadsEvidence(t *testing.T) {
	system := []Permission{SettingsSystem, RoleGrantSystem, BackupRead}
	evidence := []Permission{TaskRead, ProgressRead, ReviewRead, NotebookReadShared, NotebookOverride, ExportData, PersonExport}
	for r, set := range roles {
		has := func(p Permission) bool { return set[p] != none }
		if slices.ContainsFunc(system, has) && slices.ContainsFunc(evidence, has) {
			t.Errorf("%s holds both system and evidence permissions", r)
		}
	}
}

func TestMissingFactsNeverMatch(t *testing.T) {
	// A department left empty on both sides must not count as the same one.
	noDepartment := Caller{ID: me, Grants: []Grant{{Role: HRAdmin}, {Role: DepartmentAdmin}}}
	if err := Check(noDepartment, TaskRead, Record{Intern: someone}); err == nil {
		t.Error("two empty departments matched")
	}
	if err := Check(Caller{}, TaskRead, Record{}); err == nil {
		t.Error("an empty caller read an empty record")
	}
	if err := Check(Caller{Grants: as(SystemAdmin).Grants}, SettingsSystem, Record{}); err == nil {
		t.Error("a caller with no identity changed a setting")
	}
	if err := CheckAccount(Caller{}, AccountRead, Account{}); err == nil {
		t.Error("an empty caller read an empty account")
	}
	if err := Check(as(HRAdmin), "task.unknown", Record{Department: engineering}); err == nil {
		t.Error("an unknown permission was allowed")
	}
	if err := Check(Caller{ID: me, Grants: []Grant{{Role: "unknown", Department: engineering}}}, TaskRead, Record{Department: engineering}); err == nil {
		t.Error("an unknown role was allowed")
	}
	// Check must not decide about accounts: it does not know rule 8.
	for p := range forAccounts {
		if err := Check(as(DepartmentAdmin, HRAdmin, SystemAdmin), p, Record{Department: engineering}); err == nil {
			t.Errorf("Check allowed %s", p)
		}
	}
}

func TestAccounts(t *testing.T) {
	holding := func(held ...Role) Account { return Account{ID: someone, Grants: as(held...).Grants} }
	intern := Account{ID: someone, InternIn: []ID{engineering}}
	mentee := Account{ID: someone, InternIn: []ID{engineering}, NamesCaller: true}
	elsewhere := Account{ID: someone, InternIn: []ID{sales}}
	gives := []Permission{AccountInvite, AccountReset, AccountReactivate}
	for _, tc := range []struct {
		name  string
		c     Caller
		perms []Permission
		a     Account
		want  error
	}{
		{"anyone reads their own account", as(), []Permission{AccountRead}, Account{ID: me}, nil},
		{"an intern reads another account", as(), []Permission{AccountRead}, intern, ErrNotFound},
		{"a mentor reads their intern's account", as(Mentor), []Permission{AccountRead}, mentee, nil},
		{"a mentor reads another intern's account", as(Mentor), []Permission{AccountRead}, intern, ErrNotFound},
		{"a mentor resets their intern's password", as(Mentor), []Permission{AccountReset, AccountDeactivate}, mentee, ErrForbidden},
		{"a department administrator looks after an intern", as(DepartmentAdmin), append(gives, AccountDeactivate), intern, nil},
		{"a department administrator looks after a mentor", as(DepartmentAdmin), gives, holding(Mentor), nil},
		{"HR looks after a department administrator", as(HRAdmin), gives, holding(DepartmentAdmin), nil},
		{"HR touches an account in another department", as(HRAdmin), []Permission{AccountRead, AccountReset}, elsewhere, ErrNotFound},
		{"HR invites into another department", as(HRAdmin), []Permission{AccountInvite}, elsewhere, ErrForbidden},
		{"a system administrator looks after another", as(SystemAdmin), gives, holding(SystemAdmin), nil},
		{"a system administrator deactivates anyone", as(SystemAdmin), []Permission{AccountDeactivate}, holding(HRAdmin), nil},
		{"HR deactivates anyone in the department", as(HRAdmin), []Permission{AccountDeactivate}, holding(HRAdmin, SystemAdmin), nil},
		// PM-8: a department administrator deactivates interns and mentors only.
		{"a department administrator deactivates a mentor", as(DepartmentAdmin), []Permission{AccountDeactivate}, holding(Mentor), nil},
		{"a department administrator deactivates HR", as(DepartmentAdmin), []Permission{AccountDeactivate}, holding(HRAdmin), ErrForbidden},
		{"a department administrator deactivates another", as(DepartmentAdmin), []Permission{AccountDeactivate}, holding(DepartmentAdmin), ErrForbidden},
		{"a department administrator deactivates a mentor who runs the system", as(DepartmentAdmin), []Permission{AccountDeactivate}, holding(Mentor, SystemAdmin), ErrForbidden},
		{"HR elsewhere deactivates HR here", Caller{ID: me, Grants: []Grant{{HRAdmin, sales}, {DepartmentAdmin, engineering}}}, []Permission{AccountDeactivate}, holding(HRAdmin), ErrForbidden},
		// Rule 8: no way to another role's rights through its account.
		{"a system administrator takes over HR", as(SystemAdmin), gives, holding(HRAdmin), ErrForbidden},
		{"a system administrator takes over an intern", as(SystemAdmin), gives, intern, ErrForbidden},
		{"a department administrator takes over HR", as(DepartmentAdmin), gives, holding(HRAdmin), ErrForbidden},
		{"HR takes over someone who also runs the system", as(HRAdmin), gives, holding(HRAdmin, SystemAdmin), ErrForbidden},
		{"an administrator resets their own password", as(DepartmentAdmin, HRAdmin, SystemAdmin), []Permission{AccountReset}, Account{ID: me, Grants: as(DepartmentAdmin, HRAdmin, SystemAdmin).Grants}, ErrForbidden},
		{"HR takes over an intern who is also elsewhere", as(HRAdmin), gives, Account{ID: someone, InternIn: []ID{engineering, sales}}, ErrForbidden},
		{"a permission that is not about accounts", as(HRAdmin), []Permission{TaskRead, RoleGrantMentor}, intern, ErrForbidden},
	} {
		for _, p := range tc.perms {
			if err := CheckAccount(tc.c, p, tc.a); !errors.Is(err, tc.want) {
				t.Errorf("%s (%s): err %v; want %v", tc.name, p, err, tc.want)
			}
		}
	}
}

func TestGrants(t *testing.T) {
	may := map[Role][]Role{
		DepartmentAdmin: {Mentor},
		HRAdmin:         {Mentor, DepartmentAdmin, HRAdmin},
		SystemAdmin:     {SystemAdmin},
	}
	for _, caller := range columnRoles {
		for _, given := range columnRoles {
			want := slices.Contains(may[caller], given)
			g := as(given).Grants[0]
			if err := CheckGrant(as(caller), someone, g); (err == nil) != want {
				t.Errorf("%s grants %s: err %v; want allowed = %v", caller, given, err, want)
			}
		}
	}
	// Rule 9, and the limits of a department.
	everything := as(Mentor, DepartmentAdmin, HRAdmin, SystemAdmin)
	for name, tc := range map[string]struct {
		person ID
		g      Grant
	}{
		"their own role":                    {me, Grant{HRAdmin, engineering}},
		"a role in another department":      {someone, Grant{HRAdmin, sales}},
		"a department role without one":     {someone, Grant{Role: HRAdmin}},
		"a system role inside a department": {someone, Grant{SystemAdmin, engineering}},
		"an unknown role":                   {someone, Grant{"owner", engineering}},
	} {
		if err := CheckGrant(everything, tc.person, tc.g); !errors.Is(err, ErrForbidden) {
			t.Errorf("granting %s: err %v; want ErrForbidden", name, err)
		}
	}
}

func ExampleCheck() {
	mentor := Caller{ID: ID{1}, Grants: []Grant{{Mentor, ID{10}}}}
	theirs := Record{Department: ID{10}, Intern: ID{2}, NamesCaller: true}
	other := Record{Department: ID{10}, Intern: ID{3}}
	fmt.Println(Check(mentor, TaskMove, theirs))
	fmt.Println(Check(mentor, CodeSetPublish, Record{}))
	fmt.Println(Check(mentor, TaskMove, other))
	// Output:
	// <nil>
	// not allowed
	// not found
}
