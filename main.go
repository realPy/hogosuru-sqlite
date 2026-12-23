// Command hogosuru-sqlite is a page to open, query and edit SQLite databases.
// SQLite runs in a worker of the page (docs/db.js): nothing is sent anywhere.
package main

import (
	"github.com/realPy/hogosuru/v2/core"
	"github.com/realPy/hogosuru/v2/dom"
)

//go:generate go run github.com/realPy/hogosuru/v2/cmd/hogogen

func main() {
	var scope core.Scope // never closed: the page lasts as long as the program
	if err := NewApp().Show(&scope); err != nil {
		println("sqlite:", err.Error())
		dom.Doc().Body().SetTextContent("The page could not start: " + err.Error())
	}
	select {}
}
