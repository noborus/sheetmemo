package store

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

type CSVOptions struct {
	Delimiter rune
	Header    bool
	PreRead   int
	Skip      int
	Null      *string
}

type ImportResult struct {
	Name          string
	TruncatedRows int
}

func (db *DB) ImportCSV(input io.Reader, tags []string, opts CSVOptions) (ImportResult, error) {
	if len(tags) == 0 {
		return ImportResult{}, errors.New("at least one tag is required")
	}
	for _, tag := range tags {
		if strings.TrimSpace(tag) == "" {
			return ImportResult{}, errors.New("tags must not be empty")
		}
	}
	if opts.PreRead < 1 || opts.Skip < 0 {
		return ImportResult{}, errors.New("preread must be positive and skip must not be negative")
	}
	reader := csv.NewReader(input)
	reader.Comma = opts.Delimiter
	reader.LazyQuotes = true
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = opts.Delimiter == ' '
	for i := 0; i < opts.Skip; i++ {
		if _, err := reader.Read(); err != nil {
			return ImportResult{}, fmt.Errorf("skip CSV record: %w", err)
		}
	}

	var columns []string
	if opts.Header {
		header, err := reader.Read()
		if err != nil {
			return ImportResult{}, fmt.Errorf("read CSV header: %w", err)
		}
		for i, value := range header {
			if value == "" {
				value = "c" + strconv.Itoa(i+1)
			}
			columns = append(columns, value)
		}
	}
	preRead := opts.PreRead
	if opts.Header {
		preRead--
	}
	var records [][]string
	for i := 0; i < preRead; i++ {
		record, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return ImportResult{}, fmt.Errorf("read CSV: %w", err)
		}
		records = append(records, record)
		for len(columns) < len(record) {
			columns = append(columns, "c"+strconv.Itoa(len(columns)+1))
		}
	}
	if len(columns) == 0 {
		return ImportResult{}, errors.New("CSV has no columns")
	}
	for _, column := range columns {
		if strings.ContainsRune(column, 0) {
			return ImportResult{}, errors.New("CSV column name contains a NUL character")
		}
	}
	id, err := uuid.NewV7()
	if err != nil {
		return ImportResult{}, fmt.Errorf("generate sheet name: %w", err)
	}
	result := ImportResult{Name: id.String()}
	tx, err := db.db.Begin()
	if err != nil {
		return ImportResult{}, fmt.Errorf("begin import: %w", err)
	}
	defer tx.Rollback()
	definitions := make([]string, len(columns))
	placeholders := make([]string, len(columns))
	for i, column := range columns {
		definitions[i] = quoteIdentifier(column) + " TEXT"
		placeholders[i] = "?"
	}
	if _, err := tx.Exec("CREATE TABLE " + quoteIdentifier(result.Name) + " (" + strings.Join(definitions, ", ") + ")"); err != nil {
		return ImportResult{}, fmt.Errorf("create sheet: %w", err)
	}
	for _, tag := range unique(tags) {
		if _, err := tx.Exec(`INSERT INTO sheet_tags(sheet_name, tag) VALUES (?, ?)`, result.Name, tag); err != nil {
			return ImportResult{}, fmt.Errorf("add sheet tag: %w", err)
		}
	}
	stmt, err := tx.Prepare("INSERT INTO " + quoteIdentifier(result.Name) + " VALUES (" + strings.Join(placeholders, ", ") + ")")
	if err != nil {
		return ImportResult{}, fmt.Errorf("prepare CSV import: %w", err)
	}
	defer stmt.Close()
	insert := func(record []string) error {
		if len(record) > len(columns) {
			result.TruncatedRows++
		}
		values := make([]any, len(columns))
		for i := 0; i < len(record) && i < len(values); i++ {
			if opts.Null == nil || record[i] != *opts.Null {
				values[i] = record[i]
			}
		}
		if _, err := stmt.Exec(values...); err != nil {
			return fmt.Errorf("insert CSV row: %w", err)
		}
		return nil
	}
	for _, record := range records {
		if err := insert(record); err != nil {
			return ImportResult{}, err
		}
	}
	for {
		record, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return ImportResult{}, fmt.Errorf("read CSV: %w", err)
		}
		if err := insert(record); err != nil {
			return ImportResult{}, err
		}
	}
	if err := stmt.Close(); err != nil {
		return ImportResult{}, fmt.Errorf("close CSV import: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return ImportResult{}, fmt.Errorf("commit import: %w", err)
	}
	return result, nil
}
