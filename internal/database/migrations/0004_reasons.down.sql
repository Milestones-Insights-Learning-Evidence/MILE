-- Development only.
DROP VIEW IF EXISTS reason_code_set_current;
DROP TABLE IF EXISTS reason_codes, reason_code_sets;
DROP FUNCTION IF EXISTS check_reason_code_set(), check_code_parent();
