package store

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestAddLatestAndDelete(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notes.db")
	if err := Initialize(path); err != nil {
		t.Fatal(err)
	}
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	firstID, err := db.Add("first", []string{"work", "urgent"})
	if err != nil {
		t.Fatal(err)
	}
	secondID, err := db.Add("second", []string{"work"})
	if err != nil {
		t.Fatal(err)
	}

	note, err := db.Latest(nil)
	if err != nil {
		t.Fatal(err)
	}
	if note.ID != secondID || note.Content != "second" {
		t.Fatalf("Latest() = %+v, want ID %d and content %q", note, secondID, "second")
	}

	note, err = db.Latest([]string{"work", "urgent"})
	if err != nil {
		t.Fatal(err)
	}
	if note.ID != firstID {
		t.Fatalf("Latest(work, urgent).ID = %d, want %d", note.ID, firstID)
	}
	if _, err := db.Latest([]string{"urgent", "missing"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Latest with unmatched tags error = %v, want ErrNotFound", err)
	}

	deletedID, err := db.Delete(0)
	if err != nil {
		t.Fatal(err)
	}
	if deletedID != secondID {
		t.Fatalf("Delete(0) = %d, want %d", deletedID, secondID)
	}
	if _, err := db.Delete(firstID + 10); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete(missing) error = %v, want ErrNotFound", err)
	}
}
