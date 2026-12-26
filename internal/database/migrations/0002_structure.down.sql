-- Development only.
DROP FUNCTION IF EXISTS membership_user(uuid);
DROP VIEW IF EXISTS membership_mentors_current;
DROP TABLE IF EXISTS membership_mentor_events, memberships, cohort_checkpoints, cohorts, users, departments, organisations, installation;
DROP FUNCTION IF EXISTS check_mentor_event(), check_cohort_dates(), check_membership();
