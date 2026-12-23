package main

import (
	"unicode/utf8"

	"github.com/realPy/hogosuru-sqlite/internal/sql"
	"github.com/realPy/hogosuru/v2/core"
	"github.com/realPy/hogosuru/v2/dom"
	"github.com/realPy/hogosuru/v2/signal"
	"github.com/realPy/hogosuru/v2/ui"
)

// Editor is where SQL is written: a field of the browser, transparent, over its
// text colored. The rest of the program only uses its methods, and could use
// another editor.
type Editor struct {
	Colors dom.HTMLPreElement      `hogosuru:"#colors"`
	Field  dom.HTMLTextAreaElement `hogosuru:"#sql" on:"input:changed,keydown:key,blur:left"`
	List   dom.HTMLUListElement    `hogosuru:"#suggestions"`

	// Tables are the names to suggest.
	Tables func() []sql.Table
	// OnRun is called by the keyboard.
	OnRun    func(all bool)
	OnChange func(text string)

	text        *signal.Signal[string]
	suggestions *signal.Signal[[]sql.Suggestion]
	from        int // where they go
}

// colored is a token, designated by its rank.
type colored struct {
	sql.Token
	n int
}

const maxColored = 50000 // bytes: more stays in one color

func (e *Editor) Mount(c *ui.Context) error {
	e.text = signal.New("")
	e.suggestions = signal.NewFunc[[]sql.Suggestion](nil, nil)
	colors := ui.NewList[colored, int](`<span $><!--$--></span>`)
	colors.Attr(0, "class", func(t colored) string { return string(t.Kind) })
	colors.Text(1, func(t colored) string { return t.Text })
	if err := colors.Mount(c, e.Colors, func(t colored) int { return t.n }, func() []colored {
		s := e.text.Get()
		tokens := []sql.Token{{Text: s}}
		if len(s) <= maxColored {
			tokens = sql.Tokens(s)
		}
		// Without it, a last empty line would have no height.
		tokens = append(tokens, sql.Token{Text: "\n"})
		list := make([]colored, len(tokens))
		for i, t := range tokens {
			list[i] = colored{t, i}
		}
		return list
	}); err != nil {
		return err
	}
	chips := ui.NewList[sql.Suggestion, string](`<li><button $ type="button" tabindex="-1"><!--$--></button></li>`)
	chips.Attr(0, "class", func(s sql.Suggestion) string { return s.Kind })
	chips.Text(1, func(s sql.Suggestion) string { return s.Text })
	// Before the field loses the focus.
	chips.On(0, "pointerdown", func(s sql.Suggestion, ev dom.Event) {
		ev.PreventDefault()
		e.accept(s)
	})
	return chips.Mount(c, e.List, func(s sql.Suggestion) string { return s.Text }, e.suggestions.Get)
}

func (e *Editor) Text() string { return e.Field.Value() }

// SetText replaces everything.
func (e *Editor) SetText(s string) {
	e.Field.SetValue(s)
	e.text.Set(s)
	e.suggestions.Set(nil)
	e.OnChange(s)
}

// Focus gives the keyboard to the editor, with the cursor at a position in bytes.
func (e *Editor) Focus(at int) {
	n := utf16(e.Text()[:at])
	e.Field.Focus()
	e.Field.SetSelectionRange(n, n)
}

// Current returns what to run: the selection, or the statement at the cursor.
func (e *Editor) Current() (text string, at int) {
	s := e.Text()
	from, to := e.selection(s)
	if from == to {
		from, to = sql.Statement(s, from)
	}
	return s[from:to], from
}

func (e *Editor) selection(s string) (from, to int) {
	return bytesOf(s, e.position(nStart)), bytesOf(s, e.position(nEnd))
}

var (
	nStart = core.N("selectionStart")
	nEnd   = core.N("selectionEnd")
	nExec  = core.N("execCommand")
)

func (e *Editor) position(n *core.Name) int {
	i, _ := e.Field.Ref.GetInt(n)
	return i
}

func (e *Editor) changed(dom.InputEvent) {
	s := e.Text()
	e.text.Set(s)
	e.OnChange(s)
	from, to := e.selection(s)
	var list []sql.Suggestion
	if from == to {
		e.from, list = sql.Suggest(s, from, e.Tables())
	}
	e.suggestions.Set(list)
}

func (e *Editor) left(dom.FocusEvent) { e.suggestions.Set(nil) }

func (e *Editor) key(k dom.KeyboardEvent) {
	list := e.suggestions.Peek()
	switch {
	case k.Key() == "Enter" && (k.CtrlKey() || k.MetaKey()):
		k.PreventDefault()
		e.OnRun(k.ShiftKey())
	case k.Key() == "Tab" && len(list) > 0 && !k.ShiftKey():
		k.PreventDefault()
		e.accept(list[0])
	case k.Key() == "Escape" || k.Key() == "ArrowLeft" || k.Key() == "ArrowRight" || k.Key() == "ArrowUp" || k.Key() == "ArrowDown":
		e.suggestions.Set(nil)
	}
}

func (e *Editor) accept(x sql.Suggestion) {
	s := e.Text()
	_, to := e.selection(s)
	from := e.from
	if from > to {
		return
	}
	e.Field.SetSelectionRange(utf16(s[:from]), utf16(s[:to]))
	// Obsolete, but the only way that the browser can undo.
	if ok, err := dom.Doc().Ref.CallBool(nExec, core.String("insertText"), core.Bool(false), core.String(x.Text)); err != nil || !ok {
		e.Field.SetRangeText(x.Text)
		end := utf16(s[:from] + x.Text)
		e.Field.SetSelectionRange(end, end)
		e.text.Set(e.Text())
		e.OnChange(e.Text())
	}
	e.suggestions.Set(nil)
}

// The browser counts in UTF-16 units, and Go in bytes.
func utf16(s string) int {
	n := 0
	for _, r := range s {
		n++
		if r > 0xffff {
			n++
		}
	}
	return n
}

func bytesOf(s string, units int) int {
	i := 0
	for i < len(s) && units > 0 {
		r, size := utf8.DecodeRuneInString(s[i:])
		units--
		if r > 0xffff {
			units--
		}
		i += size
	}
	return i
}
