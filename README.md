# SQLite editor

A page to open, query and edit SQLite databases. SQLite runs in the browser: there
is no server, and the file goes nowhere.

Written in Go with [hogosuru v2](https://github.com/realPy/hogosuru).

## What it does

- Opens a file, dropped or chosen, or makes an empty database.
- Shows the tables, views, columns, indexes and triggers.
- Runs SQL: the statement at the cursor or the selection (Ctrl+Enter), or
  everything (Ctrl+Shift+Enter). An error puts the cursor at its place. A long
  statement can be stopped without losing the database.
- Suggests tables, columns and keywords (Tab takes the first one), and keeps the
  last 60 texts run.
- Shows tables of any length: only the visible rows are drawn. Tables can be
  sorted and filtered.
- Changes a value (double click, or Enter), adds and deletes rows.
- Downloads the database, and exports a table or a result in CSV or JSON.

## Limits

- The file opened is never changed: the page works on a copy in memory, to be
  downloaded. Closing the page loses what was not; the browser asks before.
- The whole database is in memory, so its size is limited by the browser.
- A database in WAL mode may have recent changes in a `-wal` file next to it. The
  page cannot see them, and says so: run `PRAGMA wal_checkpoint(TRUNCATE)` with
  the program using it first.
- The result of a query stops at 500,000 rows, and at 400 columns. Tables have no
  limit of rows.
- Results of queries and views are read only, and blobs can be saved, not
  changed.
- The text of the editor and the history stay in the `localStorage` of the
  browser. The databases are not kept.

## Files

- `docs/`: the page, to be served as it is, by GitHub Pages for example.
- `docs/db.js`: the worker holding the database, with the official build of SQLite
  3.55.0 for WebAssembly (`sqlite3.js`, `sqlite3.wasm`, under its own license).
- `app.go` links the page, `client.go` talks to the worker, `grid.go` shows the
  rows, `editor.go` is where SQL is written. The editor is made for this page, and
  used by a few methods only: another one can take its place.
- `internal/sql` cuts SQL in tokens and statements, and finds the suggestions.

## Build

```sh
./run.sh                                 # builds with Go, opens it in Chrome with hogorun
./build.sh                               # docs/app.wasm, with TinyGo or else Go
python3 -m http.server -d docs           # then http://localhost:8000
go test ./internal/... ./e2e             # e2e needs Chrome
```

`e2e/fixture.sh` makes the database of the tests again, with `sqlite3`.

## Preview

https://realpy.github.io/hogosuru-sqlite/index.html