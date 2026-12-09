package cmd

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"

	"github.com/noborus/sheetmemo/internal/store"
	"github.com/spf13/cobra"
)

type options struct {
	dbPath    string
	tags      []string
	noPager   bool
	header    bool
	delimiter string
	preRead   int
	skip      int
	null      string
}

// Execute runs the CLI using the process arguments and standard streams.
func Execute() error {
	return newRootCommand().Execute()
}

func newRootCommand() *cobra.Command {
	var opts options
	root := &cobra.Command{
		Use:           "sheetmemo",
		Short:         "Display tagged sheets as Markdown tables",
		Long:          "Display sheets that have all specified tags as Markdown tables. At least one tag is required.\nThe database defaults to $SHEETMEMO_DB, $XDG_DATA_HOME/sheetmemo/sheetmemo.db,\nor ~/.local/share/sheetmemo/sheetmemo.db. Output uses $PAGER when set.",
		SilenceErrors: true,
		SilenceUsage:  true,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return fmt.Errorf("unknown command %q", args[0])
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			path, err := opts.databasePath()
			if err != nil {
				return err
			}
			db, err := store.Open(path)
			if err != nil {
				return err
			}
			defer db.Close()
			sheets, err := db.Sheets(opts.tags)
			if err != nil {
				return err
			}
			return displaySheets(cmd.OutOrStdout(), cmd.ErrOrStderr(), sheets, opts.noPager)
		},
	}
	root.CompletionOptions.DisableDefaultCmd = true
	flags := root.PersistentFlags()
	flags.StringVarP(&opts.dbPath, "db", "D", "", "database path")
	flags.StringArrayVarP(&opts.tags, "tag", "t", nil, "filter or assign a tag (repeatable)")
	flags.BoolVarP(&opts.noPager, "no-pager", "P", false, "write directly to standard output")

	importCmd := &cobra.Command{
		Use:   "import FILE",
		Short: "Import a CSV file as a new sheet",
		Long:  "Import a CSV file as a new sheet with at least one tag. Use - for standard input.\nFields are stored as text. Extra fields beyond the preread width are discarded.",
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) != 1 {
				return errors.New("import requires one CSV file path (or - for standard input)")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			return importCSV(cmd, args[0], opts)
		},
	}
	importFlags := importCmd.Flags()
	importFlags.BoolVarP(&opts.header, "header", "H", false, "use the first CSV record as column names")
	importFlags.StringVarP(&opts.delimiter, "delimiter", "d", ",", "CSV delimiter (e.g. \\t)")
	importFlags.IntVarP(&opts.preRead, "preread", "r", 1, "number of CSV records to preread")
	importFlags.IntVarP(&opts.skip, "skip", "s", 0, "number of CSV records to skip")
	importFlags.StringVarP(&opts.null, "null", "n", "", "CSV value to convert to SQL NULL")

	listCmd := &cobra.Command{
		Use:   "list",
		Short: "List tags or sheet tables",
	}
	listCmd.AddCommand(
		&cobra.Command{
			Use:   "tags",
			Short: "List all tags",
			Args: func(_ *cobra.Command, args []string) error {
				if len(args) != 0 || len(opts.tags) != 0 {
					return errors.New("list tags does not accept arguments or tags")
				}
				return nil
			},
			RunE: func(cmd *cobra.Command, _ []string) error {
				return listValues(cmd, opts, func(db *store.DB) ([]string, error) {
					return db.Tags()
				})
			},
		},
		&cobra.Command{
			Use:   "tables",
			Short: "List all sheet tables",
			Args: func(_ *cobra.Command, args []string) error {
				if len(args) != 0 || len(opts.tags) != 0 {
					return errors.New("list tables does not accept arguments or tags")
				}
				return nil
			},
			RunE: func(cmd *cobra.Command, _ []string) error {
				return listValues(cmd, opts, func(db *store.DB) ([]string, error) {
					return db.Tables()
				})
			},
		},
	)

	root.AddCommand(
		&cobra.Command{
			Use:   "init",
			Short: "Initialize the database",
			Args: func(cmd *cobra.Command, args []string) error {
				if len(args) != 0 || len(opts.tags) != 0 {
					return errors.New("init does not accept arguments or tags")
				}
				return nil
			},
			RunE: func(cmd *cobra.Command, _ []string) error {
				path, err := opts.databasePath()
				if err != nil {
					return err
				}
				if err := store.Initialize(path); err != nil {
					return err
				}
				_, err = fmt.Fprintln(cmd.OutOrStdout(), "Initialized", path)
				return err
			},
		},
		listCmd,
		importCmd,
		&cobra.Command{
			Use:   "drop UUID",
			Short: "Permanently delete a sheet and its tags",
			Args: func(cmd *cobra.Command, args []string) error {
				if len(args) != 1 || len(opts.tags) != 0 {
					return errors.New("drop requires exactly one sheet UUID and does not accept tags or CSV options")
				}
				return nil
			},
			RunE: func(cmd *cobra.Command, args []string) error {
				path, err := opts.databasePath()
				if err != nil {
					return err
				}
				db, err := store.Open(path)
				if err != nil {
					return err
				}
				defer db.Close()
				if err := db.Drop(args[0]); err != nil {
					return err
				}
				_, err = fmt.Fprintln(cmd.OutOrStdout(), "Dropped", args[0])
				return err
			},
		},
	)
	return root
}

