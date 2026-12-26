package database

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func TestReadMigrationsAcceptsAContinuousSet(t *testing.T) {
	files := fstest.MapFS{
		"0001_first.up.sql":  {Data: []byte("CREATE TABLE a ();")},
		"0002_second.up.sql": {Data: []byte("CREATE TABLE b ();")},
	}
	list, err := readMigrations(files)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("got %d migrations; want 2", len(list))
	}
	for i, want := range []struct{ name, sql string }{{"first", "CREATE TABLE a ();"}, {"second", "CREATE TABLE b ();"}} {
		m := list[i]
		if m.Version != i+1 || m.Name != want.name || m.SQL != want.sql || m.Checksum != sha256.Sum256([]byte(want.sql)) {
			t.Errorf("migration %d = %+v; want version %d, name %q and the checksum of its file", i, m, i+1, want.name)
		}
	}
}

func TestReadMigrationsRefusesABrokenSet(t *testing.T) {
	sql := &fstest.MapFile{Data: []byte("SELECT 1;")}
	for _, tc := range []struct {
		name  string
		files fstest.MapFS
		want  []string
	}{
		{"gap", fstest.MapFS{"0001_a.up.sql": sql, "0003_c.up.sql": sql}, []string{`"0003_c.up.sql"`, "without a gap"}},
		{"not starting at 1", fstest.MapFS{"0002_b.up.sql": sql}, []string{`"0002_b.up.sql"`, "without a gap"}},
		{"upper-case name", fstest.MapFS{"0001_First.up.sql": sql}, []string{`"0001_First.up.sql"`, "NNNN_name.up.sql"}},
		{"short version", fstest.MapFS{"1_a.up.sql": sql}, []string{`"1_a.up.sql"`, "NNNN_name.up.sql"}},
		{"down file", fstest.MapFS{"0001_a.up.sql": sql, "0001_a.down.sql": sql}, []string{`"0001_a.down.sql"`, "NNNN_name.up.sql"}},
		{"empty", fstest.MapFS{}, []string{"no migrations are embedded"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := readMigrations(tc.files)
			if err == nil {
				t.Fatal("readMigrations accepted a broken set")
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not contain %q", err, want)
				}
			}
		})
	}
}

// The embedded list is what every release applies: it must match the files in
// migrations/, and each up file needs a down file for development rollback.
func TestEmbeddedMigrationsMatchTheFiles(t *testing.T) {
	list, err := Migrations()
	if err != nil {
		t.Fatal(err)
	}
	ups, err := filepath.Glob("migrations/*.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 7 || len(ups) != len(list) {
		t.Fatalf("embedded %d migrations and found %d up files; want 7 of each", len(list), len(ups))
	}
	for i, m := range list {
		file := filepath.Base(ups[i])
		if m.Version != i+1 || file != migrationFileName(m)+".up.sql" {
			t.Errorf("migration %d is %s; the file is %s", i, migrationFileName(m), file)
		}
		data, err := os.ReadFile(ups[i])
		if err != nil {
			t.Fatal(err)
		}
		if m.Checksum != sha256.Sum256(data) || m.SQL != string(data) {
			t.Errorf("%s: the embedded contents or checksum differ from the file", file)
		}
		if _, err := os.Stat(filepath.Join("migrations", migrationFileName(m)+".down.sql")); err != nil {
			t.Errorf("%s has no down file: %v", file, err)
		}
	}
}

func TestCompareHistory(t *testing.T) {
	embedded := []Migration{
		{Version: 1, Name: "first", Checksum: sha256.Sum256([]byte("1"))},
		{Version: 2, Name: "second", Checksum: sha256.Sum256([]byte("2"))},
		{Version: 3, Name: "third", Checksum: sha256.Sum256([]byte("3"))},
	}
	applied := func(n int) []appliedMigration {
		var list []appliedMigration
		for _, m := range embedded[:n] {
			list = append(list, appliedMigration{version: m.Version, name: m.Name, checksum: m.Checksum[:]})
		}
		return list
	}
	for n := 0; n <= len(embedded); n++ {
		if err := compareHistory(embedded, applied(n)); err != nil {
			t.Errorf("a history of the first %d migrations was refused: %v", n, err)
		}
	}

	other := sha256.Sum256([]byte("changed"))
	for _, tc := range []struct {
		name    string
		history []appliedMigration
		want    []string
	}{
		{
			name:    "database newer than the build",
			history: append(applied(3), appliedMigration{version: 4, name: "future", checksum: other[:]}),
			want:    []string{"0004_future", "does not know", "knows up to 0003", "run the MILE version that applied it"},
		},
		{
			name:    "changed checksum",
			history: []appliedMigration{applied(1)[0], {version: 2, name: "second", checksum: other[:]}},
			want:    []string{"0002_second was changed after it was applied", "restore the original file", "needs a new migration"},
		},
		{
			name:    "changed name",
			history: []appliedMigration{{version: 1, name: "renamed", checksum: embedded[0].Checksum[:]}},
			want:    []string{"0001_first was changed after it was applied", "restore the original file"},
		},
		{
			name:    "gap",
			history: []appliedMigration{applied(1)[0], {version: 3, name: "third", checksum: embedded[2].Checksum[:]}},
			want:    []string{"not continuous at version 3", "versions 1 to 2"},
		},
		{
			name:    "not starting at 1",
			history: []appliedMigration{{version: 2, name: "second", checksum: embedded[1].Checksum[:]}},
			want:    []string{"not continuous at version 2"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := compareHistory(embedded, tc.history)
			if err == nil {
				t.Fatal("compareHistory accepted the history")
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not contain %q", err, want)
				}
			}
		})
	}
}

func migrationFileName(m Migration) string { return fmt.Sprintf("%04d_%s", m.Version, m.Name) }
