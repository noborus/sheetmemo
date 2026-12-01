package cmd

import (
	"errors"
	"fmt"
	"html"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"

	"github.com/noborus/sheetmemo/internal/store"
)

func displaySheets(stdout, stderr io.Writer, sheets []store.Sheet, noPager bool) error {
	pager := os.Getenv("PAGER")
	if noPager || strings.TrimSpace(pager) == "" {
		return writeSheets(stdout, sheets)
	}
	cmd := exec.Command("sh", "-c", pager)
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	input, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("open pager input: %w", err)
	}
	if err := cmd.Start(); err != nil {
		input.Close()
		return fmt.Errorf("start pager: %w", err)
	}
	writeErr := writeSheets(input, sheets)
	closeErr := input.Close()
	waitErr := cmd.Wait()
	if waitErr != nil {
		return fmt.Errorf("pager failed: %w", waitErr)
	}
	if writeErr != nil && !errors.Is(writeErr, syscall.EPIPE) {
		return fmt.Errorf("write to pager: %w", writeErr)
	}
	if closeErr != nil && !errors.Is(closeErr, syscall.EPIPE) {
		return fmt.Errorf("close pager input: %w", closeErr)
	}
	return nil
}

func writeSheets(w io.Writer, sheets []store.Sheet) error {
	for i, sheet := range sheets {
		if i > 0 {
			if _, err := io.WriteString(w, "\n"); err != nil {
				return err
			}
		}
		if _, err := fmt.Fprintf(w, "### %s\n\n", escapeMarkdown(sheet.Name)); err != nil {
			return err
		}
		if err := writeMarkdownRow(w, sheet.Columns); err != nil {
			return err
		}
		separators := make([]string, len(sheet.Columns))
		for i := range separators {
			separators[i] = "---"
		}
		if err := writeMarkdownRow(w, separators); err != nil {
			return err
		}
		for _, row := range sheet.Rows {
			cells := make([]string, len(row))
			for i, value := range row {
				cells[i] = valueString(value)
			}
			if err := writeMarkdownRow(w, cells); err != nil {
				return err
			}
		}
	}
	return nil
}

func writeMarkdownRow(w io.Writer, cells []string) error {
	if _, err := io.WriteString(w, "|"); err != nil {
		return err
	}
	for _, cell := range cells {
		if _, err := fmt.Fprintf(w, " %s |", escapeMarkdown(cell)); err != nil {
			return err
		}
	}
	_, err := io.WriteString(w, "\n")
	return err
}

func valueString(value any) string {
	switch value := value.(type) {
	case nil:
		return ""
	case []byte:
		return string(value)
	default:
		return fmt.Sprint(value)
	}
}

func escapeMarkdown(value string) string {
	value = html.EscapeString(value)
	value = strings.ReplaceAll(value, "|", "&#124;")
	value = strings.ReplaceAll(value, "\r\n", "<br>")
	value = strings.ReplaceAll(value, "\n", "<br>")
	value = strings.ReplaceAll(value, "\r", "<br>")
	return value
}
