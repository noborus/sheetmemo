package cmd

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

func run(args []string, stdout, stderr io.Writer) error {
	return runWithInput(args, os.Stdin, stdout, stderr)
}

func runWithInput(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	cmd := newRootCommand()
	cmd.SetIn(stdin)
	cmd.SetOut(stdout)
	cmd.SetErr(stderr)
	cmd.SetArgs(args)
	return cmd.Execute()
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
	if err := run([]string{"--db", dbPath, "import", "--header", "-t", "work", path}, &stdout, &stderr); err != nil {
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
	if !strings.Contains(stderr.String(), "1 rows had extra columns truncated; increase --preread") {
		t.Fatalf("missing truncation warning: %q", stderr.String())
	}
}

func TestRunList(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db")
	var stdout, stderr bytes.Buffer
	if err := run([]string{"--db", dbPath, "init"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	if err := runWithInput([]string{"--db", dbPath, "import", "-t", "work", "-t", "urgent", "-"}, strings.NewReader("value\n"), &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	name := strings.TrimSpace(strings.TrimPrefix(stdout.String(), "Imported "))

	stdout.Reset()
	if err := run([]string{"--db", dbPath, "list", "tags"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if got, want := stdout.String(), "urgent\nwork\n"; got != want {
		t.Fatalf("list tags output = %q, want %q", got, want)
	}
	stdout.Reset()
	if err := run([]string{"--db", dbPath, "list", "tables"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if got, want := stdout.String(), name+"\n"; got != want {
		t.Fatalf("list tables output = %q, want %q", got, want)
	}
	for _, args := range [][]string{
		{"--db", dbPath, "list", "tags", "extra"},
		{"--db", dbPath, "list", "tags", "-t", "work"},
		{"--db", dbPath, "list", "tables", "-t", "work"},
	} {
		if err := run(args, &stdout, &stderr); err == nil {
			t.Errorf("run(%v) succeeded, want error", args)
		}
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
	args := []string{"--db", dbPath, "import", "-t", "options", "-H", "-d", `\t`, "-s", "1", "-r", "2", "-n", "", "-"}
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
		{"import", "-t", "x", "--preread", "0", "-"},
		{"import", "-t", "x", "--skip", "-1", "-"},
		{"import", "-t", "x", "--delimiter", "ab", "-"},
		{"--header", "-t", "x"},
	} {
		if err := runWithInput(args, strings.NewReader("a"), &stdout, &stderr); err == nil {
			t.Errorf("run(%v) succeeded, want error", args)
		}
	}
}

func TestImportLongFlagsAndGlobalFlags(t *testing.T) {
	t.Setenv("PAGER", "")
	dbPath := filepath.Join(t.TempDir(), "db")
	var stdout, stderr bytes.Buffer
	if err := run([]string{"init", "--db", dbPath}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	args := []string{
		"--db", dbPath, "--tag", "one,two", "import", "--tag", "other",
		"--header", "--delimiter", `\t`, "--skip", "1",
		"--preread", "2", "--null", "", "-",
	}
	if err := runWithInput(args, strings.NewReader("skip\nname\tvalue\none\t\n"), &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	sheets, err := db.Sheets([]string{"one,two", "other"})
	if err != nil {
		t.Fatal(err)
	}
	if len(sheets) != 1 || len(sheets[0].Rows) != 1 || len(sheets[0].Rows[0]) != 2 ||
		sheets[0].Rows[0][0] != "one" || sheets[0].Rows[0][1] != nil {
		t.Fatalf("unexpected imported sheets: %#v", sheets)
	}
	if stderr.Len() != 0 {
		t.Fatalf("unexpected stderr: %q", stderr.String())
	}
}

func TestCommandFlagsAndHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if err := run([]string{"import", "--help"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	for _, flag := range []string{"--header", "--delimiter", "--preread", "--skip", "--null"} {
		if !strings.Contains(stdout.String(), flag) {
			t.Errorf("import help does not contain %s: %q", flag, stdout.String())
		}
	}
	for _, args := range [][]string{
		{"import", "-ih", "-"},
		{"import", "-id", ",", "-"},
		{"--header", "import", "-"},
		{"drop", "--header", "name"},
	} {
		if err := run(args, &stdout, &stderr); err == nil {
			t.Errorf("run(%v) succeeded, want flag error", args)
		}
	}
	if err := run([]string{"import", "-t", "work", "--", "--sheetmemo-test-missing.csv"}, &stdout, &stderr); err == nil || !strings.Contains(err.Error(), "open CSV") {
		t.Fatalf("argument after --: got %v, want CSV file error", err)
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
		{"--db", dbPath, "drop", "--header", name},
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
	if err := run([]string{"-D", dbPath, "-P", "-t", "work"}, &stdout, &stderr); err != nil {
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
