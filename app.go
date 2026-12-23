package main

import (
	"strconv"
	"strings"
	"time"

	"github.com/realPy/hogosuru-sqlite/internal/sql"
	"github.com/realPy/hogosuru-sqlite/internal/wire"
	"github.com/realPy/hogosuru/v2/core"
	"github.com/realPy/hogosuru/v2/dom"
	"github.com/realPy/hogosuru/v2/signal"
	"github.com/realPy/hogosuru/v2/ui"
)

// App links index.html to the database.
type App struct {
	Phase    *signal.Signal[string] `hogosuru:"#app" attr:"data-phase"` // starting, welcome or open
	Kind     *signal.Memo[string]   `hogosuru:"#app" attr:"data-source"`
	Editable *signal.Memo[string]   `hogosuru:"#app" attr:"data-editable"`
	Working  *signal.Memo[string]   `hogosuru:"#app" attr:"data-busy"`
	Dragging *signal.Signal[string] `hogosuru:"#app" attr:"data-dragging"`
	Menu     *signal.Signal[string] `hogosuru:"#app" attr:"data-menu"`

	Name     *signal.Signal[string] `hogosuru:"#name"`
	State    *signal.Memo[string]   `hogosuru:"#state"`
	MenuBtn  dom.HTMLButtonElement  `hogosuru:"#menu" on:"click:ToggleMenu"`
	NewBtn   dom.HTMLButtonElement  `hogosuru:"#new" on:"click:New"`
	OpenBtn  dom.HTMLButtonElement  `hogosuru:"#open" on:"click:Choose"`
	Open2Btn dom.HTMLButtonElement  `hogosuru:"#open2" on:"click:Choose"`
	Sample   dom.HTMLButtonElement  `hogosuru:"#sample" on:"click:OpenSample"`
	SaveBtn  dom.HTMLButtonElement  `hogosuru:"#save" on:"click:Save"`
	File     dom.HTMLInputElement   `hogosuru:"#file" on:"change:Chosen"`

	Tables   dom.HTMLUListElement `hogosuru:"#tables"`
	HasTable *signal.Memo[bool]   `hogosuru:"#notables" prop:"hidden"`

	Editor   Editor                `hogosuru:"#query"`
	RunBtn   dom.HTMLButtonElement `hogosuru:"#run" on:"click:RunCurrent"`
	RunAll   dom.HTMLButtonElement `hogosuru:"#runall" on:"click:RunEverything"`
	StopBtn  dom.HTMLButtonElement `hogosuru:"#stop" on:"click:Stop"`
	HistBtn  dom.HTMLButtonElement `hogosuru:"#history" on:"click:ShowHistory"`
	Blocked  *signal.Memo[bool]    `hogosuru:"#run" prop:"disabled"`
	Blocked2 *signal.Memo[bool]    `hogosuru:"#runall" prop:"disabled"`

	Title     *signal.Memo[string]   `hogosuru:"#title"`
	Message   *signal.Signal[string] `hogosuru:"#message"`
	Failed    *signal.Signal[string] `hogosuru:"#message" attr:"class"`
	Filter    dom.HTMLInputElement   `hogosuru:"#filter" on:"input:Filtered"`
	AddBtn    dom.HTMLButtonElement  `hogosuru:"#add" on:"click:ShowInsert"`
	DeleteBtn dom.HTMLButtonElement  `hogosuru:"#delete" on:"click:Delete"`
	DelText   *signal.Memo[string]   `hogosuru:"#delete"`
	NoRow     *signal.Memo[bool]     `hogosuru:"#delete" prop:"disabled"`
	Structure dom.HTMLButtonElement  `hogosuru:"#structure" on:"click:ShowStructure"`
	CSV       dom.HTMLButtonElement  `hogosuru:"#csv" on:"click:ExportCSV"`
	JSON      dom.HTMLButtonElement  `hogosuru:"#json" on:"click:ExportJSON"`
	GridHost  dom.HTMLDivElement     `hogosuru:"#grid"`

	Cell      dom.HTMLDialogElement   `hogosuru:"#cell"`
	CellForm  dom.HTMLFormElement     `hogosuru:"#cellform" on:"submit:SetCell"`
	CellTitle *signal.Signal[string]  `hogosuru:"#cell-title"`
	Value     dom.HTMLTextAreaElement `hogosuru:"#value" on:"input:ValueTyped,keydown:ValueKey"`
	IsNull    dom.HTMLInputElement    `hogosuru:"#isnull"`
	NullLabel dom.HTMLLabelElement    `hogosuru:"#nulllabel"`
	CellError *signal.Signal[string]  `hogosuru:"#cellerror"`
	SaveBlob  dom.HTMLButtonElement   `hogosuru:"#saveblob" on:"click:DownloadBlob"`
	CloseCell dom.HTMLButtonElement   `hogosuru:"#closecell" on:"click:HideCell"`
	SetBtn    dom.HTMLButtonElement   `hogosuru:"#setcell"`

	Insert      dom.HTMLDialogElement  `hogosuru:"#insert"`
	InsertForm  dom.HTMLFormElement    `hogosuru:"#insertform" on:"submit:AddRow"`
	Fields      dom.HTMLUListElement   `hogosuru:"#fields"`
	InsertError *signal.Signal[string] `hogosuru:"#inserterror"`
	CloseInsert dom.HTMLButtonElement  `hogosuru:"#closeinsert" on:"click:HideInsert"`

	Text      dom.HTMLDialogElement  `hogosuru:"#text"`
	TextTitle *signal.Signal[string] `hogosuru:"#text-title"`
	TextBody  *signal.Signal[string] `hogosuru:"#textbody"`
	TextHide  *signal.Memo[bool]     `hogosuru:"#textbody" prop:"hidden"`
	Past      dom.HTMLUListElement   `hogosuru:"#past"`

	db          *Client
	tables      *signal.Signal[[]table]
	open        *signal.Signal[map[string]bool]
	src         *signal.Signal[*source]
	picked      *signal.Signal[place]
	busy        *signal.Signal[int] // calls running
	modified    *signal.Signal[bool]
	transaction *signal.Signal[bool]
	sure        *signal.Signal[place] // the row whose deletion waits for a second click
	past        *signal.Signal[[]string]
	inserting   *signal.Signal[[]column]
	typed       map[string]string
	editing     place
	blob        core.Ref
	filtering   int
	grid        *Grid
}

