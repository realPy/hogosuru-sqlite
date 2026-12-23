// Package sql understands enough of SQL to color it, to find the statement being
// edited and to suggest names. It never refuses anything: SQLite does.
package sql

import (
	"slices"
	"strings"
	"unicode/utf8"
)

// Kind is the kind of a token, and a class in style.css.
type Kind string

const (
	Space   Kind = ""
	Word    Kind = "word" // a name
	Keyword Kind = "keyword"
	Name    Kind = "name" // a name in quotes
	String  Kind = "string"
	Number  Kind = "number"
	Comment Kind = "comment"
	Param   Kind = "param"
	Symbol  Kind = "symbol"
)

// Token is a part of a text.
type Token struct {
	Kind Kind
	Text string
	At   int // in bytes
}

// Tokens cuts a text: joined, the tokens are the text.
func Tokens(s string) []Token {
	var list []Token
	for i := 0; i < len(s); {
		kind, n := next(s[i:])
		list = append(list, Token{kind, s[i : i+n], i})
		i += n
	}
	return list
}

func next(s string) (Kind, int) {
	c := s[0]
	switch {
	case isSpace(c):
		return Space, run(s, isSpace)
	case strings.HasPrefix(s, "--"):
		if i := strings.IndexByte(s, '\n'); i >= 0 {
			return Comment, i
		}
		return Comment, len(s)
	case strings.HasPrefix(s, "/*"):
		if i := strings.Index(s[2:], "*/"); i >= 0 {
			return Comment, i + 4
		}
		return Comment, len(s)
	case c == '\'':
		return String, quoted(s, '\'')
	case (c == 'x' || c == 'X') && len(s) > 1 && s[1] == '\'':
		return String, 1 + quoted(s[1:], '\'')
	case c == '"' || c == '`':
		return Name, quoted(s, c)
	case c == '[':
		if i := strings.IndexByte(s, ']'); i >= 0 {
			return Name, i + 1
		}
		return Name, len(s)
	case isDigit(c) || c == '.' && len(s) > 1 && isDigit(s[1]):
		return Number, number(s)
	case isWord(c):
		n := run(s, func(c byte) bool { return isWord(c) || isDigit(c) || c == '$' })
		if IsKeyword(s[:n]) {
			return Keyword, n
		}
		return Word, n
	case c == '?' || (c == ':' || c == '@' || c == '$') && len(s) > 1 && isWord(s[1]):
		return Param, 1 + run(s[1:], func(c byte) bool { return isWord(c) || isDigit(c) })
	}
	_, n := utf8.DecodeRuneInString(s)
	return Symbol, n
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' }
func isDigit(c byte) bool { return c >= '0' && c <= '9' }
func isWord(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' || c >= 0x80
}

func run(s string, f func(byte) bool) int {
	n := 0
	for n < len(s) && f(s[n]) {
		n++
	}
	return n
}

// quoted is the length of a text in quotes, where a double quote is one.
func quoted(s string, q byte) int {
	for i := 1; i < len(s); i++ {
		if s[i] != q {
			continue
		}
		if i+1 < len(s) && s[i+1] == q {
			i++
			continue
		}
		return i + 1
	}
	return len(s)
}

func number(s string) int {
	if len(s) > 1 && s[0] == '0' && (s[1] == 'x' || s[1] == 'X') {
		return 2 + run(s[2:], func(c byte) bool { return isDigit(c) || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F' })
	}
	n := run(s, func(c byte) bool { return isDigit(c) || c == '.' || c == '_' })
	if n < len(s) && (s[n] == 'e' || s[n] == 'E') {
		m := n + 1
		if m < len(s) && (s[m] == '+' || s[m] == '-') {
			m++
		}
		if d := run(s[m:], isDigit); d > 0 {
			return m + d
		}
	}
	return n
}

// Statement returns the bounds of the statement at a position, without the
// spaces around. Just after its semicolon is still in it.
func Statement(s string, at int) (from, to int) {
	from, to = 0, len(s)
	start := 0
	for _, end := range ends(Tokens(s)) {
		if at <= end {
			from, to = start, end
			return trim(s, from, to)
		}
		start = end
	}
	// After the last one: the text there, or the last one if there is none.
	if f, t := trim(s, start, len(s)); f < t {
		return f, t
	}
	list := ends(Tokens(s))
	if n := len(list); n > 0 {
		if n > 1 {
			from = list[n-2]
		}
		return trim(s, from, list[n-1])
	}
	return trim(s, 0, len(s))
}

func trim(s string, from, to int) (int, int) {
	for from < to && isSpace(s[from]) {
		from++
	}
	for from < to && isSpace(s[to-1]) {
		to--
	}
	return from, to
}

// ends returns where each statement ends, after its semicolon. The ones inside
// of a trigger do not count.
func ends(tokens []Token) []int {
	var list []int
	var words []string // first ones of the statement
	last := ""
	for _, t := range tokens {
		if t.Kind == Space || t.Kind == Comment {
			continue
		}
		if t.Text == ";" {
			trigger := len(words) > 1 && words[0] == "CREATE" && slices.Contains(words[1:], "TRIGGER")
			if !trigger || last == "END" {
				list = append(list, t.At+1)
				words = nil
			}
			last = ";"
			continue
		}
		last = strings.ToUpper(t.Text)
		if len(words) < 3 {
			words = append(words, last)
		}
	}
	return list
}

// Quote writes a name as SQL needs it.
func Quote(name string) string {
	if name != "" && !isDigit(name[0]) && run(name, func(c byte) bool { return isWord(c) || isDigit(c) }) == len(name) && !IsKeyword(name) {
		return name
	}
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// Unquote gives the name written by a token.
func Unquote(t Token) string {
	if t.Kind != Name || len(t.Text) < 2 {
		return t.Text
	}
	q := t.Text[len(t.Text)-1:]
	inside := t.Text[1 : len(t.Text)-1]
	if q == "]" {
		return inside
	}
	return strings.ReplaceAll(inside, q+q, q)
}

// Table is a table known, with its columns.
type Table struct {
	Name    string
	Columns []string
}

// Suggestion is a text to put instead of what is before the cursor.
type Suggestion struct {
	Text string
	Kind string // "table", "column" or "keyword"
}

const maxSuggestions = 8

// Suggest returns what may continue the word before a position, and where this
// word starts.
func Suggest(s string, at int, tables []Table) (from int, list []Suggestion) {
	start, end := Statement(s, at)
	if at > end && strings.TrimSpace(s[end:at]) == "" && !strings.HasSuffix(s[start:end], ";") {
		end = at // the spaces typed after it
	}
	if at < start || at > end {
		start, end = at, at
	}
	tokens := Tokens(s[start:end])
	from, prefix := at, ""
	i := -1 // token before the cursor
	for n, t := range tokens {
		if start+t.At < at {
			i = n
		}
	}
	if i >= 0 && (tokens[i].Kind == Word || tokens[i].Kind == Keyword) {
		from = start + tokens[i].At
		prefix = s[from:at]
		i--
	} else if i >= 0 && (tokens[i].Kind == String || tokens[i].Kind == Comment || tokens[i].Kind == Name || tokens[i].Kind == Number) {
		return at, nil
	}
	used := uses(tokens, tables)
	add := func(text, kind string) {
		if len(list) < maxSuggestions && len(text) >= len(prefix) && strings.EqualFold(text[:len(prefix)], prefix) &&
			!(len(text) == len(prefix)) && !slices.ContainsFunc(list, func(x Suggestion) bool { return strings.EqualFold(x.Text, Quote(text)) || x.Text == text }) {
			if kind != "keyword" {
				text = Quote(text)
			}
			list = append(list, Suggestion{text, kind})
		}
	}
	// After "name.", the columns of this table.
	if i >= 1 && tokens[i].Text == "." {
		name := Unquote(tokens[i-1])
		for _, u := range used {
			if strings.EqualFold(u.name, name) {
				for _, c := range u.table.Columns {
					add(c, "column")
				}
			}
		}
		for _, t := range tables {
			if len(list) == 0 && strings.EqualFold(t.Name, name) {
				for _, c := range t.Columns {
					add(c, "column")
				}
			}
		}
		return from, list
	}
	previous := ""
	for ; i >= 0; i-- {
		if tokens[i].Kind != Space && tokens[i].Kind != Comment {
			previous = strings.ToUpper(tokens[i].Text)
			break
		}
	}
	wantsTable := slices.Contains([]string{"FROM", "JOIN", "INTO", "UPDATE", "TABLE"}, previous)
	if prefix == "" && !wantsTable {
		return from, nil
	}
	if wantsTable {
		for _, t := range tables {
			add(t.Name, "table")
		}
		return from, list
	}
	for _, u := range used {
		for _, c := range u.table.Columns {
			add(c, "column")
		}
	}
	for _, t := range tables {
		add(t.Name, "table")
	}
	if len(prefix) > 1 {
		for _, k := range words {
			if prefix == strings.ToLower(prefix) {
				k = strings.ToLower(k)
			}
			add(k, "keyword")
		}
	}
	if len(used) == 0 {
		for _, t := range tables {
			for _, c := range t.Columns {
				add(c, "column")
			}
		}
	}
	return from, list
}

type use struct {
	name  string // or its alias
	table Table
}

// uses finds the tables of a statement, with their aliases.
func uses(tokens []Token, tables []Table) []use {
	var useful []Token
	for _, t := range tokens {
		if t.Kind != Space && t.Kind != Comment {
			useful = append(useful, t)
		}
	}
	isName := func(i int) bool { return i < len(useful) && (useful[i].Kind == Word || useful[i].Kind == Name) }
	var list []use
	for i, t := range useful {
		if !isName(i) || i > 0 && useful[i-1].Text == "." {
			continue
		}
		n := slices.IndexFunc(tables, func(x Table) bool { return strings.EqualFold(x.Name, Unquote(t)) })
		if n < 0 || i == 0 {
			continue
		}
		if before := strings.ToUpper(useful[i-1].Text); before != "FROM" && before != "JOIN" && before != "INTO" && before != "UPDATE" && before != "," {
			continue
		}
		list = append(list, use{tables[n].Name, tables[n]})
		j := i + 1
		if j < len(useful) && strings.EqualFold(useful[j].Text, "AS") {
			j++
		}
		if isName(j) {
			list = append(list, use{Unquote(useful[j]), tables[n]})
		}
	}
	return list
}

// IsKeyword reports whether a word is one of SQL, in any case.
func IsKeyword(s string) bool {
	if len(s) > 17 {
		return false
	}
	_, ok := slices.BinarySearch(sorted, strings.ToUpper(s))
	return ok
}

var sorted = func() []string {
	list := slices.Clone(words)
	list = append(list, "ABORT", "ACTION", "AFTER", "ATTACH", "BEFORE", "CONFLICT", "CURRENT", "DATABASE", "DEFERRED", "DETACH", "DO", "EACH", "ESCAPE", "EXCLUDE",
		"EXCLUSIVE", "FAIL", "FILTER", "FOLLOWING", "FOR", "GENERATED", "GROUPS", "IF", "IMMEDIATE", "INDEXED", "INITIALLY", "INSTEAD", "ISNULL",
		"MATCH", "NOTHING", "NOTNULL", "NULLS", "OTHERS", "PLAN", "PRECEDING", "QUERY", "RAISE", "RANGE", "RELEASE", "RESTRICT", "ROW",
		"SAVEPOINT", "TEMP", "TEMPORARY", "TIES", "TO", "UNBOUNDED", "VIRTUAL", "WINDOW", "WITHOUT", "TRIGGER", "ALWAYS", "BY", "OF", "ON", "OR", "AS", "IN", "IS", "NO")
	slices.Sort(list)
	return slices.Compact(list)
}()

// words are the keywords suggested, the most used first.
var words = []string{"SELECT", "FROM", "WHERE", "GROUP", "ORDER", "INSERT", "INTO", "VALUES", "UPDATE", "SET", "DELETE", "JOIN", "LEFT", "INNER", "OUTER",
	"CROSS", "NATURAL", "RIGHT", "FULL", "USING", "AND", "NOT", "NULL", "LIKE", "GLOB", "REGEXP", "BETWEEN", "EXISTS", "DISTINCT", "HAVING", "LIMIT", "OFFSET",
	"UNION", "ALL", "INTERSECT", "EXCEPT", "CASE", "WHEN", "THEN", "ELSE", "END", "ASC", "DESC", "CREATE", "TABLE", "VIEW", "INDEX", "UNIQUE", "PRIMARY",
	"KEY", "FOREIGN", "REFERENCES", "DEFAULT", "CHECK", "CONSTRAINT", "COLLATE", "AUTOINCREMENT", "CASCADE", "ALTER", "ADD", "COLUMN", "RENAME", "DROP", "WITH",
	"RECURSIVE", "MATERIALIZED", "RETURNING", "REPLACE", "IGNORE", "OVER", "PARTITION", "ROWS", "BEGIN", "COMMIT", "ROLLBACK", "TRANSACTION", "PRAGMA", "EXPLAIN",
	"ANALYZE", "VACUUM", "REINDEX", "CAST", "CURRENT_DATE", "CURRENT_TIME", "CURRENT_TIMESTAMP"}
