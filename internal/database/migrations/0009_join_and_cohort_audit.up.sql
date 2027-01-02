-- 0009 The audited events of using an invitation and of managing cohorts (plan Phase 3).
INSERT INTO audit_actions (action, phase, description) VALUES
  ('account.join',   3, 'A person used their invitation and chose a password'),
  ('cohort.change',  3, 'A cohort created or changed');