var nowhere = place{-1, 0}

func NewApp() *App {
	a := &App{
		Phase: signal.New("starting"), Dragging: signal.New("false"), Menu: signal.New("false"),
		Name: signal.New("SQLite editor"), Message: signal.New(""), Failed: signal.New(""),
		CellTitle: signal.New(""), CellError: signal.New(""), InsertError: signal.New(""), TextTitle: signal.New(""), TextBody: signal.New(""),
		tables: signal.NewFunc[[]table](nil, nil), open: signal.NewFunc(map[string]bool{}, nil),
		src: signal.NewFunc[*source](nil, nil), picked: signal.New(nowhere), sure: signal.New(nowhere),
		busy: signal.New(0), modified: signal.New(false), transaction: signal.New(false),
		past: signal.NewFunc[[]string](nil, nil), inserting: signal.NewFunc[[]column](nil, nil), typed: map[string]string{},
	}
	a.Kind = signal.Computed(func() string {
		switch s := a.src.Get(); {
		case s == nil:
			return "none"
		case s.table == "":
			return "query"
		}
		return "table"
	})
	a.Editable = signal.Computed(func() string {
		s := a.src.Get()
		return strconv.FormatBool(s != nil && s.editable)
	})
	a.Working = signal.Computed(func() string { return strconv.FormatBool(a.busy.Get() > 0) })
	a.Blocked = signal.Computed(func() bool { return a.busy.Get() > 0 })
	a.Blocked2 = signal.Computed(func() bool { return a.busy.Get() > 0 })
	a.State = signal.Computed(func() string {
		switch {
		case a.transaction.Get():
			return "Transaction open"
		case a.modified.Get():
			return "Modified, not downloaded"
		}
		return ""
	})
	a.HasTable = signal.Computed(func() bool { return len(a.tables.Get()) > 0 })
	a.Title = signal.Computed(func() string {
		if s := a.src.Get(); s != nil && s.table != "" {
			return s.table
		}
		return ""
	})
	a.NoRow = signal.Computed(func() bool { return a.picked.Get().row < 0 })
	a.DelText = signal.Computed(func() string {
		if s := a.sure.Get(); s.row >= 0 {
			return "Delete row " + strconv.Itoa(s.row+1) + "?"
		}
		return "Delete row"
	})
	a.TextHide = signal.Computed(func() bool { return a.TextBody.Get() == "" })
	return a
}

