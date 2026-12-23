package main

import (
	"strconv"
	"strings"

	"github.com/realPy/hogosuru/v2/core"
	"github.com/realPy/hogosuru/v2/dom"
	"github.com/realPy/hogosuru/v2/signal"
	"github.com/realPy/hogosuru/v2/ui"
)

// source is what the grid shows. Its rows stay in the worker, and come by blocks
// when they are near of the screen.
type source struct {
	table    string // empty for the result of a query
	columns  []column
	total    int
	editable bool
	order    string
	down     bool
	filter   string
	blocks   map[int][][]string
	asked    map[int]bool
}

type column struct {
	index        int
	name, kind   string
	notNull, key bool
	value        string // by default
	generated    bool
	width        int
}

type gridRow struct {
	slot, index int
	cells       []string // nil until received
}

type place struct{ row, column int }

const (
	rowHeight   = 28
	blockRows   = 100
	margin      = 8          // rows drawn out of the screen
	maxHeight   = 10_000_000 // pixels: browsers refuse much more
	maxColumns  = 400
	numberWidth = 64
)

// Grid shows a source. It is made again when the columns change, not the rows.
type Grid struct {
	Scroll dom.HTMLDivElement            `hogosuru:".scroll" on:"scroll:scrolled,keydown:key"`
	Space  dom.HTMLDivElement            `hogosuru:".space"`
	Table  dom.HTMLTableElement          `hogosuru:"table"`
	Cols   dom.HTMLElement               `hogosuru:"colgroup"`
	Head   dom.HTMLTableRowElement       `hogosuru:"thead tr"`
	Body   []dom.HTMLTableSectionElement `hogosuru:"[]:body"`

	src     *signal.Signal[*source]
	picked  *signal.Signal[place]
	columns []column
	fetch   func(s *source, block int)
	open    func(place)
	sort    func(column)

	top, height *signal.Signal[int]
}

const gridHTML = `<div class="frame"><div class="scroll" tabindex="0"><div class="space"></div><table><colgroup></colgroup><thead><tr></tr></thead><tbody></tbody></table></div></div>`

func (g *Grid) Mount(c *ui.Context) error {
	g.top, g.height = signal.New(0), signal.New(0)
	if err := c.Render(gridHTML, g); err != nil {
		return err
	}
	watch, err := dom.NewResizeObserver(func([]dom.ResizeObserverEntry, dom.ResizeObserver) { g.height.Set(g.Scroll.ClientHeight()) })
	if err != nil {
		return err
	}
	watch.Observe(g.Scroll)
	c.Defer(func() {
		watch.Disconnect()
		watch.Release()
	})
	g.height.Set(g.Scroll.ClientHeight())

	width := numberWidth
	for _, x := range g.columns {
		width += x.width
	}
	g.Table.SetAttribute("width", strconv.Itoa(width))
	list := append([]column{{index: -1, width: numberWidth}}, g.columns...)
	cols := ui.NewList[column, int](`<col $>`)
	cols.Attr(0, "width", func(x column) string { return strconv.Itoa(x.width) })
	if err := cols.Mount(c, g.Cols, func(x column) int { return x.index }, func() []column { return list }); err != nil {
		return err
	}
	heads := ui.NewList[column, int](`<th scope="col"><button $ type="button"><!--$--></button></th>`)
	heads.Attr(0, "title", func(x column) string { return x.kind })
	heads.Text(1, func(x column) string {
		s := g.src.Get()
		if x.index < 0 || s.order != x.name || s.table == "" {
			return x.name
		}
		if s.down {
			return "↓ " + x.name
		}
		return "↑ " + x.name
	})
	heads.On(0, "click", func(x column, _ dom.Event) {
		if x.index >= 0 {
			g.sort(x)
		}
	})
	if err := heads.Mount(c, g.Head, func(x column) int { return x.index }, func() []column { return list }); err != nil {
		return err
	}

	// Only the number of columns is put in the HTML.
	rows := ui.NewList[gridRow, int](`<tr $><th scope="row"><!--$--></th>` + strings.Repeat(`<td $><!--$--></td>`, len(g.columns)) + `</tr>`)
	rows.Attr(0, "class", func(r gridRow) string {
		if g.picked.Get().row == r.index {
			return "current"
		}
		return ""
	})
	rows.Text(1, func(r gridRow) string { return strconv.Itoa(r.index + 1) })
	for i := range g.columns {
		cell := func(r gridRow) string {
			if i < len(r.cells) {
				return r.cells[i]
			}
			return " "
		}
		rows.Attr(2+2*i, "class", func(r gridRow) string {
			kind := cell(r)[:1]
			if g.picked.Get() == (place{r.index, i}) {
				return kind + " picked"
			}
			return kind
		})
		rows.Text(3+2*i, func(r gridRow) string { return cell(r)[1:] })
		rows.On(2+2*i, "click", func(r gridRow, _ dom.Event) { g.picked.Set(place{r.index, i}) })
		rows.On(2+2*i, "dblclick", func(r gridRow, _ dom.Event) { g.open(place{r.index, i}) })
	}
	c.Effect(func() {
		g.Space.Style().SetProperty("height", strconv.Itoa(g.full(g.src.Get()))+"px")
	})
	return rows.Mount(c, g.Body[0], func(r gridRow) int { return r.slot }, g.visible)
}

