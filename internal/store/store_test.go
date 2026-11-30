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
