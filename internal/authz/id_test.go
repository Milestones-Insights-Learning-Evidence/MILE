package authz

import (
	"slices"
	"testing"
)

func TestIDText(t *testing.T) {
	const text = "ab010000-0000-4000-8000-0000000000ff"
	id, ok := ParseID(text)
	if !ok || id != (ID{0xab, 1, 6: 0x40, 8: 0x80, 15: 0xff}) || FormatID(id) != text {
		t.Errorf("%s was read as %x, %v", text, id, ok)
	}
	if upper, ok := ParseID("AB010000-0000-4000-8000-0000000000FF"); !ok || upper != id {
		t.Error("capitals are refused")
	}
	if FormatID(ID{}) != "" {
		t.Error("the zero ID has a text")
	}
	for _, bad := range []string{"", "ab01", text + "00", "ab0100000000400080000000000000ff", "ab01-0000-0000-4000-8000-0000000000ff",
		"00000000-0000-0000-0000-000000000000", "gb010000-0000-4000-8000-0000000000ff", "{ab010000-0000-4000-8000-0000000000ff}"} {
		if id, ok := ParseID(bad); ok || id != (ID{}) {
			t.Errorf("%q was read as %x", bad, id)
		}
	}
}

func TestScope(t *testing.T) {
	for _, tc := range []struct {
		name        string
		c           Caller
		p           Permission
		everywhere  bool
		departments []ID
	}{
		{"nobody", Caller{}, CohortManage, false, nil},
		{"a mentor", as(Mentor), CohortManage, false, nil},
		{"a mentor of named interns", as(Mentor), TaskRead, false, nil},
		{"an administrator", as(DepartmentAdmin), CohortManage, false, []ID{engineering}},
		{"of two departments", Caller{ID: me, Grants: []Grant{{DepartmentAdmin, engineering}, {HRAdmin, sales}}}, CohortManage, false, []ID{engineering, sales}},
		{"a system administrator, cohorts", as(SystemAdmin), CohortManage, false, nil},
		{"a system administrator, accounts", as(SystemAdmin), AccountRead, true, nil},
	} {
		if everywhere, departments := Scope(tc.c, tc.p); everywhere != tc.everywhere || !slices.Equal(departments, tc.departments) {
			t.Errorf("%s: %v %v; want %v %v", tc.name, everywhere, departments, tc.everywhere, tc.departments)
		}
	}
}
