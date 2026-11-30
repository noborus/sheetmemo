# sheetmemo

`sheetmemo` is a Go CLI for displaying tagged sheets stored in a local SQLite
database. Sheet tables use UUIDv7 names, and the `sheet_tags` table associates
each sheet with one or more tags.

## Build

```sh
go build -o sheetmemo .
```

## Usage

Initialize a database once:

```sh
sheetmemo init
```

Display every sheet that has all specified tags as Markdown tables:

```sh
sheetmemo -t work
sheetmemo -t work -t urgent
```

Sheet output is passed to the command in `$PAGER` when it is set (including
when output is redirected). `$PAGER` is interpreted by `sh`, so it can include
arguments. If `$PAGER` is unset or empty, output is written directly. Use
`--no-pager` to bypass the pager:

```sh
sheetmemo --no-pager -t work
```

Import a CSV file as a new sheet (after initializing the database):

```sh
sheetmemo import -t work data.csv
sheetmemo import -t work -t urgent -ih data.csv
cat data.csv | sheetmemo import -t work -
```

The command prints the new sheet's UUIDv7 name. At least one tag is required.
As in trdsql, CSV fields are stored as text, the default column names are
`c1`, `c2`, etc., and `-ih` uses the first record as column names (empty
names become `c1`, `c2`, etc.). Input options:

* `-id DELIMITER`: field delimiter (default `,`; `\t` denotes a tab).
* `-is N`: skip N CSV records before reading the header or data.
* `-ir N`: preread N records to determine the column count (default 1,
  including the header when `-ih` is used). Short rows are padded with
  SQL NULL; extra fields after the preread window are discarded with a
  warning. Increase `-ir` to include wider rows.
* `-inull VALUE`: convert matching fields to SQL NULL, including empty
  fields when the value is `""`. By default empty fields remain empty strings.

Each import is atomic: a failed import leaves no sheet or tags behind.

Permanently delete a sheet and all its tags by its UUIDv7 name:

```sh
sheetmemo drop 0192f0a0-7c00-7000-8000-000000000001
```

The UUID is printed when importing and shown in sheet headings. Deletion is
atomic; an invalid or unknown UUID produces an error.

At least one tag is required. Tag matching requires a sheet to have every
specified tag. The database defaults to `$SHEETMEMO_DB`, then
`$XDG_DATA_HOME/sheetmemo/sheetmemo.db`, or
`~/.local/share/sheetmemo/sheetmemo.db` when `XDG_DATA_HOME` is unset. Override
the path for any command with `--db PATH`.

The previous `STACKMEMO_DB` setting and default database location are not
automatically used. To keep using an existing database, pass its path with
`--db` or set `SHEETMEMO_DB` to that path.

Individual record editing and deletion are not currently supported.
