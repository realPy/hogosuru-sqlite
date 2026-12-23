// Package wire reads the tables that the worker of the database sends as a
// single text: crossing from JavaScript to Go once is much faster than for each
// value.
package wire

import "strings"

// Rows returns the rows of fields of a text. A row ends with \x1e and a field
// with \x1f; in a field, \x10 starts the escape of these characters.
func Rows(s string) [][]string {
	var rows [][]string
	for s != "" {
		var row string
		row, s, _ = strings.Cut(s, "\x1e")
		fields := make([]string, 0, strings.Count(row, "\x1f"))
		for row != "" {
			var f string
			f, row, _ = strings.Cut(row, "\x1f")
			fields = append(fields, unescape(f))
		}
		rows = append(rows, fields)
	}
	return rows
}

func unescape(s string) string {
	if strings.IndexByte(s, 0x10) < 0 {
		return s
	}
	b := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] != 0x10 || i+1 == len(s) {
			b = append(b, s[i])
			continue
		}
		i++
		switch s[i] {
		case 'p':
			b = append(b, 0x10)
		case 'r':
			b = append(b, 0x1e)
		case 'u':
			b = append(b, 0x1f)
		}
	}
	return string(b)
}

// Join writes one row, to be kept.
func Join(fields []string) string {
	var b strings.Builder
	for _, f := range fields {
		b.WriteString(escaper.Replace(f))
		b.WriteByte(0x1f)
	}
	b.WriteByte(0x1e)
	return b.String()
}

var escaper = strings.NewReplacer("\x10", "\x10p", "\x1e", "\x10r", "\x1f", "\x10u")
