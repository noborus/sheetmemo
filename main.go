package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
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
			return errors.New("init does not accept a message or tags")
		}
		if err := store.Initialize(opts.dbPath); err != nil {
			return err
		}
		fmt.Fprintln(stdout, "Initialized", opts.dbPath)
		return nil
	case "add":
		if len(opts.args) > 1 {
			return errors.New("add accepts at most one message argument")
		}
		content, err := addContent(opts.args, stderr)
		if err != nil {
			return err
		}
		db, err := store.Open(opts.dbPath)
		if err != nil {
			return err
		}
		defer db.Close()
		id, err := db.Add(content, opts.tags)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Added note %d\n", id)
		return nil
	case "delete":
		if len(opts.tags) != 0 || len(opts.args) > 1 {
			return errors.New("delete accepts at most one ID and no tags")
		}
		var id int64
		if len(opts.args) == 1 {
			id, err = strconv.ParseInt(opts.args[0], 10, 64)
			if err != nil || id < 1 {
				return fmt.Errorf("invalid note ID %q", opts.args[0])
			}
		}
		db, err := store.Open(opts.dbPath)
		if err != nil {
			return err
		}
		defer db.Close()
		deletedID, err := db.Delete(id)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Deleted note %d\n", deletedID)
		return nil
	case "":
		if len(opts.args) != 0 {
			return errors.New("no command specified; use `stackmemo add` to add a note")
		}
		if len(opts.tags) > 0 {
			for _, tag := range opts.tags {
				if strings.TrimSpace(tag) == "" {
					return errors.New("tags must not be empty")
				}
			}
		}
		db, err := store.Open(opts.dbPath)
		if err != nil {
			return err
		}
		defer db.Close()
		note, err := db.Latest(opts.tags)
		if err != nil {
			return err
		}
		_, err = io.WriteString(stdout, note.Content)
		if err != nil {
			return err
		}
		if !strings.HasSuffix(note.Content, "\n") {
			_, err = io.WriteString(stdout, "\n")
		}
		return err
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
	return value == "init" || value == "add" || value == "delete"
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

func addContent(args []string, stderr io.Writer) (string, error) {
	if len(args) == 1 {
		if strings.TrimSpace(args[0]) == "" {
			return "", errors.New("note content must not be empty")
		}
		return args[0], nil
	}

	content, err := editNote(stderr)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(content) == "" {
		return "", errors.New("note content must not be empty")
	}
	return content, nil
}

func editNote(stderr io.Writer) (string, error) {
	tmp, err := os.CreateTemp("", "stackmemo-*.txt")
	if err != nil {
		return "", fmt.Errorf("create editor file: %w", err)
	}
	name := tmp.Name()
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return "", fmt.Errorf("close editor file: %w", err)
	}
	defer os.Remove(name)

	editor := os.Getenv("EDITOR")
	if editor == "" {
		editor = "vi"
	}
	fields := strings.Fields(editor)
	if len(fields) == 0 {
		return "", errors.New("EDITOR is empty")
	}
	cmd := exec.Command(fields[0], append(fields[1:], name)...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("run editor %q: %w", fields[0], err)
	}
	content, err := os.ReadFile(name)
	if err != nil {
		return "", fmt.Errorf("read editor file: %w", err)
	}
	return string(content), nil
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, `Usage:
  stackmemo [--db PATH] [-t TAG ...]
  stackmemo [--db PATH] init
  stackmemo [--db PATH] add [MESSAGE] [-t TAG ...]
  stackmemo [--db PATH] delete [ID]

With no command, display the latest note. If ID is omitted, delete the latest note.
The database defaults to $STACKMEMO_DB or $XDG_DATA_HOME/stackmemo/stackmemo.db.
When add has no MESSAGE, the editor in $EDITOR (or vi) is opened.`)
}
