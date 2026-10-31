package store

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

var ErrNotFound = errors.New("note not found")

type DB struct {
	db *sql.DB
}

type Note struct {
	ID      int64
	Content string
}

func Initialize(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create database directory: %w", err)
	}
	db, err := open(path, "rwc")
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.Exec(`
		CREATE TABLE IF NOT EXISTS notes (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			content TEXT NOT NULL,
			created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
		);
		CREATE TABLE IF NOT EXISTS note_tags (
			note_id INTEGER NOT NULL REFERENCES notes(id) ON DELETE CASCADE,
			tag TEXT NOT NULL,
			PRIMARY KEY (note_id, tag)
		);
		CREATE INDEX IF NOT EXISTS note_tags_tag_idx ON note_tags(tag);
	`)
	if err != nil {
		return fmt.Errorf("create schema: %w", err)
	}
	return nil
}

func Open(path string) (*DB, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("open database %q: %w (run `stackmemo init` first)", path, err)
	}
	db, err := open(path, "rw")
	if err != nil {
		return nil, err
	}
	return &DB{db: db}, nil
}

func open(path, mode string) (*sql.DB, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve database path: %w", err)
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(absolute)}
	query := u.Query()
	query.Set("mode", mode)
	query.Add("_pragma", "foreign_keys(1)")
	u.RawQuery = query.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, fmt.Errorf("open database %q: %w", path, err)
	}
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("connect database %q: %w", path, err)
	}
	return db, nil
}

func (db *DB) Add(content string, tags []string) (int64, error) {
	tx, err := db.db.Begin()
	if err != nil {
		return 0, fmt.Errorf("begin add note: %w", err)
	}
	result, err := tx.Exec(`INSERT INTO notes(content) VALUES (?)`, content)
	if err != nil {
		tx.Rollback()
		return 0, fmt.Errorf("insert note: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		tx.Rollback()
		return 0, fmt.Errorf("get note ID: %w", err)
	}
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			tx.Rollback()
			return 0, errors.New("tags must not be empty")
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO note_tags(note_id, tag) VALUES (?, ?)`, id, tag); err != nil {
			tx.Rollback()
			return 0, fmt.Errorf("insert note tag: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit note: %w", err)
	}
	return id, nil
}

func (db *DB) Latest(tags []string) (Note, error) {
	query := `SELECT id, content FROM notes`
	args := make([]any, 0, len(tags))
	if len(tags) > 0 {
		placeholders := make([]string, len(tags))
		for i, tag := range tags {
			tag = strings.TrimSpace(tag)
			if tag == "" {
				return Note{}, errors.New("tags must not be empty")
			}
			placeholders[i] = "?"
			args = append(args, tag)
		}
		query += ` WHERE id IN (
			SELECT note_id FROM note_tags
			WHERE tag IN (` + strings.Join(placeholders, ",") + `)
			GROUP BY note_id
			HAVING COUNT(DISTINCT tag) = ?
		)`
		args = append(args, len(unique(tags)))
	}
	query += ` ORDER BY id DESC LIMIT 1`

	var note Note
	err := db.db.QueryRow(query, args...).Scan(&note.ID, &note.Content)
	if errors.Is(err, sql.ErrNoRows) {
		return Note{}, ErrNotFound
	}
	if err != nil {
		return Note{}, fmt.Errorf("find latest note: %w", err)
	}
	return note, nil
}

func (db *DB) Delete(id int64) (int64, error) {
	if id == 0 {
		note, err := db.Latest(nil)
		if err != nil {
			return 0, err
		}
		id = note.ID
	}
	result, err := db.db.Exec(`DELETE FROM notes WHERE id = ?`, id)
	if err != nil {
		return 0, fmt.Errorf("delete note: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("check deleted note: %w", err)
	}
	if count == 0 {
		return 0, ErrNotFound
	}
	return id, nil
}

func (db *DB) Close() error {
	return db.db.Close()
}

func unique(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}
