package commands_test

import (
	"io"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

// Blind test 8, J6: JSON on stdin that starts wrong is refused at its first
// character, though the program that writes it never ends. One that starts right
// is read as it was.
func TestAWrongStartOfJSONIsRefusedAtOnce(t *testing.T) {
	t.Parallel()
	const mark = "\ufeff"
	args := []string{"widget", "list", "--filter-json", "-"}
	long := strings.Repeat(" \n", 5000)
	for name, start := range map[string]string{
		"one letter": "y", "a page": "<html>\n", "blanks": " \t\r\n y", "many blanks": long + "<", "a mark": mark + "y", "a mark and blanks": mark + " }", "two marks": mark + mark + "{", "two bytes": "é", "no UTF-8": "\xff",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in, out := io.Pipe()
			t.Cleanup(func() { _ = out.Close() })
			go func() { _, _ = io.WriteString(out, start) }() // and it stays open
			s := &session{t: t, stdin: in}
			ended := make(chan int, 1)
			go func() { ended <- s.run(args...) }()
			select {
			case code := <-ended:
				want := "--filter-json is not JSON: invalid character"
				if name == "no UTF-8" {
					want = "--filter-json is not UTF-8 text"
				}
				if got := s.failure().Message; code != 2 || len(s.sent()) > 0 || !strings.HasPrefix(got, want) {
					t.Errorf("exit %d, sent %d: %s", code, len(s.sent()), got)
				}
			case <-time.After(5 * time.Second):
				t.Error("it still waits for the rest of stdin")
			}
		})
	}
	for name, before := range map[string]string{"nothing": "", "blanks": long, "a mark": mark, "a mark and blanks": mark + long} {
		t.Run("JSON after "+name, func(t *testing.T) {
			t.Parallel()
			s := &session{t: t, stdin: iotest.OneByteReader(strings.NewReader(before + `{}`))}
			if code := s.run(args...); code != 0 || len(s.sent()) != 1 {
				t.Errorf("exit %d, sent %d: %s", code, len(s.sent()), s.stderr.String())
			}
		})
	}
	for text, want := range map[string]string{"": "--filter-json is not JSON: EOF", long: "--filter-json is not JSON: EOF"} {
		s := &session{t: t, stdin: strings.NewReader(text)}
		if code := s.run(args...); code != 2 || s.failure().Message != want {
			t.Errorf("empty: exit %d: %s", code, s.stderr.String())
		}
	}
}
