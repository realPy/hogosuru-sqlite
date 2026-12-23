package main

import (
	"strconv"

	"github.com/realPy/hogosuru-sqlite/internal/sql"
)

// table is a table or a view, with what is shown under it.
type table struct {
	name, kind string // kind: table, view or virtual
	columns    []string
	parts      []part
}

type part struct{ name, detail string }

// entry is a line of the list of tables.
type entry struct {
	key, name, detail, kind string
	table                   string
	open                    bool
}

func readSchema(rows [][]string) []table {
	var list []table
	for _, r := range rows {
		if r[0] == "table" {
			list = append(list, table{name: r[1], kind: r[2]})
			continue
		}
		if len(list) == 0 {
			continue
		}
		t := &list[len(list)-1]
		switch r[0] {
		case "column": // name, type, notnull, default, pk, hidden
			detail := r[2]
			if r[5] != "0" {
				detail += " key"
			}
			if r[3] != "0" && r[5] == "0" {
				detail += " not null"
			}
			t.columns = append(t.columns, r[1])
			t.parts = append(t.parts, part{r[1], detail})
		case "index":
			detail := "index: " + r[3]
			if r[2] == "1" {
				detail = "unique " + detail
			}
			t.parts = append(t.parts, part{r[1], detail})
		case "trigger":
			t.parts = append(t.parts, part{r[1], "trigger"})
		case "broken":
			t.parts = append(t.parts, part{"broken", r[1]})
		}
	}
	return list
}

func entries(tables []table, open map[string]bool) []entry {
	var list []entry
	for _, t := range tables {
		detail := ""
		if t.kind != "table" {
			detail = t.kind
		}
		kind := "table"
		if t.kind == "view" {
			kind = "view"
		}
		list = append(list, entry{key: t.name, name: t.name, detail: detail, kind: kind, table: t.name, open: open[t.name]})
		if open[t.name] {
			for i, p := range t.parts {
				list = append(list, entry{key: t.name + "\x00" + strconv.Itoa(i), name: p.name, detail: p.detail, kind: "part", table: t.name})
			}
		}
	}
	return list
}

func known(tables []table) []sql.Table {
	list := make([]sql.Table, len(tables))
	for i, t := range tables {
		list[i] = sql.Table{Name: t.name, Columns: t.columns}
	}
	return list
}
