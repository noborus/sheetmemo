# stackmemo

`stackmemo` is a Go CLI for displaying tagged sheets stored in a local SQLite
database. Sheet tables use UUIDv7 names, and the `sheet_tags` table associates
each sheet with one or more tags.

## Build

```sh
go build -o stackmemo .
```

## Usage

Initialize a database once:

```sh
stackmemo init
```

Display every sheet that has all specified tags as Markdown tables:

```sh
stackmemo -t work
stackmemo -t work -t urgent
```

At least one tag is required. Tag matching requires a sheet to have every
specified tag. The database defaults to `$STACKMEMO_DB`, then
`$XDG_DATA_HOME/stackmemo/stackmemo.db`, or
`~/.local/share/stackmemo/stackmemo.db` when `XDG_DATA_HOME` is unset. Override
the path for any command with `--db PATH`.

Sheet creation, record insertion, and deletion are not currently supported.
