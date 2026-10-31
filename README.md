# stackmemo

`stackmemo` is a Go CLI for saving short notes in a local SQLite database. Its
primary workflow is to show the most recently added note, optionally filtered
by tags.

## Build

```sh
go build -o stackmemo .
```

## Usage

Initialize the database once:

```sh
stackmemo init
```

Add a note directly or open the editor named by `$EDITOR` (falling back to
`vi`):

```sh
stackmemo add "Remember this"
stackmemo add -t work -t urgent
```

With no command, show the latest note. Repeating `-t` requires a note to have
all the specified tags:

```sh
stackmemo
stackmemo -t work -t urgent
```

Delete by ID, or omit the ID to delete the latest note:

```sh
stackmemo delete 12
stackmemo delete
```

The database defaults to `$STACKMEMO_DB`, then
`$XDG_DATA_HOME/stackmemo/stackmemo.db`, or
`~/.local/share/stackmemo/stackmemo.db` when `XDG_DATA_HOME` is unset. Override
the path for any command with `--db PATH`.
