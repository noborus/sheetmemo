package store

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	_ "modernc.org/sqlite"
)

var ErrNotFound = errors.New("sheet not found")

var uuidV7Pattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

type DB struct {
	db *sql.DB
}

type Sheet struct {
	Name    string
	Columns []string
	Rows    [][]any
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
		CREATE TABLE IF NOT EXISTS sheet_tags (
			sheet_name TEXT NOT NULL,
			tag TEXT NOT NULL,
			PRIMARY KEY (sheet_name, tag)
		);
		CREATE INDEX IF NOT EXISTS sheet_tags_tag_idx ON sheet_tags(tag);
	`)
	if err != nil {
		return fmt.Errorf("create schema: %w", err)
	}
	return nil
}

func Open(path string) (*DB, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("open database %q: %w (run `sheetmemo init` first)", path, err)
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

func (db *DB) Sheets(tags []string) ([]Sheet, error) {
	if len(tags) == 0 {
		return nil, errors.New("at least one tag is required")
	}
	cleanTags := make([]string, 0, len(tags))
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			return nil, errors.New("tags must not be empty")
		}
		cleanTags = append(cleanTags, tag)
	}
	tags = unique(cleanTags)
	args := make([]any, 0, len(tags)+1)
	placeholders := make([]string, len(tags))
	for i, tag := range tags {
		placeholders[i] = "?"
		args = append(args, tag)
	}

	query := `SELECT sheet_name FROM sheet_tags
		WHERE tag IN (` + strings.Join(placeholders, ",") + `)
		GROUP BY sheet_name
		HAVING COUNT(DISTINCT tag) = ?
		ORDER BY sheet_name`
	args = append(args, len(tags))
	rows, err := db.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("find sheets by tags: %w", err)
	}
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return nil, fmt.Errorf("read sheet name: %w", err)
		}
		if !uuidV7Pattern.MatchString(name) {
			rows.Close()
			return nil, fmt.Errorf("invalid UUIDv7 sheet name %q", name)
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("iterate sheet names: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("close sheet names: %w", err)
	}
	if len(names) == 0 {
		return nil, ErrNotFound
	}

	sheets := make([]Sheet, 0, len(names))
	for _, name := range names {
		sheet, err := db.readSheet(name)
		if err != nil {
			return nil, err
		}
		sheets = append(sheets, sheet)
	}
	return sheets, nil
}

func (db *DB) Tags() ([]string, error) {
	return db.listValues(`SELECT DISTINCT tag FROM sheet_tags ORDER BY tag`, "list tags")
}

func (db *DB) Tables() ([]string, error) {
	return db.listValues(
		`SELECT name FROM sqlite_master
		WHERE type = 'table' AND name != 'sheet_tags' AND name NOT LIKE 'sqlite_%'
		ORDER BY name`,
		"list tables",
	)
}

func (db *DB) listValues(query, operation string) ([]string, error) {
	rows, err := db.db.Query(query)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", operation, err)
	}
	defer rows.Close()
	var values []string
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return nil, fmt.Errorf("%s: read value: %w", operation, err)
		}
		values = append(values, value)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("%s: iterate values: %w", operation, err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("%s: close results: %w", operation, err)
	}
	return values, nil
}

func (db *DB) Drop(name string) error {
	if !uuidV7Pattern.MatchString(name) {
		return fmt.Errorf("invalid UUIDv7 sheet name %q", name)
	}
	tx, err := db.db.Begin()
	if err != nil {
		return fmt.Errorf("begin drop: %w", err)
	}
	defer tx.Rollback()
	result, err := tx.Exec(`DELETE FROM sheet_tags WHERE sheet_name = ?`, name)
	if err != nil {
		return fmt.Errorf("delete sheet tags: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("count deleted sheet tags: %w", err)
	}
	if count == 0 {
		return fmt.Errorf("%w: %s", ErrNotFound, name)
	}
	if _, err := tx.Exec(`DROP TABLE ` + quoteIdentifier(name)); err != nil {
		return fmt.Errorf("drop sheet %q: %w", name, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit drop: %w", err)
	}
	return nil
}

func (db *DB) readSheet(name string) (Sheet, error) {
	quotedName := quoteIdentifier(name)
	rows, err := db.db.Query(`PRAGMA table_info(` + quotedName + `)`)
	if err != nil {
		return Sheet{}, fmt.Errorf("inspect sheet %q: %w", name, err)
	}
	sheet := Sheet{Name: name}
	for rows.Next() {
		var cid, notNull, primaryKey int
		var column, columnType string
		var defaultValue any
		if err := rows.Scan(&cid, &column, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			rows.Close()
			return Sheet{}, fmt.Errorf("read columns for sheet %q: %w", name, err)
		}
		sheet.Columns = append(sheet.Columns, column)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return Sheet{}, fmt.Errorf("iterate columns for sheet %q: %w", name, err)
	}
	if err := rows.Close(); err != nil {
		return Sheet{}, fmt.Errorf("close columns for sheet %q: %w", name, err)
	}
	if len(sheet.Columns) == 0 {
		return Sheet{}, fmt.Errorf("sheet table %q does not exist or has no columns", name)
	}

	rows, err = db.db.Query(`SELECT * FROM ` + quotedName)
	if err != nil {
		return Sheet{}, fmt.Errorf("read sheet %q: %w", name, err)
	}
	defer rows.Close()
	for rows.Next() {
		values := make([]any, len(sheet.Columns))
		destinations := make([]any, len(values))
		for i := range values {
			destinations[i] = &values[i]
		}
		if err := rows.Scan(destinations...); err != nil {
			return Sheet{}, fmt.Errorf("read row from sheet %q: %w", name, err)
		}
		sheet.Rows = append(sheet.Rows, values)
	}
	if err := rows.Err(); err != nil {
		return Sheet{}, fmt.Errorf("iterate rows for sheet %q: %w", name, err)
	}
	return sheet, nil
}

func quoteIdentifier(value string) string {
	return `"` + strings.ReplaceAll(value, `"`, `""`) + `"`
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
