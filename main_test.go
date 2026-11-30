package main

import (
	"bytes"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/noborus/stackmemo/internal/store"
	_ "modernc.org/sqlite"
)

func TestParseArgs(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want options
	}{
		{
			name: "default command with tags",
			args: []string{"-t", "work", "--tag=urgent"},
			want: options{tags: []string{"work", "urgent"}},
		},
		{
			name: "init with database",
			args: []string{"init", "--db", "./sheets.db"},
			want: options{command: "init", dbPath: "./sheets.db"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := parseArgs(test.args)
			if err != nil {
				t.Fatal(err)
			}
			if got.command != test.want.command ||
				got.dbPath != test.want.dbPath ||
				!equalStrings(got.tags, test.want.tags) ||
				!equalStrings(got.args, test.want.args) {
				t.Fatalf("parseArgs() = %+v, want %+v", got, test.want)
			}
		})
	}
}

func TestRunImportCSV(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "data.csv")
	dbPath := filepath.Join(dir, "db")
	if err := os.WriteFile(path, []byte("name,value\nalpha,01\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if err := run([]string{"--db", dbPath, "init"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	if err := run([]string{"--db", dbPath, "import", "-ih", "-t", "work", path}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(stdout.String(), "Imported ") {
		t.Fatalf("import output = %q", stdout.String())
	}
	stdout.Reset()
	if err := run([]string{"--db", dbPath, "-t", "work"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "| name | value |") || !strings.Contains(stdout.String(), "| alpha | 01 |") {
		t.Fatalf("unexpected sheet output: %q", stdout.String())
	}

	stdout.Reset()
	if err := runWithInput([]string{"--db", dbPath, "import", "-t", "stdin", "-"}, strings.NewReader("a\nb,c\n"), &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stderr.String(), "1 rows had extra columns truncated") {
		t.Fatalf("missing truncation warning: %q", stderr.String())
	}
}

func TestRunImportCSVOptions(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db")
	var stdout, stderr bytes.Buffer
	if err := run([]string{"--db", dbPath, "init"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	args := []string{"--db", dbPath, "import", "-t", "options", "-ih", "-id", `\t`, "-is", "1", "-ir", "2", "-inull", "", "-"}
	if err := runWithInput(args, strings.NewReader("skip\nname\t\none\t\tthree\n"), &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	if err := run([]string{"--db", dbPath, "-t", "options"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "| name | c2 | c3 |") || !strings.Contains(stdout.String(), "| one |  | three |") || stderr.Len() != 0 {
		t.Fatalf("output = %q, stderr = %q", stdout.String(), stderr.String())
	}
	for _, args := range [][]string{
		{"import", "-t", "x", "-ir", "0", "-"},
		{"import", "-t", "x", "-is", "-1", "-"},
		{"import", "-t", "x", "-id", "ab", "-"},
		{"-ih", "-t", "x"},
	} {
		if err := runWithInput(args, strings.NewReader("a"), &stdout, &stderr); err == nil {
			t.Errorf("run(%v) succeeded, want error", args)
		}
	}
}

func TestRunDrop(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db")
	var stdout, stderr bytes.Buffer
	if err := run([]string{"--db", dbPath, "init"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	if err := runWithInput([]string{"--db", dbPath, "import", "-t", "work", "-"}, strings.NewReader("value\n"), &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	name := strings.TrimSpace(strings.TrimPrefix(stdout.String(), "Imported "))
	for _, args := range [][]string{
		{"--db", dbPath, "drop"},
		{"--db", dbPath, "drop", name, "extra"},
		{"--db", dbPath, "drop", "-t", "work", name},
		{"--db", dbPath, "drop", "-ih", name},
	} {
		if err := run(args, &stdout, &stderr); err == nil {
			t.Errorf("run(%v) succeeded, want error", args)
		}
	}
	stdout.Reset()
	if err := run([]string{"--db", dbPath, "drop", name}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if got := stdout.String(); got != "Dropped "+name+"\n" {
		t.Fatalf("drop output = %q", got)
	}
	if err := run([]string{"--db", dbPath, "-t", "work"}, &stdout, &stderr); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("show dropped sheet error = %v, want ErrNotFound", err)
	}
}

func TestRunInitAndShowSheets(t *testing.T) {
	dbPath := t.TempDir() + "/stackmemo.db"
	var stdout, stderr bytes.Buffer

	if err := run([]string{"--db", dbPath, "init"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	const first = "0192f0a0-7c00-7000-8000-000000000001"
	const second = "0192f0a0-7c00-7000-8000-000000000002"
	_, err = db.Exec(`
		CREATE TABLE "` + first + `" (item TEXT, count INTEGER);
		INSERT INTO "` + first + `" VALUES ('first | item', 2);
		CREATE TABLE "` + second + `" (description TEXT);
		INSERT INTO "` + second + `" VALUES ('line one
line two');
		INSERT INTO sheet_tags(sheet_name, tag) VALUES
			('` + first + `', 'work'),
			('` + second + `', 'work');
	`)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	stdout.Reset()
	if err := run([]string{"--db", dbPath, "-t", "work"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	got := stdout.String()
	for _, want := range []string{
		"### " + first,
		"| item | count |",
		"| first &#124; item | 2 |",
		"### " + second,
		"| line one<br>line two |",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output %q does not contain %q", got, want)
		}
	}

	stdout.Reset()
	if err := run([]string{"--db", dbPath}, &stdout, &stderr); err == nil {
		t.Fatal("run without tags succeeded, want error")
	}
	if stdout.Len() != 0 {
		t.Fatalf("output without tags = %q, want empty", stdout.String())
	}
	for _, command := range []string{"add", "delete"} {
		if err := run([]string{command}, &stdout, &stderr); err == nil {
			t.Errorf("run(%q) succeeded, want unsupported command error", command)
		}
	}
}

func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}
