package main

import (
	"errors"
	"fmt"
	"html"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/noborus/sheetmemo/internal/store"
)

type options struct {
	command string
	dbPath  string
	tags    []string
	args    []string
	help    bool
	csv     store.CSVOptions
	csvOpts bool
	noPager bool
}

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "sheetmemo:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	return runWithInput(args, os.Stdin, stdout, stderr)
}

func runWithInput(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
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
		if len(opts.args) != 0 || len(opts.tags) != 0 || opts.csvOpts {
			return errors.New("init does not accept arguments or tags")
		}
		if err := store.Initialize(opts.dbPath); err != nil {
			return err
		}
		fmt.Fprintln(stdout, "Initialized", opts.dbPath)
		return nil
	case "import":
		if len(opts.args) != 1 {
			return errors.New("import requires one CSV file path (or - for standard input)")
		}
		var input io.Reader = stdin
		if opts.args[0] != "-" {
			file, err := os.Open(opts.args[0])
			if err != nil {
				return fmt.Errorf("open CSV: %w", err)
			}
			defer file.Close()
			input = file
		}
		db, err := store.Open(opts.dbPath)
		if err != nil {
			return err
		}
		defer db.Close()
		result, err := db.ImportCSV(input, opts.tags, opts.csv)
		if err != nil {
			return err
		}
		if result.TruncatedRows > 0 {
			if _, err := fmt.Fprintf(stderr, "warning: %d rows had extra columns truncated; increase -ir to include them\n", result.TruncatedRows); err != nil {
				return err
			}
		}
		_, err = fmt.Fprintln(stdout, "Imported", result.Name)
		return err
	case "drop":
		if len(opts.args) != 1 || len(opts.tags) != 0 || opts.csvOpts {
			return errors.New("drop requires exactly one sheet UUID and does not accept tags or CSV options")
		}
		db, err := store.Open(opts.dbPath)
		if err != nil {
			return err
		}
		defer db.Close()
		if err := db.Drop(opts.args[0]); err != nil {
			return err
		}
		_, err = fmt.Fprintln(stdout, "Dropped", opts.args[0])
		return err
	case "":
		if opts.csvOpts {
			return errors.New("CSV input options require the import command")
		}
		if len(opts.args) != 0 {
			return errors.New("no command specified; use `sheetmemo -t TAG` to display sheets")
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
		return displaySheets(stdout, stderr, sheets, opts.noPager)
	default:
		return fmt.Errorf("unknown command %q", opts.command)
	}
}

func parseArgs(args []string) (options, error) {
	opts := options{csv: store.CSVOptions{Delimiter: ',', PreRead: 1}}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--":
			opts.args = append(opts.args, args[i+1:]...)
			return opts, nil
		case arg == "-h" || arg == "--help":
			opts.help = true
		case arg == "--no-pager":
			opts.noPager = true
		case arg == "-ih":
			opts.csv.Header = true
			opts.csvOpts = true
		case arg == "-id" || arg == "-ir" || arg == "-is" || arg == "-inull":
			i++
			if i == len(args) {
				return options{}, fmt.Errorf("%s requires a value", arg)
			}
			opts.csvOpts = true
			value := args[i]
			switch arg {
			case "-id":
				decoded, err := strconv.Unquote("'" + value + "'")
				if err != nil || len([]rune(decoded)) != 1 {
					return options{}, fmt.Errorf("invalid CSV delimiter %q", value)
				}
				opts.csv.Delimiter = []rune(decoded)[0]
			case "-ir", "-is":
				n, err := strconv.Atoi(value)
				if err != nil || n < 0 || (arg == "-ir" && n == 0) {
					return options{}, fmt.Errorf("invalid value %q for %s", value, arg)
				}
				if arg == "-ir" {
					opts.csv.PreRead = n
				} else {
					opts.csv.Skip = n
				}
			case "-inull":
				opts.csv.Null = &value
			}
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
		case arg == "-" && opts.command == "import":
			opts.args = append(opts.args, arg)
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
	return value == "init" || value == "import" || value == "drop"
}

func defaultDatabasePath() (string, error) {
	if path := os.Getenv("SHEETMEMO_DB"); path != "" {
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
	return filepath.Join(dataHome, "sheetmemo", "sheetmemo.db"), nil
}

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

func printUsage(w io.Writer) {
	fmt.Fprintln(w, `	Usage:
	  sheetmemo [--db PATH] [--no-pager] -t TAG [-t TAG ...]
	  sheetmemo [--db PATH] init
	  sheetmemo [--db PATH] import -t TAG [-t TAG ...] [-ih] [-id DELIMITER] [-ir N] [-is N] [-inull VALUE] FILE
	  sheetmemo [--db PATH] drop UUID

	With no command, display all sheets that have every specified tag as Markdown tables.
	At least one tag is required when displaying sheets.
	Sheet output uses $PAGER when set; --no-pager writes directly to standard output.
	The database defaults to $SHEETMEMO_DB or $XDG_DATA_HOME/sheetmemo/sheetmemo.db.
	Import CSV into a new sheet; use - for standard input.
	CSV defaults to no header and columns c1, c2, ...; -ih uses the first row as column names.
	-id sets the delimiter, -ir the number of records to preread, -is records to skip,
	and -inull a value to convert to SQL NULL.
	Drop permanently deletes the specified sheet and its tags.`)
}
