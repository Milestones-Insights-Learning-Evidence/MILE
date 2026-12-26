package database

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// Section 13 of docs/data-handling.md promises customers that its table matches
// the database. This compares the facts: the table names, who each row is about,
// the author links, the retention class and the erasure step. The notes are prose.
func TestDataInventoryDocument(t *testing.T) {
	t.Parallel()
	tdb := migratedTestDB(t)
	ctx := testContext(t)

	document, err := os.ReadFile("../../docs/data-handling.md")
	if err != nil {
		t.Fatal(err)
	}
	_, after, found := strings.Cut(string(document), "<!-- inventory:start -->")
	table, _, closed := strings.Cut(after, "<!-- inventory:end -->")
	if !found || !closed {
		t.Fatal("docs/data-handling.md has no inventory markers")
	}
	documented := map[string]string{}
	for _, line := range strings.Split(table, "\n") {
		cells := strings.Split(line, "|")
		if len(cells) != 8 || !strings.Contains(cells[1], "`") {
			continue // the heading, or not a row
		}
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		about := "a person"
		if cells[2] == "Nobody" {
			about = "nobody"
		} else if strings.Contains(cells[2], "through its parent record") {
			about = "a person, through the parent"
		}
		documented[strings.Trim(cells[1], "`")] = fmt.Sprintf("about %s; authors %s; %s; step %s",
			about, strings.ReplaceAll(cells[3], "`", ""), cells[4], cells[5])
	}

	rows, err := connect(t, ctx, tdb.migrator).Query(ctx, `
		SELECT table_name, format('about %s; authors %s; %s; step %s',
		         CASE WHEN subject_column IS NOT NULL THEN 'a person'
		              WHEN retention_class = 'working_evidence' THEN 'a person, through the parent'
		              ELSE 'nobody' END,
		         coalesce(nullif(array_to_string(author_columns, ', '), ''), '-'),
		         CASE retention_class::text WHEN 'permanent' THEN 'Kept'
		              ELSE upper(left(retention_class::text, 1)) || replace(substr(retention_class::text, 2), '_', ' ') END,
		         coalesce(erasure_step::text, '-'))
		FROM data_inventory ORDER BY table_name`)
	if err != nil {
		t.Fatal(err)
	}
	var name, want string
	if _, err := pgx.ForEachRow(rows, []any{&name, &want}, func() error {
		if got, ok := documented[name]; !ok {
			t.Errorf("%s is missing from docs/data-handling.md", name)
		} else if got != want {
			t.Errorf("%s: the document says %q; the database says %q", name, got, want)
		}
		delete(documented, name)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for name := range documented {
		t.Errorf("docs/data-handling.md lists %s, which the database does not have", name)
	}
}
