-- Development only.
DROP TABLE IF EXISTS board_version_events, boards, workflow_column_maps, workflow_columns, workflow_versions, workflow_definitions;
DROP FUNCTION IF EXISTS check_board_consistent(), fill_board_version_event(), check_board(), check_column_map(),
  check_workflow_version(), check_column_parent();
