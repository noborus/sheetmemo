package main

import (
	"errors"
	"fmt"
	"html"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/noborus/stackmemo/internal/store"
)

type options struct {
	command string
	dbPath  string
	tags    []string
	args    []string
	help    bool
}

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "stackmemo:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	opts, err := parseArgs(args)
	if err != nil {
		return err
	}
	if opts.help {
		printUsage(stdout)
		return nil
	}
	if opts.dbPath == "" {
		opts.dbPath, err = defaultDatabasePath()
		if err != nil {
			return err
		}
	}

	switch opts.command {
	case "init":
		if len(opts.args) != 0 || len(opts.tags) != 0 {
			return errors.New("init does not accept arguments or tags")
		}
		if err := store.Initialize(opts.dbPath); err != nil {
			return err
		}
		fmt.Fprintln(stdout, "Initialized", opts.dbPath)
		return nil
	case "":
		if len(opts.args) != 0 {
			return errors.New("no command specified; use `stackmemo -t TAG` to display sheets")
		}
		db, err := store.Open(opts.dbPath)
		if err != nil {
			return err
		}
		defer db.Close()
		sheets, err := db.Sheets(opts.tags)
		if err != nil {
			return err
		}
		return writeSheets(stdout, sheets)
	default:
		return fmt.Errorf("unknown command %q", opts.command)
	}
}

func parseArgs(args []string) (options, error) {
	opts := options{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--":
			opts.args = append(opts.args, args[i+1:]...)
			return opts, nil
		case arg == "-h" || arg == "--help":
			opts.help = true
		case arg == "-t" || arg == "--tag":
			i++
			if i == len(args) {
				return options{}, fmt.Errorf("%s requires a value", arg)
			}
			opts.tags = append(opts.tags, args[i])
		case strings.HasPrefix(arg, "--tag="):
			opts.tags = append(opts.tags, strings.TrimPrefix(arg, "--tag="))
		case arg == "--db":
			i++
			if i == len(args) {
				return options{}, errors.New("--db requires a path")
			}
			opts.dbPath = args[i]
		case strings.HasPrefix(arg, "--db="):
			opts.dbPath = strings.TrimPrefix(arg, "--db=")
		case strings.HasPrefix(arg, "-"):
			return options{}, fmt.Errorf("unknown option %q", arg)
		case opts.command == "" && isCommand(arg):
			opts.command = arg
		case opts.command == "":
			opts.command = arg
		default:
			opts.args = append(opts.args, arg)
		}
	}
	return opts, nil
}

func isCommand(value string) bool {
	return value == "init"
}

func defaultDatabasePath() (string, error) {
	if path := os.Getenv("STACKMEMO_DB"); path != "" {
		return path, nil
	}
	dataHome := os.Getenv("XDG_DATA_HOME")
	if dataHome == "" || !filepath.IsAbs(dataHome) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("find home directory: %w", err)
		}
		dataHome = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(dataHome, "stackmemo", "stackmemo.db"), nil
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

func printUsage(w io.Writer) {
	fmt.Fprintln(w, `	Usage:
	  stackmemo [--db PATH] -t TAG [-t TAG ...]
	  stackmemo [--db PATH] init

	With no command, display all sheets that have every specified tag as Markdown tables.
	At least one tag is required when displaying sheets.
	The database defaults to $STACKMEMO_DB or $XDG_DATA_HOME/stackmemo/stackmemo.db.
	Sheet creation and record editing are not currently supported.`)
}