const (
	keyDraft   = "sql"
	keyHistory = "history"
	maxHistory = 60
)

func stored(key string) string {
	s, err := dom.Win().LocalStorage()
	if err != nil {
		return ""
	}
	v, _, _ := s.GetItem(key)
	return v
}

func store(key, value string) {
	if s, err := dom.Win().LocalStorage(); err == nil {
		s.SetItem(key, value)
	}
}

// Show links the page.
func (a *App) Show(sc *core.Scope) (err error) {
	if err := a.Bind(sc, dom.Doc()); err != nil {
		return err
	}
	if a.db, err = NewClient(func(s string) { a.fail(s) }); err != nil {
		return err
	}
	a.Editor.Tables = func() []sql.Table { return known(a.tables.Peek()) }
	a.Editor.OnRun = func(all bool) { a.run(all) }
	a.Editor.OnChange = func(s string) { store(keyDraft, s) }
	if rows := wire.Rows(stored(keyHistory)); len(rows) > 0 {
		a.past.Set(rows[0])
	}
	sc.Defer(dom.Win().OnBeforeUnload(func(e dom.BeforeUnloadEvent) {
		if a.modified.Peek() {
			e.PreventDefault()
			e.SetReturnValue("1") // for the older browsers
		}
	}).Stop)
	sc.Defer(dom.Win().OnDragOver(func(e dom.DragEvent) {
		e.PreventDefault()
		a.Dragging.Set("true")
	}).Stop)
	sc.Defer(dom.Win().OnDragLeave(func(dom.DragEvent) { a.Dragging.Set("false") }).Stop)
	sc.Defer(dom.Win().OnDrop(func(e dom.DragEvent) {
		e.PreventDefault()
		a.Dragging.Set("false")
		if d := e.DataTransfer(); !d.IsNull() {
			a.openFirst(d.Files())
		}
	}).Stop)
	if err := ui.Run(a.Editor.Colors, ui.Func(a.lists)); err != nil {
		return err
	}
	if s := stored(keyDraft); s != "" {
		a.Editor.SetText(s)
	}
	a.Phase.Set("welcome")
	return nil
}

