-- Development only.
DELETE FROM audit_actions WHERE action IN ('account.join', 'cohort.change');