// full is the height of everything, less if the browser could not show it.
func (g *Grid) full(s *source) int { return min((s.total+1)*rowHeight, maxHeight) }

// visible returns the rows near of the screen, and asks for the missing ones.
func (g *Grid) visible() []gridRow {
	s, top, height := g.src.Get(), g.top.Get(), g.height.Get()
	fit := height/rowHeight + 1
	first, offset := 0, 0
	if (s.total+1)*rowHeight <= maxHeight {
		first = max(0, min(top/rowHeight, s.total-fit)-margin)
		offset = first * rowHeight
	} else {
		// The bar moves by more than one row for each pixel.
		last := s.total - height/rowHeight + 1
		first = int(int64(top) * int64(last) / int64(max(1, maxHeight-height)))
		first = max(0, min(first, last))
		offset = min(top, maxHeight-height)
	}
	g.Table.Style().SetProperty("top", strconv.Itoa(offset)+"px")
	var list []gridRow
	for i := first; i < min(first+fit+2*margin, s.total); i++ {
		b := i / blockRows
		rows, ok := s.blocks[b]
		if !ok && !s.asked[b] {
			s.asked[b] = true
			g.fetch(s, b)
		}
		r := gridRow{slot: i - first, index: i}
		if i%blockRows < len(rows) {
			r.cells = rows[i%blockRows]
		}
		list = append(list, r)
	}
	return list
}

func (g *Grid) scrolled(dom.Event) { g.top.Set(int(g.Scroll.ScrollTop())) }

func (g *Grid) key(k dom.KeyboardEvent) {
	p, s := g.picked.Peek(), g.src.Peek()
	page := max(1, g.height.Peek()/rowHeight-2)
	switch k.Key() {
	case "ArrowUp":
		p.row--
	case "ArrowDown":
		p.row++
	case "ArrowLeft":
		p.column--
	case "ArrowRight":
		p.column++
	case "PageUp":
		p.row -= page
	case "PageDown":
		p.row += page
	case "Home":
		p.column = 0
		if k.CtrlKey() {
			p.row = 0
		}
	case "End":
		p.column = len(g.columns) - 1
		if k.CtrlKey() {
			p.row = s.total - 1
		}
	case "Enter":
		if p.row >= 0 && p.row < s.total {
			k.PreventDefault()
			g.open(p)
		}
		return
	default:
		return
	}
	k.PreventDefault()
	if s.total == 0 {
		return
	}
	p.row, p.column = max(0, min(p.row, s.total-1)), max(0, min(p.column, len(g.columns)-1))
	g.picked.Set(p)
	g.reveal(p)
}

// reveal scrolls to show a cell.
func (g *Grid) reveal(p place) {
	s, top, height := g.src.Peek(), g.top.Peek(), g.height.Peek()
	if (s.total+1)*rowHeight <= maxHeight {
		if y := p.row * rowHeight; y < top {
			top = y
		} else if y+2*rowHeight > top+height {
			top = y + 2*rowHeight - height
		}
	} else {
		last := s.total - height/rowHeight + 1
		first := int(int64(top) * int64(last) / int64(max(1, maxHeight-height)))
		if p.row < first || p.row >= first+height/rowHeight-1 {
			top = int(int64(min(p.row, last)) * int64(maxHeight-height) / int64(max(1, last)))
		}
	}
	x := numberWidth
	for _, c := range g.columns[:p.column] {
		x += c.width
	}
	left, width := int(g.Scroll.ScrollLeft()), g.Scroll.ClientWidth()
	if x-numberWidth < left {
		left = x - numberWidth
	} else if end := x + g.columns[p.column].width; end > left+width {
		left = end - width
	}
	g.Scroll.Ref.Set(nScrollTop, core.Int(top))
	g.Scroll.Ref.Set(nScrollLeft, core.Int(left))
	g.top.Set(top)
}

var (
	nScrollTop  = core.N("scrollTop")
	nScrollLeft = core.N("scrollLeft")
)

// measure chooses the widths of the columns from the first rows.
func measure(columns []column, rows [][]string) {
	for i := range columns {
		n := len([]rune(columns[i].name)) + 2
		for _, r := range rows {
			if i < len(r) {
				n = max(n, len([]rune(r[i]))-1)
			}
		}
		columns[i].width = max(70, min(n*8+22, 380))
	}
}