func listValues(cmd *cobra.Command, opts options, query func(*store.DB) ([]string, error)) error {
	path, err := opts.databasePath()
	if err != nil {
		return err
	}
	db, err := store.Open(path)
	if err != nil {
		return err
	}
	defer db.Close()
	values, err := query(db)
	if err != nil {
		return err
	}
	for _, value := range values {
		if _, err := fmt.Fprintln(cmd.OutOrStdout(), value); err != nil {
			return err
		}
	}
	return nil
}

func importCSV(cmd *cobra.Command, filename string, opts options) error {
	delimiter, err := strconv.Unquote("'" + opts.delimiter + "'")
	if err != nil || len([]rune(delimiter)) != 1 {
		return fmt.Errorf("invalid CSV delimiter %q", opts.delimiter)
	}
	if opts.preRead < 1 {
		return fmt.Errorf("invalid value %q for --preread", strconv.Itoa(opts.preRead))
	}
	if opts.skip < 0 {
		return fmt.Errorf("invalid value %q for --skip", strconv.Itoa(opts.skip))
	}
	csvOpts := store.CSVOptions{
		Delimiter: []rune(delimiter)[0],
		Header:    opts.header,
		PreRead:   opts.preRead,
		Skip:      opts.skip,
	}
	if cmd.Flags().Changed("null") {
		csvOpts.Null = &opts.null
	}
	path, err := opts.databasePath()
	if err != nil {
		return err
	}
	var input io.Reader = cmd.InOrStdin()
	if filename != "-" {
		file, err := os.Open(filename)
		if err != nil {
			return fmt.Errorf("open CSV: %w", err)
		}
		defer file.Close()
		input = file
	}
	db, err := store.Open(path)
	if err != nil {
		return err
	}
	defer db.Close()
	result, err := db.ImportCSV(input, opts.tags, csvOpts)
	if err != nil {
		return err
	}
	if result.TruncatedRows > 0 {
		if _, err := fmt.Fprintf(cmd.ErrOrStderr(), "warning: %d rows had extra columns truncated; increase --preread to include them\n", result.TruncatedRows); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintln(cmd.OutOrStdout(), "Imported", result.Name)
	return err
}

func (opts options) databasePath() (string, error) {
	if opts.dbPath != "" {
		return opts.dbPath, nil
	}
	return defaultDatabasePath()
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