func (a *App) lists(c *ui.Context) error {
	if err := a.Editor.Mount(c); err != nil {
		return err
	}
	c.Effect(func() {
		title := a.Name.Get()
		if a.modified.Get() {
			title = "• " + title
		}
		dom.Doc().SetTitle(title)
	})
	c.Effect(func() { // choosing another row cancels a deletion
		if a.picked.Get().row != a.sure.Peek().row {
			a.sure.Set(nowhere)
		}
	})

	tables := ui.NewList[entry, string](`<li $><button $ type="button" class="fold"><!--$--></button><button $ type="button" class="entry"><span><!--$--></span><span><!--$--></span></button></li>`)
	tables.Attr(0, "class", func(e entry) string {
		if s := a.src.Get(); e.kind != "part" && s != nil && s.table == e.table {
			return e.kind + " current"
		}
		return e.kind
	})
	tables.Attr(1, "aria-label", func(e entry) string { return "Columns of " + e.name })
	tables.Attr(1, "aria-expanded", func(e entry) string { return strconv.FormatBool(e.open) })
	tables.Text(2, func(e entry) string {
		if e.open {
			return "▾"
		}
		return "▸"
	})
	tables.On(1, "click", func(e entry, _ dom.Event) {
		a.open.Update(func(m map[string]bool) map[string]bool { m[e.table] = !m[e.table]; return m })
	})
	tables.Attr(3, "title", func(e entry) string { return e.detail })
	tables.Text(4, func(e entry) string { return e.name })
	tables.Text(5, func(e entry) string { return e.detail })
	tables.On(3, "click", func(e entry, _ dom.Event) {
		a.Menu.Set("false")
		a.Filter.SetValue("")
		go a.browse(source{table: e.table}, false)
	})
	if err := tables.Mount(c, a.Tables, func(e entry) string { return e.key }, func() []entry { return entries(a.tables.Get(), a.open.Get()) }); err != nil {
		return err
	}

	fields := ui.NewList[column, string](`<li><label><span><!--$--></span><input $ autocomplete="off" spellcheck="false"></label></li>`)
	fields.Text(0, func(x column) string { return strings.TrimSpace(x.name + "  " + x.kind) })
	fields.Attr(1, "placeholder", func(x column) string {
		switch {
		case x.value != "":
			return "by default: " + x.value
		case x.key && strings.EqualFold(x.kind, "INTEGER"):
			return "automatic"
		case x.notNull:
			return "required"
		}
		return "NULL"
	})
	fields.On(1, "input", func(x column, e dom.Event) {
		if in, ok := dom.As[dom.HTMLInputElement](e.Target()); ok {
			a.typed[x.name] = in.Value()
		}
	})
	if err := fields.Mount(c, a.Fields, func(x column) string { return x.name }, a.inserting.Get); err != nil {
		return err
	}

	past := ui.NewList[string, string](`<li><button $ type="button"><!--$--></button></li>`)
	past.Text(1, func(s string) string { return strings.Join(strings.Fields(s), " ") })
	past.On(0, "click", func(s string, _ dom.Event) {
		a.Text.Close()
		old := strings.TrimRight(a.Editor.Text(), " \n")
		if old != "" {
			if !strings.HasSuffix(old, ";") {
				old += ";"
			}
			old += "\n\n"
		}
		a.Editor.SetText(old + s)
		a.Editor.Focus(len(old))
	})
	if err := past.Mount(c, a.Past, func(s string) string { return s }, func() []string {
		if a.TextBody.Get() != "" {
			return nil
		}
		return a.past.Get()
	}); err != nil {
		return err
	}

	// A new grid for new columns only: the place is kept when a table is read
	// again.
	shape := signal.Computed(func() string {
		s := a.src.Get()
		if s == nil {
			return ""
		}
		b := s.table + "\x00"
		for _, x := range s.columns {
			b += x.name + "\x00" + strconv.Itoa(x.width) + "\x00"
		}
		return b
	})
	c.Show(a.GridHost, func() ui.Component {
		if shape.Get() == "" {
			return nil
		}
		var columns []column
		signal.Untrack(func() { columns = a.src.Peek().columns })
		a.grid = &Grid{src: a.src, picked: a.picked, columns: columns, fetch: a.fetch, open: func(p place) { go a.show(p) }, sort: a.sort}
		return a.grid
	})
	return nil
}

func (a *App) say(s string) {
	signal.Batch(func() { a.Failed.Set(""); a.Message.Set(s) })
}

func (a *App) fail(s string) {
	signal.Batch(func() { a.Failed.Set("failed"); a.Message.Set(s) })
}

