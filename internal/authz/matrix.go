// Package authz decides who may do what. It is the code form of
// docs/permissions.md: section 4 is the table below, and section 5 holds the
// rules that no role can change. It has no database or HTTP code in it.
//
// Callers ask about a permission, never a role name, so that custom roles can
// be added without changing a single check (O70).
package authz

// Permission is one thing a person may be allowed to do.
type Permission string

const (
	AccountRead       Permission = "account.read"
	AccountInvite     Permission = "account.invite"
	AccountReset      Permission = "account.reset"
	AccountDeactivate Permission = "account.deactivate"
	AccountReactivate Permission = "account.reactivate"

	RoleGrantMentor   Permission = "role.grant_mentor"
	RoleGrantEvidence Permission = "role.grant_evidence"
	RoleGrantSystem   Permission = "role.grant_system"

	CohortManage     Permission = "cohort.manage"
	MembershipManage Permission = "membership.manage"
	SettingsSystem   Permission = "settings.system"
	SettingsPeople   Permission = "settings.people"
	AuditRead        Permission = "audit.read"

	TaskRead      Permission = "task.read"
	TaskCreate    Permission = "task.create"
	TaskEdit      Permission = "task.edit"
	TaskEditTerms Permission = "task.edit_terms"
	TaskSchedule  Permission = "task.schedule"
	TaskReassign  Permission = "task.reassign"
	TaskMove      Permission = "task.move"
	TaskComment   Permission = "task.comment"
	TaskBlock     Permission = "task.block"
	TaskMarkScope Permission = "task.mark_scope"
	TaskClose     Permission = "task.close"
	TaskImport    Permission = "task.import"

	// Time limits are hidden from the task's own intern (ADR-09).
	TaskSetLimits    Permission = "task.set_limits"
	TaskReadLimits   Permission = "task.read_limits"
	TaskAnswerTiming Permission = "task.answer_timing"

	ConfirmationSettle Permission = "confirmation.settle"
	ProgressRead       Permission = "progress.read"
	WorkflowPublish    Permission = "workflow.publish"
	CodeSetPublish     Permission = "code_set.publish"

	ReviewRead         Permission = "review.read"
	ReviewAssess       Permission = "review.assess"
	ReviewSelfAppraise Permission = "review.self_appraise"
	RubricManage       Permission = "rubric.manage"
	NotebookWrite      Permission = "notebook.write"
	NotebookReadShared Permission = "notebook.read_shared"
	NotebookOverride   Permission = "notebook.override"

	ExportData      Permission = "export.data"
	PersonExport    Permission = "person.export"
	PersonErase     Permission = "person.erase"
	LegalHoldManage Permission = "legal_hold.manage"
	BackupRead      Permission = "backup.read"
)

// Role is a named set of permissions.
type Role string

const (
	// Intern comes from a cohort membership and is never granted.
	Intern          Role = "intern"
	Mentor          Role = "mentor"
	DepartmentAdmin Role = "department_admin"
	HRAdmin         Role = "hr_admin"
	SystemAdmin     Role = "system_admin"
)

// scope says whose records a permission covers. The zero value covers none, so
// anything missing from the table is refused.
type scope int

const (
	none           scope = iota
	own                  // records about the caller
	ownCreated           // the same, but only a task the caller created
	named                // interns whose membership names the caller as a mentor
	department           // the department of the caller's role
	departmentLate       // the same, once the mentors' time to settle has passed
	installation         // everything
)

// roles is the matrix in section 4 of docs/permissions.md. A test compares the
// two in both directions: change the document first, then this.
var roles = map[Role]map[Permission]scope{
	Intern: {
		AccountRead:        own,
		TaskRead:           own,
		TaskCreate:         own,
		TaskEdit:           own,
		TaskSchedule:       ownCreated,
		TaskAnswerTiming:   own,
		TaskMove:           own,
		TaskComment:        own,
		TaskBlock:          own,
		ProgressRead:       own,
		ReviewRead:         own,
		ReviewSelfAppraise: own,
		NotebookReadShared: own,
	},
	Mentor: {
		AccountRead:        named,
		TaskRead:           named,
		TaskCreate:         named,
		TaskEdit:           named,
		TaskEditTerms:      named,
		TaskSchedule:       named,
		TaskSetLimits:      named,
		TaskReadLimits:     named,
		TaskAnswerTiming:   named,
		TaskReassign:       named,
		TaskMove:           named,
		TaskComment:        named,
		TaskBlock:          named,
		TaskMarkScope:      named,
		TaskClose:          named,
		ConfirmationSettle: named,
		ProgressRead:       named,
		ReviewRead:         named,
		ReviewAssess:       named,
		NotebookWrite:      named,
	},
	DepartmentAdmin: {
		AccountRead:        department,
		AccountInvite:      department,
		AccountReset:       department,
		AccountDeactivate:  department,
		AccountReactivate:  department,
		RoleGrantMentor:    department,
		CohortManage:       department,
		MembershipManage:   department,
		TaskRead:           department,
		TaskCreate:         department,
		TaskEdit:           department,
		TaskEditTerms:      department,
		TaskSchedule:       department,
		TaskSetLimits:      department,
		TaskReadLimits:     department,
		TaskAnswerTiming:   department,
		TaskReassign:       department,
		TaskMove:           department,
		TaskComment:        department,
		TaskBlock:          department,
		TaskMarkScope:      department,
		TaskClose:          department,
		TaskImport:         department,
		ConfirmationSettle: departmentLate,
		ProgressRead:       department,
		WorkflowPublish:    department,
		ReviewRead:         department,
		ExportData:         department,
	},
	HRAdmin: {
		AccountRead:        department,
		AccountInvite:      department,
		AccountReset:       department,
		AccountDeactivate:  department,
		AccountReactivate:  department,
		RoleGrantMentor:    department,
		RoleGrantEvidence:  department,
		CohortManage:       department,
		MembershipManage:   department,
		SettingsPeople:     installation,
		AuditRead:          installation,
		TaskRead:           department,
		TaskReadLimits:     department,
		ProgressRead:       department,
		CodeSetPublish:     installation,
		ReviewRead:         department,
		RubricManage:       department,
		NotebookReadShared: department,
		NotebookOverride:   department,
		ExportData:         department,
		PersonExport:       department,
		PersonErase:        department,
		LegalHoldManage:    department,
	},
	SystemAdmin: {
		AccountRead:       installation,
		AccountInvite:     installation,
		AccountReset:      installation,
		AccountDeactivate: installation,
		AccountReactivate: installation,
		RoleGrantSystem:   installation,
		SettingsSystem:    installation,
		AuditRead:         installation,
		BackupRead:        installation,
	},
}
