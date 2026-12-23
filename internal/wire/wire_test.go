package wire

import (
	"slices"
	"testing"
)

func TestRows(t *testing.T) {
	for _, row := range [][]string{{"a"}, {""}, {"", ""}, {"a\x10p", "\x1e\x1f\x10", "é\n"}} {
		got := Rows(Join(row) + Join([]string{"end"}))
		if len(got) != 2 || !slices.Equal(got[0], row) || got[1][0] != "end" {
			t.Errorf("%q gives %q", row, got)
		}
	}
	if len(Rows("")) != 0 {
		t.Error("rows in nothing")
	}
}
