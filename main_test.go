package main

import (
	"bytes"
	"testing"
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
			name: "add with message, tag and database",
			args: []string{"add", "note body", "-t", "personal", "--db", "./notes.db"},
			want: options{
				command: "add",
				dbPath:  "./notes.db",
				tags:    []string{"personal"},
				args:    []string{"note body"},
			},
		},
		{
			name: "delete latest",
			args: []string{"delete"},
			want: options{command: "delete"},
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

func TestRunInitAddShowDelete(t *testing.T) {
	dbPath := t.TempDir() + "/stackmemo.db"
	var stdout, stderr bytes.Buffer

	for _, args := range [][]string{
		{"--db", dbPath, "init"},
		{"--db", dbPath, "add", "first note", "-t", "work"},
		{"--db", dbPath, "add", "second note", "-t", "personal"},
	} {
		if err := run(args, &stdout, &stderr); err != nil {
			t.Fatalf("run(%v): %v", args, err)
		}
	}

	stdout.Reset()
	if err := run([]string{"--db", dbPath, "-t", "work"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if got, want := stdout.String(), "first note\n"; got != want {
		t.Fatalf("show output = %q, want %q", got, want)
	}

	stdout.Reset()
	if err := run([]string{"--db", dbPath, "delete"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if got, want := stdout.String(), "Deleted note 2\n"; got != want {
		t.Fatalf("delete output = %q, want %q", got, want)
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
