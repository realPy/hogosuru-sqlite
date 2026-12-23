package main

import (
	"errors"

	"github.com/realPy/hogosuru-sqlite/internal/wire"
	"github.com/realPy/hogosuru/v2/core"
	"github.com/realPy/hogosuru/v2/dom"
)

// Client talks to the worker of the database, which handles one call at a time.
type Client struct {
	w       dom.Worker
	last    int
	waiting map[int]chan answer
	stop    string // address read by the worker while it runs, see db.js
}

type answer struct {
	rows  [][]string
	value core.Ref // a Blob, or null
	err   error
}

// sqlError is an error of SQLite.
type sqlError struct {
	message string
	offset  int // in the text, in UTF-16 units; -1 if unknown
}

func (e *sqlError) Error() string { return e.message }

func NewClient(failed func(string)) (*Client, error) {
	w, err := dom.NewWorker("db.js", dom.WorkerOptions{Type: dom.WorkerTypeModule})
	if err != nil {
		return nil, err
	}
	c := &Client{w: w, waiting: map[int]chan answer{}}
	w.OnMessage(func(e dom.MessageEvent) { c.receive(e.Data()) })
	w.OnError(func(dom.Event) { failed("SQLite could not start. Reload the page, or try another browser.") })
	return c, nil
}

func (c *Client) receive(m core.Ref) {
	var s core.Scope
	defer s.Close()
	at := func(i int) core.Ref {
		r, _ := m.At(i)
		return s.Own(r)
	}
	id, _ := at(0).Float()
	status, _ := at(1).Text()
	text, _ := at(2).Text()
	ch := c.waiting[int(id)]
	if ch == nil {
		return
	}
	delete(c.waiting, int(id))
	if status != "ok" {
		offset, err := at(3).Float()
		if err != nil {
			offset = -1
		}
		ch <- answer{err: &sqlError{text, int(offset)}}
		return
	}
	a := answer{rows: wire.Rows(text)}
	if v := at(3); !v.IsNull() {
		a.value, _ = v.Dup()
	}
	ch <- a
}

// Call waits for the answer: from a goroutine only.
func (c *Client) Call(op string, args ...core.Arg) (answer, error) {
	c.last++
	ch := make(chan answer, 1)
	c.waiting[c.last] = ch
	if err := c.w.PostMessage(core.Array(append([]core.Arg{core.Int(c.last), core.String(op)}, args...)...), nil); err != nil {
		delete(c.waiting, c.last)
		return answer{}, err
	}
	a := <-ch
	return a, a.err
}

// CallLong is Call with a last argument allowing Stop.
func (c *Client) CallLong(op string, args ...core.Arg) (answer, error) {
	token, err := dom.NewBlobWith([]core.Arg{core.String("go")}, dom.BlobPropertyBag{})
	if err != nil {
		return answer{}, err
	}
	defer token.Release()
	url, err := dom.URLCreateObjectURL(token.Arg())
	if err != nil {
		return answer{}, err
	}
	c.stop = url
	defer func() {
		dom.URLRevokeObjectURL(url)
		if c.stop == url {
			c.stop = ""
		}
	}()
	return c.Call(op, append(args, core.String(url))...)
}

// Stop interrupts CallLong. The database stays as it is.
func (c *Client) Stop() {
	if c.stop != "" {
		dom.URLRevokeObjectURL(c.stop)
	}
}

func offsetOf(err error) int {
	var e *sqlError
	if errors.As(err, &e) {
		return e.offset
	}
	return -1
}
