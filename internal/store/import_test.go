package store

import (
	"errors"
	"io"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/iotest"
)

func TestImportCSV(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sheets.db")
	if err := Initialize(path); err != nil {
		t.Fatal(err)
	}
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	null := "NULL"
	tests := []struct {
		tag     string
		input   string
		opts    CSVOptions
		columns []string
		rows    [][]any
		dropped int
	}{
		{"default", "01,\"a,b\"\n2\n3,x,extra\n", CSVOptions{Delimiter: ',', PreRead: 1},
			[]string{"c1", "c2"}, [][]any{{"01", "a,b"}, {"2", nil}, {"3", "x"}}, 1},
		{"header", "skip\nname,\nfirst,NULL,third\nsecond,,last\n", CSVOptions{Delimiter: ',', Header: true, PreRead: 2, Skip: 1, Null: &null},
			[]string{"name", "c2", "c3"}, [][]any{{"first", nil, "third"}, {"second", "", "last"}}, 0},
		{"header-only", "a,b\n", CSVOptions{Delimiter: ',', Header: true, PreRead: 1},
			[]string{"a", "b"}, nil, 0},
		{"tab", "a\tb\n", CSVOptions{Delimiter: '\t', PreRead: 1},
			[]string{"c1", "c2"}, [][]any{{"a", "b"}}, 0},
		{"quoted header", "\"a\"\"b\",other\n\"line 1\nline 2\",value\n", CSVOptions{Delimiter: ',', Header: true, PreRead: 1},
			[]string{`a"b`, "other"}, [][]any{{"line 1\nline 2", "value"}}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.tag, func(t *testing.T) {
			result, err := db.ImportCSV(strings.NewReader(tt.input), []string{" " + tt.tag + " ", tt.tag}, tt.opts)
			if err != nil {
				t.Fatal(err)
			}
			if !uuidV7Pattern.MatchString(result.Name) || result.TruncatedRows != tt.dropped {
				t.Fatalf("unexpected result: %+v", result)
			}
			sheets, err := db.Sheets([]string{tt.tag})
			if err != nil {
				t.Fatal(err)
			}
			if len(sheets) != 1 || sheets[0].Name != result.Name || !reflect.DeepEqual(sheets[0].Columns, tt.columns) || !reflect.DeepEqual(sheets[0].Rows, tt.rows) {
				t.Fatalf("unexpected sheets: %#v", sheets)
			}
		})
	}
}

func TestImportCSVFailureRollsBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sheets.db")
	if err := Initialize(path); err != nil {
		t.Fatal(err)
	}
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	opts := CSVOptions{Delimiter: ',', PreRead: 1}
	for _, input := range []io.Reader{
		strings.NewReader(""),
		io.MultiReader(strings.NewReader("a,b\nc,d\n"), iotest.ErrReader(errors.New("read failed"))),
	} {
		if _, err := db.ImportCSV(input, []string{"bad"}, opts); err == nil {
			t.Fatal("expected import failure")
		}
	}
	if _, err := db.ImportCSV(strings.NewReader("a\n"), nil, opts); err == nil {
		t.Fatal("expected missing-tag error")
	}
	if _, err := db.ImportCSV(strings.NewReader("same,same\n1,2\n"), []string{"bad"}, CSVOptions{Delimiter: ',', PreRead: 1, Header: true}); err == nil {
		t.Fatal("expected duplicate-column error")
	}
	var count int
	if err := db.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name != 'sheet_tags'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("failed imports left %d tables", count)
	}
	if _, err := db.Sheets([]string{"bad"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("failed import left tags or unexpected error: %v", err)
	}
}
