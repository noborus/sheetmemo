package main

import (
	"bytes"
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/noborus/sheetmemo/internal/store"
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

func TestRenamedDatabasePaths(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_DATA_HOME", filepath.Join(dir, "data"))
	t.Setenv("SHEETMEMO_DB", "")
	t.Setenv("STACKMEMO_DB", filepath.Join(dir, "legacy.db"))
	var stdout, stderr bytes.Buffer
	if err := run([]string{"init"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	defaultPath := filepath.Join(dir, "data", "sheetmemo", "sheetmemo.db")
	if _, err := os.Stat(defaultPath); err != nil {
		t.Fatalf("new default database: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "legacy.db")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("legacy environment variable was used: %v", err)
	}

	envPath := filepath.Join(dir, "env.db")
	t.Setenv("SHEETMEMO_DB", envPath)
	if err := run([]string{"init"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(envPath); err != nil {
		t.Fatalf("SHEETMEMO_DB database: %v", err)
	}
	explicitPath := filepath.Join(dir, "explicit.db")
	if err := run([]string{"--db", explicitPath, "init"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(explicitPath); err != nil {
		t.Fatalf("--db database: %v", err)
	}

	t.Setenv("SHEETMEMO_DB", "")
	t.Setenv("XDG_DATA_HOME", "relative")
	path, err := defaultDatabasePath()
	if err != nil || path != filepath.Join(dir, ".local", "share", "sheetmemo", "sheetmemo.db") {
		t.Fatalf("fallback database path = %q, error = %v", path, err)
	}
}

func TestRunImportCSV(t *testing.T) {
	t.Setenv("PAGER", "")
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
	t.Setenv("PAGER", "")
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
	t.Setenv("PAGER", "")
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
	t.Setenv("PAGER", "")
	dbPath := filepath.Join(t.TempDir(), "sheetmemo.db")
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

func TestRunPager(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PAGER", "exit 7")
	pager := filepath.Join(dir, "test pager")
	if err := os.WriteFile(pager, []byte("#!/bin/sh\nprintf 'pager:%s\\n' \"$1\"\ncat\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(dir, "db")
	var stdout, stderr bytes.Buffer
	if err := run([]string{"--db", dbPath, "init"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if err := runWithInput([]string{"--db", dbPath, "import", "-t", "work", "-"}, strings.NewReader("value\n"), &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PAGER", "'"+pager+"' --example")
	stdout.Reset()
	if err := run([]string{"--db", dbPath, "-t", "work"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if got := stdout.String(); !strings.HasPrefix(got, "pager:--example\n") || !strings.Contains(got, "| value |") {
		t.Fatalf("pager output = %q", got)
	}

	t.Setenv("PAGER", "exit 7")
	stdout.Reset()
	if err := run([]string{"--db", dbPath, "-t", "work"}, &stdout, &stderr); err == nil {
		t.Fatal("expected pager failure")
	}
	if err := run([]string{"--db", dbPath, "--no-pager", "-t", "work"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "| value |") {
		t.Fatalf("direct output = %q", stdout.String())
	}
	stdout.Reset()
	t.Setenv("PAGER", "")
	if err := run([]string{"--db", dbPath, "-t", "work"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "| value |") {
		t.Fatalf("output without PAGER = %q", stdout.String())
	}
}

func TestPagerEarlyExit(t *testing.T) {
	t.Setenv("PAGER", "exit 0")
	sheets := []store.Sheet{{Name: "sheet", Columns: []string{"value"}, Rows: [][]any{{strings.Repeat("x", 1<<20)}}}}
	if err := displaySheets(io.Discard, io.Discard, sheets, false); err != nil {
		t.Fatalf("pager exited successfully: %v", err)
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
