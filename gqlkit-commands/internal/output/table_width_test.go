package output

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// widthSamples are cell texts and the columns a terminal gives them:
// ASCII, accents (one rune and a combining mark), CJK, emoji (one rune,
// a ZWJ sequence) and mixes. Flags and variation selectors are left
// out: terminals differ on them.
var widthSamples = []struct {
	text  string
	width int
}{
	{"Bob", 3},
	{"Sür", 3},
	{"e\u0301te\u0301", 3},
	{"東京", 4},
	{"Sür 🚚", 6},
	{"👩\u200d💻", 2},
	{"日本語 ok", 9},
	{"", 0},
}

// TestTableAlignsByDisplayWidth (class guard, D25 of blind test 3): a
// table pads each cell by the columns it takes on a terminal, not by its
// bytes or runes, so a row holding wide characters (CJK, emoji) or
// combining marks lines up with the others. Every sample in the first
// and in the middle column, with and without a header, and a column
// Width cuts by display width too. "Sür 🚚" pushed its row's next
// column one place left.
func TestTableAlignsByDisplayWidth(t *testing.T) {
	t.Parallel()
	maxw := 0
	rows := make([]map[string]any, len(widthSamples))
	for i, s := range widthSamples {
		maxw = max(maxw, s.width)
		rows[i] = map[string]any{"a": s.text, "b": fmt.Sprint("x", i), "c": s.text, "d": "end"}
	}
	raw, _ := json.Marshal(rows)
	cols := []commandspec.Column{{Title: "A", Path: ".a"}, {Title: "B", Path: ".b"}, {Title: "C", Path: ".c"}, {Title: "D", Path: ".d"}}
	for _, noHeaders := range []bool{false, true} {
		var b bytes.Buffer
		if err := Write(&b, decode(t, string(raw)), Options{Format: commandspec.Format{Kind: commandspec.FormatTable}, Columns: cols, NoHeaders: noHeaders}); err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimRight(b.String(), "\n"), "\n")
		if !noHeaders {
			lines = lines[1:]
		}
		bw := len("x0")
		for i, s := range widthSamples {
			want := s.text + strings.Repeat(" ", maxw+2-s.width) + fmt.Sprint("x", i) + strings.Repeat(" ", bw+2-len(fmt.Sprint("x", i))) + s.text + strings.Repeat(" ", maxw+2-s.width) + "end"
			if lines[i] != want {
				t.Errorf("no headers=%v, %q: line %q, want %q", noHeaders, s.text, lines[i], want)
			}
		}
	}
	for _, tc := range []struct {
		text  string
		width int
		want  string
	}{
		{"東京タワー", 5, "東京…"},
		{"🚚🚚🚚", 4, "🚚…"},
		{"Süre", 3, "Sü…"},
		{"e\u0301te\u0301xy", 4, "e\u0301te\u0301…"},
		{"東京", 4, "東京"},
	} {
		var b bytes.Buffer
		raw, _ := json.Marshal([]map[string]any{{"a": tc.text}})
		if err := Write(&b, decode(t, string(raw)), Options{Format: commandspec.Format{Kind: commandspec.FormatTable}, Columns: []commandspec.Column{{Title: "A", Path: ".a", Width: tc.width}}, NoHeaders: true}); err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimRight(b.String(), "\n"); got != tc.want {
			t.Errorf("%q cut to %d columns: %q, want %q", tc.text, tc.width, got, tc.want)
		}
	}
}
