package main

import (
	"bytes"
	"database/sql"
	"strings"
	"testing"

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
