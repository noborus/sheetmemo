package store

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestSheetsByTags(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sheets.db")
	if err := Initialize(path); err != nil {
		t.Fatal(err)
	}
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	const first = "0192f0a0-7c00-7000-8000-000000000001"
	const second = "0192f0a0-7c00-7000-8000-000000000002"
	const third = "0192f0a0-7c00-7000-8000-000000000003"
	for _, sheet := range []struct {
		name string
		sql  string
		tags []string
	}{
		{first, `CREATE TABLE "` + first + `" (name TEXT, count INTEGER);
			INSERT INTO "` + first + `" VALUES ('alpha', 3), ('beta', 4);`, []string{"work", "urgent"}},
		{second, `CREATE TABLE "` + second + `" (value TEXT);
			INSERT INTO "` + second + `" VALUES ('second sheet');`, []string{"work", "urgent"}},
		{third, `CREATE TABLE "` + third + `" (value TEXT);
			INSERT INTO "` + third + `" VALUES ('third sheet');`, []string{"work"}},
	} {
		if _, err := db.db.Exec(sheet.sql); err != nil {
			t.Fatal(err)
		}
		for _, tag := range sheet.tags {
			if _, err := db.db.Exec(
				`INSERT INTO sheet_tags(sheet_name, tag) VALUES (?, ?)`,
				sheet.name,
				tag,
			); err != nil {
				t.Fatal(err)
			}
		}
	}

	sheets, err := db.Sheets([]string{"work", "urgent"})
	if err != nil {
		t.Fatal(err)
	}
	if len(sheets) != 2 || sheets[0].Name != first || sheets[1].Name != second {
		t.Fatalf("Sheets(work, urgent) = %+v", sheets)
	}
	if len(sheets[0].Columns) != 2 || sheets[0].Columns[0] != "name" || sheets[0].Columns[1] != "count" {
		t.Fatalf("first sheet columns = %v", sheets[0].Columns)
	}
	if len(sheets[0].Rows) != 2 || sheets[0].Rows[0][0] != "alpha" || sheets[0].Rows[0][1] != int64(3) {
		t.Fatalf("first sheet rows = %#v", sheets[0].Rows)
	}

	sheets, err = db.Sheets([]string{"work", "work"})
	if err != nil {
		t.Fatal(err)
	}
	if len(sheets) != 3 {
		t.Fatalf("Sheets(work, work) returned %d sheets, want 3", len(sheets))
	}
}

func TestTagsAndTables(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sheets.db")
	if err := Initialize(path); err != nil {
		t.Fatal(err)
	}
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	const first = "0192f0a0-7c00-7000-8000-000000000001"
	const second = "0192f0a0-7c00-7000-8000-000000000002"
	if _, err := db.db.Exec(`
		CREATE TABLE "` + second + `" (value TEXT);
		CREATE TABLE "` + first + `" (value TEXT);
		INSERT INTO sheet_tags(sheet_name, tag) VALUES
			('` + second + `', 'work'),
			('` + first + `', 'urgent'),
			('` + first + `', 'work');
	`); err != nil {
		t.Fatal(err)
	}

	tags, err := db.Tags()
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"urgent", "work"}; !equalStrings(tags, want) {
		t.Fatalf("Tags() = %v, want %v", tags, want)
	}
	tables, err := db.Tables()
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{first, second}; !equalStrings(tables, want) {
		t.Fatalf("Tables() = %v, want %v", tables, want)
	}
}

func TestDrop(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sheets.db")
	if err := Initialize(path); err != nil {
		t.Fatal(err)
	}
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	const first = "0192f0a0-7c00-7000-8000-000000000001"
	const second = "0192f0a0-7c00-7000-8000-000000000002"
	const missingTable = "0192f0a0-7c00-7000-8000-000000000003"
	const unregistered = "0192f0a0-7c00-7000-8000-000000000004"
	_, err = db.db.Exec(`
			CREATE TABLE "` + first + `" (value TEXT);
			CREATE TABLE "` + second + `" (value TEXT);
			CREATE TABLE "` + unregistered + `" (value TEXT);
			INSERT INTO "` + second + `" VALUES ('kept');
			INSERT INTO sheet_tags VALUES
				('` + first + `', 'work'), ('` + first + `', 'urgent'),
				('` + second + `', 'work'), ('` + missingTable + `', 'orphan');
		`)
	if err != nil {
		t.Fatal(err)
	}

	if err := db.Drop(first); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, first).Scan(&count); err != nil || count != 0 {
		t.Fatalf("dropped table count = %d, error = %v", count, err)
	}
	if err := db.db.QueryRow(`SELECT COUNT(*) FROM sheet_tags WHERE sheet_name = ?`, first).Scan(&count); err != nil || count != 0 {
		t.Fatalf("dropped tag count = %d, error = %v", count, err)
	}
	sheets, err := db.Sheets([]string{"work"})
	if err != nil || len(sheets) != 1 || sheets[0].Name != second || len(sheets[0].Rows) != 1 || sheets[0].Rows[0][0] != "kept" {
		t.Fatalf("remaining sheets = %#v, error = %v", sheets, err)
	}
	for _, name := range []string{first, unregistered} {
		if err := db.Drop(name); !errors.Is(err, ErrNotFound) {
			t.Errorf("Drop(%q) error = %v, want ErrNotFound", name, err)
		}
	}
	if err := db.Drop(`sheet_tags"; DROP TABLE sheet_tags;--`); err == nil {
		t.Fatal("invalid UUID accepted")
	}
	if err := db.Drop(missingTable); err == nil {
		t.Fatal("drop with missing table succeeded")
	}
	if err := db.db.QueryRow(`SELECT COUNT(*) FROM sheet_tags WHERE sheet_name = ?`, missingTable).Scan(&count); err != nil || count != 1 {
		t.Fatalf("orphaned tag count = %d, error = %v; want rollback", count, err)
	}
	if err := db.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, unregistered).Scan(&count); err != nil || count != 1 {
		t.Fatalf("unregistered table count = %d, error = %v", count, err)
	}
}

func TestSheetsErrors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sheets.db")
	if err := Initialize(path); err != nil {
		t.Fatal(err)
	}
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if _, err := db.Sheets(nil); err == nil {
		t.Fatal("Sheets(nil) succeeded, want missing-tag error")
	}
	if _, err := db.Sheets([]string{" "}); err == nil {
		t.Fatal("Sheets(blank tag) succeeded, want validation error")
	}
	if _, err := db.Sheets([]string{"missing"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Sheets(unmatched tag) error = %v, want ErrNotFound", err)
	}
	if _, err := db.db.Exec(`INSERT INTO sheet_tags(sheet_name, tag) VALUES ('not-a-uuid', 'bad')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Sheets([]string{"bad"}); err == nil {
		t.Fatal("Sheets(invalid sheet name) succeeded, want validation error")
	}
}

func equalStrings(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}
