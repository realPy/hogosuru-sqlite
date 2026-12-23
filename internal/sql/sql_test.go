package sql

import (
	"strings"
	"testing"
)

func FuzzTokens(f *testing.F) {
	for _, s := range []string{"SELECT 'it''s', \"a\"\"b\", [c d], x'00', 1.5e-3, 0xFF, :p, ?1 -- end", "/* open", "'open", "é€ $", "1e", "x'", "a.b"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		joined := ""
		for _, k := range Tokens(s) {
			if k.At != len(joined) || k.Text == "" {
				t.Fatalf("%q: %+v", s, k)
			}
			joined += k.Text
		}
		if joined != s {
			t.Fatalf("%q gives %q", s, joined)
		}
		for at := range len(s) + 1 {
			if from, to := Statement(s, at); from > to || to > len(s) {
				t.Fatalf("%q at %d: %d-%d", s, at, from, to)
			}
			Suggest(s, at, []Table{{"a", []string{"b"}}})
		}
	})
}

func TestTokens(t *testing.T) {
	var got []string
	for _, k := range Tokens("SELECT a, 'it''s' FROM \"x\"\"y\" WHERE b=-1.5e3 --c") {
		if k.Kind != Space {
			got = append(got, string(k.Kind)+":"+k.Text)
		}
	}
	want := "keyword:SELECT word:a symbol:, string:'it''s' keyword:FROM name:\"x\"\"y\" keyword:WHERE word:b symbol:= symbol:- number:1.5e3 comment:--c"
	if s := strings.Join(got, " "); s != want {
		t.Errorf("got  %s\nwant %s", s, want)
	}
}

// at gives a text and the position of its bar.
func at(s string) (string, int) {
	i := strings.IndexByte(s, '|')
	return s[:i] + s[i+1:], i
}

func TestStatement(t *testing.T) {
	for _, c := range [][2]string{
		{"select 1|; select 2", "select 1;"},
		{"select 1;| select 2", "select 1;"},
		{"select 1; |select 2", "select 2"},
		{"select 1;\n\n|", "select 1;"},
		{"select ';|' ; x", "select ';' ;"},
		{"CREATE TRIGGER t AFTER INSERT ON a BEGIN select 1; sel|ect 2; END; select 3", "CREATE TRIGGER t AFTER INSERT ON a BEGIN select 1; select 2; END;"},
		{"|", ""},
	} {
		s, i := at(c[0])
		if from, to := Statement(s, i); s[from:to] != c[1] {
			t.Errorf("%q gives %q", c[0], s[from:to])
		}
	}
}

func TestSuggest(t *testing.T) {
	tables := []Table{{"artist", []string{"id", "name"}}, {"album", []string{"id", "title", "full name"}}, {"order", []string{"x"}}}
	for _, c := range [][2]string{
		{"select * from |", "artist album \"order\""},
		{"select * from al|", "album"},
		{"select ti| from album", "title"},
		{"select b.| from artist a join album b", "id title \"full name\""},
		{"select a.n| from artist as a", "name"},
		{"select album.t|", "title"},
		{"sel|", "select"},
		{"SEL|", "SELECT"},
		{"select 'a|'", ""},
		{"select 1 -- a|", ""},
		{"select 1; select * from ar|", "artist"},
		{"select name |", ""},
	} {
		s, i := at(c[0])
		_, list := Suggest(s, i, tables)
		var got []string
		for _, x := range list {
			got = append(got, x.Text)
		}
		if g := strings.Join(got, " "); g != c[1] {
			t.Errorf("%q gives %q, want %q", c[0], g, c[1])
		}
	}
}