// status reads whether the database is modified, and in a transaction.
func (a *App) status(fields []string) {
	signal.Batch(func() {
		a.modified.Set(fields[0] == "1")
		a.transaction.Set(fields[1] == "1")
	})
}

// work counts a call, for the button stopping it.
func (a *App) work() func() {
	a.busy.Update(func(n int) int { return n + 1 })
	return func() { a.busy.Update(func(n int) int { return n - 1 }) }
}

func (a *App) schema() {
	r, err := a.db.Call("schema")
	if err != nil {
		a.fail(err.Error())
		return
	}
	a.status(r.rows[0][1:])
	a.tables.Set(readSchema(r.rows))
}

// leave asks before losing what was changed.
func (a *App) leave() bool {
	if !a.modified.Peek() {
		return true
	}
	ok, err := dom.Win().Confirm("The changes made to " + a.Name.Peek() + " were not downloaded. Lose them?")
	return err == nil && ok
}

func (a *App) opened(name string, call func() (answer, error)) {
	defer a.work()()
	a.say("Opening…")
	r, err := call()
	if err != nil {
		a.fail(err.Error())
		return
	}
	signal.Batch(func() {
		a.src.Set(nil)
		a.picked.Set(nowhere)
		a.open.Set(map[string]bool{})
		a.Name.Set(name)
		a.Phase.Set("open")
		a.say("")
	})
	a.Filter.SetValue("")
	a.schema()
	if len(r.rows) > 0 && r.rows[0][0] == "1" {
		a.say("This database was in WAL mode: if there is a “-wal” file next to it, what it holds is not here.")
	} else if list := a.tables.Peek(); len(list) > 0 {
		a.browse(source{table: list[0].name}, false)
	}
}

func (a *App) openFirst(files dom.FileList) {
	f, err := files.Item(0)
	if err != nil || f.IsNull() || !a.leave() {
		return
	}
	name := f.Name()
	r, err := f.Ref.Dup()
	if err != nil {
		return
	}
	go func() {
		defer r.Release()
		a.opened(name, func() (answer, error) { return a.db.Call("open", r.Arg()) })
	}()
}

func (a *App) Choose(dom.PointerEvent) { a.File.Click() }

func (a *App) Chosen(dom.Event) {
	a.openFirst(a.File.Files())
	a.File.SetValue("") // the same file can be chosen again
}

func (a *App) New(dom.PointerEvent) {
	if a.leave() {
		go a.opened("new.db", func() (answer, error) { return a.db.Call("open", core.Null.Arg()) })
	}
}

func (a *App) OpenSample(dom.PointerEvent) {
	go func() {
		a.opened("example.db", func() (answer, error) { return a.db.Call("sample") })
		if a.Editor.Text() == "" {
			a.Editor.SetText("SELECT artist.name, count(*) AS listenings, sum(minutes) AS minutes\nFROM listening\nJOIN album ON album.id = album_id\nJOIN artist ON artist.id = artist_id\nGROUP BY artist.id\nORDER BY minutes DESC;")
		}
	}()
}

func (a *App) ToggleMenu(dom.PointerEvent) {
	a.Menu.Set(strconv.FormatBool(a.Menu.Peek() != "true"))
}

func (a *App) Stop(dom.PointerEvent) { a.db.Stop() }

func (a *App) RunCurrent(dom.PointerEvent)    { a.run(false) }
func (a *App) RunEverything(dom.PointerEvent) { a.run(true) }

func (a *App) run(all bool) {
	text, at := a.Editor.Current()
	if all {
		text, at = a.Editor.Text(), 0
	}
	if strings.TrimSpace(text) == "" || a.busy.Peek() > 0 {
		return
	}
	go a.execute(text, at)
}

func (a *App) execute(text string, at int) {
	defer a.work()()
	a.remember(strings.TrimSpace(text))
	a.say("Running…")
	r, err := a.db.CallLong("run", core.String(text))
	if err != nil {
		message := err.Error()
		if o := offsetOf(err); o >= 0 {
			// The cursor goes there, if the text has not changed.
			i := at + bytesOf(text, o)
			if s := a.Editor.Text(); i <= len(s) && strings.HasPrefix(s[at:], text) {
				message = "Line " + strconv.Itoa(strings.Count(s[:i], "\n")+1) + ": " + message
				a.Editor.Focus(i)
			}
		}
		a.schema() // the statements before it are done
		a.refresh()
		a.fail(message)
		return
	}
	n := func(i int) int { v, _ := strconv.Atoi(r.rows[0][i]); return v }
	a.schema()
	message := ""
	if n(3) >= 0 {
		s := &source{total: n(3), blocks: map[int][][]string{}, asked: map[int]bool{}}
		for i, c := range r.rows[1:] {
			if i == maxColumns {
				message = "the first " + strconv.Itoa(maxColumns) + " columns of "
				break
			}
			s.columns = append(s.columns, column{index: i, name: c[0]})
		}
		if !a.present(s, false) {
			return
		}
		message += plural(n(3), "row")
		if r.rows[0][4] == "1" {
			message = "The first " + message + ", there are more"
		}
	} else {
		a.refresh()
	}
	if c := n(1); c > 0 {
		message = join(message, plural(c, "row")+" changed")
	}
	if n(0) > 1 {
		message = join(message, plural(n(0), "statement"))
	}
	if message == "" {
		message = "Done"
	}
	a.say(message + " · " + r.rows[0][2] + " ms")
}

// refresh reads again the table shown, which may have changed, or be gone.
func (a *App) refresh() {
	s := a.src.Peek()
	if s == nil || s.table == "" {
		return
	}
	for _, t := range a.tables.Peek() {
		if t.name == s.table {
			a.browse(*s, true)
			return
		}
	}
	a.src.Set(nil)
}

func join(a, b string) string {
	if a == "" {
		return b
	}
	return a + " · " + b
}

func plural(n int, what string) string {
	digits := strconv.Itoa(n)
	for i := len(digits) - 3; i > 0; i -= 3 {
		digits = digits[:i] + "\u202f" + digits[i:]
	}
	if n == 1 {
		return digits + " " + what
	}
	return digits + " " + what + "s"
}

// present shows a source, once its first rows are there.
func (a *App) present(s *source, stay bool) bool {
	first, err := a.db.Call("rows", core.Int(0), core.Int(blockRows))
	if err != nil {
		a.fail(err.Error())
		return false
	}
	s.blocks[0], s.asked[0] = first.rows, true
	old := a.src.Peek()
	if stay && old != nil && len(old.columns) == len(s.columns) {
		for i := range s.columns {
			s.columns[i].width = old.columns[i].width
		}
	} else {
		measure(s.columns, first.rows)
	}
	signal.Batch(func() {
		if p := a.picked.Peek(); !stay || p.row >= s.total {
			a.picked.Set(nowhere)
		}
		a.sure.Set(nowhere)
		a.src.Set(s)
	})
	if g := a.grid; !stay && g != nil && g.top.Peek() != 0 {
		g.Scroll.Ref.Set(nScrollTop, core.Int(0))
		g.top.Set(0)
	}
	return true
}

// fetch gets a block of rows for the grid.
func (a *App) fetch(s *source, block int) {
	go func() {
		r, err := a.db.Call("rows", core.Int(block*blockRows), core.Int(blockRows))
		if a.src.Peek() != s {
			return
		}
		if err != nil {
			a.fail(err.Error())
			return
		}
		s.blocks[block] = r.rows
		a.src.Set(s) // the same one, with more
	}()
}

// browse shows a table with the order and the filter of s. stay keeps the place.
func (a *App) browse(s source, stay bool) {
	defer a.work()()
	r, err := a.db.CallLong("browse", core.String(s.table), core.String(s.order), core.String(map[bool]string{true: "1", false: "0"}[s.down]), core.String(s.filter))
	if err != nil {
		a.fail(err.Error())
		return
	}
	next := &source{table: s.table, order: s.order, down: s.down, filter: s.filter, blocks: map[int][][]string{}, asked: map[int]bool{}}
	next.total, _ = strconv.Atoi(r.rows[0][0])
	next.editable = r.rows[0][2] == "1"
	a.status(r.rows[0][3:])
	for i, c := range r.rows[1:] {
		if i < maxColumns {
			next.columns = append(next.columns, column{index: i, name: c[0], kind: c[1], notNull: c[2] == "1", value: c[3], key: c[4] != "0", generated: c[5] == "1"})
		}
	}
	if a.present(next, stay) {
		message := plural(next.total, "row")
		if !next.editable {
			message += " · read only"
		}
		a.say(message)
	}
}

func (a *App) sort(x column) {
	s := *a.src.Peek()
	if s.table == "" {
		return
	}
	switch {
	case s.order != x.name:
		s.order, s.down = x.name, false
	case !s.down:
		s.down = true
	default:
		s.order, s.down = "", false
	}
	go a.browse(s, false)
}

// Filtered waits for the end of the typing.
func (a *App) Filtered(dom.InputEvent) {
	a.filtering++
	now := a.filtering
	time.AfterFunc(250*time.Millisecond, func() {
		s := a.src.Peek()
		if now != a.filtering || s == nil || s.table == "" {
			return
		}
		next := *s
		next.filter = a.Filter.Value()
		a.browse(next, false)
	})
}

// show opens a value.
func (a *App) show(p place) {
	r, err := a.db.Call("cell", core.Int(p.row), core.Int(p.column))
	if err != nil {
		a.fail(err.Error())
		return
	}
	s := a.src.Peek()
	kind, text := r.rows[0][0], r.rows[0][1]
	col := s.columns[p.column]
	a.blob.Release()
	a.blob = r.value
	a.editing = p
	title := col.name + " · row " + strconv.Itoa(p.row+1)
	if kind == "b" {
		title += " · " + r.rows[0][2] + " bytes, in hexadecimal"
	}
	editable := s.editable && !col.generated && kind != "b"
	signal.Batch(func() { a.CellTitle.Set(title); a.CellError.Set("") })
	a.Value.SetValue(text)
	a.Value.SetReadOnly(!editable)
	a.IsNull.SetChecked(kind == "n")
	a.IsNull.SetDisabled(!editable)
	a.NullLabel.SetHidden(!editable && kind != "n")
	a.SetBtn.SetHidden(!editable)
	a.SaveBlob.SetHidden(kind != "b")
	a.Cell.ShowModal()
	a.Value.Focus()
	a.Value.Select()
}

func (a *App) ValueTyped(dom.InputEvent) { a.IsNull.SetChecked(false) }

// ValueKey saves with Enter; Shift+Enter adds a line.
func (a *App) ValueKey(k dom.KeyboardEvent) {
	if k.Key() == "Enter" && !k.ShiftKey() && !k.IsComposing() {
		k.PreventDefault()
		if !a.SetBtn.Hidden() {
			a.setCell()
		}
	}
}

func (a *App) SetCell(e dom.SubmitEvent) {
	e.PreventDefault()
	a.setCell()
}

func (a *App) setCell() {
	p := a.editing
	args := []core.Arg{core.Int(p.row), core.Int(p.column), core.Bool(a.IsNull.Checked()), core.String(a.Value.Value())}
	go func() {
		if _, err := a.db.Call("set", args...); err != nil {
			a.CellError.Set(err.Error())
			return
		}
		a.HideCell(dom.PointerEvent{})
		a.browse(*a.src.Peek(), true)
	}()
}

func (a *App) HideCell(dom.PointerEvent) {
	a.Cell.Close()
	a.refocus()
}

func (a *App) refocus() {
	if a.grid != nil {
		a.grid.Scroll.Focus()
	}
}

func (a *App) DownloadBlob(dom.PointerEvent) {
	download(a.blob, a.src.Peek().columns[a.editing.column].name+".bin")
}

func (a *App) ShowInsert(dom.PointerEvent) {
	var list []column
	for _, x := range a.src.Peek().columns {
		if !x.generated {
			list = append(list, x)
		}
	}
	clear(a.typed)
	signal.Batch(func() {
		a.inserting.Set(nil) // new fields, empty
		a.InsertError.Set("")
	})
	a.inserting.Set(list)
	a.Insert.ShowModal()
}

func (a *App) HideInsert(dom.PointerEvent) { a.Insert.Close() }

func (a *App) AddRow(e dom.SubmitEvent) {
	e.PreventDefault()
	var args []core.Arg
	for _, x := range a.inserting.Peek() {
		if v := a.typed[x.name]; v != "" {
			args = append(args, core.String(x.name), core.Bool(false), core.String(v))
		}
	}
	go func() {
		if _, err := a.db.Call("insert", args...); err != nil {
			a.InsertError.Set(err.Error())
			return
		}
		a.Insert.Close()
		a.browse(*a.src.Peek(), true)
	}()
}

// Delete deletes the row chosen, after a second click.
func (a *App) Delete(dom.PointerEvent) {
	p := a.picked.Peek()
	if p.row < 0 {
		return
	}
	if a.sure.Peek().row != p.row {
		a.sure.Set(p)
		return
	}
	a.sure.Set(nowhere)
	go func() {
		if _, err := a.db.Call("remove", core.Int(p.row)); err != nil {
			a.fail(err.Error())
			return
		}
		a.browse(*a.src.Peek(), true)
	}()
}

func (a *App) ShowStructure(dom.PointerEvent) {
	name := a.src.Peek().table
	go func() {
		r, err := a.db.Call("definition", core.String(name))
		if err != nil {
			a.fail(err.Error())
			return
		}
		signal.Batch(func() { a.TextTitle.Set(name); a.TextBody.Set(r.rows[0][0]) })
		a.Text.ShowModal()
	}()
}

func (a *App) ShowHistory(dom.PointerEvent) {
	title := "History"
	if len(a.past.Peek()) == 0 {
		title = "Nothing was run yet"
	}
	signal.Batch(func() { a.TextTitle.Set(title); a.TextBody.Set("") })
	a.Text.ShowModal()
}

func (a *App) remember(text string) {
	list := []string{text}
	for _, s := range a.past.Peek() {
		if s != text && len(list) < maxHistory {
			list = append(list, s)
		}
	}
	a.past.Set(list)
	store(keyHistory, wire.Join(list))
}

func (a *App) Save(dom.PointerEvent) {
	go func() {
		r, err := a.db.Call("save")
		if err != nil {
			a.fail(err.Error())
			return
		}
		download(r.value, a.Name.Peek())
		r.value.Release()
		if r, err = a.db.Call("saved"); err == nil {
			a.status(r.rows[0])
		}
	}()
}

func (a *App) ExportCSV(dom.PointerEvent)  { a.export("csv") }
func (a *App) ExportJSON(dom.PointerEvent) { a.export("json") }

func (a *App) export(format string) {
	name := a.src.Peek().table
	if name == "" {
		name = "result"
	}
	go func() {
		defer a.work()()
		r, err := a.db.Call("export", core.String(format))
		if err != nil {
			a.fail(err.Error())
			return
		}
		download(r.value, name+"."+format)
		r.value.Release()
	}()
}

func download(blob core.Ref, name string) {
	url, err := dom.URLCreateObjectURL(blob.Arg())
	if err != nil {
		return
	}
	link := dom.NewA()
	defer link.Release()
	link.SetHref(url)
	link.SetDownload(name)
	link.Click()
	// The browser reads it a little later.
	time.AfterFunc(time.Minute, func() { dom.URLRevokeObjectURL(url) })
}
