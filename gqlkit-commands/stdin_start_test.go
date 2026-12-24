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
	flag := []string{"widget", "list", "--filter-json", "-"}
	variable := []string{"api", "graphql", "--query", "mutation($i: CreateWidgetInput!) { createWidget(input: $i) { id } }", "--var-stdin", "i"}
	long := strings.Repeat(" \n", 5000)
	for _, args := range [][]string{flag, variable} {
		wrongStarts(t, args)
	}
	for name, before := range map[string]string{"nothing": "", "blanks": long, "a mark": mark, "a mark and blanks": mark + long} {
		t.Run("JSON after "+name, func(t *testing.T) {
			t.Parallel()
			for args, text := range map[*[]string]string{&flag: `{}`, &variable: `{"name":"x"}`} {
				s := &session{t: t, stdin: iotest.OneByteReader(strings.NewReader(before + text))}
				if code := s.run(*args...); code != 0 || len(s.sent()) != 1 {
					t.Errorf("%s: exit %d, sent %d: %s", (*args)[1], code, len(s.sent()), s.stderr.String())
				}
			}
		})
	}
	// A text and a scalar that may be one are read to the end.
	for _, kind := range []string{"String", "Phrase"} {
		s := &session{t: t, stdin: strings.NewReader("yes\n")}
		if code := s.run("api", "graphql", "--query", "mutation($p: "+kind+") { createWidget(name: $p) { id } }", "--var-stdin", "p"); code != 0 {
			t.Errorf("%s: exit %d: %s", kind, code, s.stderr.String())
		}
	}
	for text, want := range map[string]string{"": "--filter-json is not JSON: EOF", long: "--filter-json is not JSON: EOF"} {
		s := &session{t: t, stdin: strings.NewReader(text)}
		if code := s.run(flag...); code != 2 || s.failure().Message != want {
			t.Errorf("empty: exit %d: %s", code, s.stderr.String())
		}
	}
}

// wrongStarts gives a command every wrong start on a pipe that stays open.
func wrongStarts(t *testing.T, args []string) {
	const mark = "\ufeff"
	long := strings.Repeat(" \n", 5000)
	label := "--filter-json"
	if args[0] == "api" {
		label = "--var-stdin"
	}
	for name, start := range map[string]string{
		"one letter": "y", "a page": "<html>\n", "blanks": " \t\r\n y", "many blanks": long + "<", "a mark": mark + "y", "a mark and blanks": mark + " }", "two marks": mark + mark + "{", "two bytes": "é", "no UTF-8": "\xff",
	} {
		t.Run(label+" "+name, func(t *testing.T) {
			t.Parallel()
			in, out := io.Pipe()
			t.Cleanup(func() { _ = out.Close() })
			go func() { _, _ = io.WriteString(out, start) }() // and it stays open
			s := &session{t: t, stdin: in}
			ended := make(chan int, 1)
			go func() { ended <- s.run(args...) }()
			select {
			case code := <-ended:
				want := label + " is not JSON: invalid character"
				if name == "no UTF-8" {
					want = label + " is not UTF-8 text"
				}
				if got := s.failure().Message; code != 2 || len(s.sent()) > 0 || !strings.HasPrefix(got, want) {
					t.Errorf("exit %d, sent %d: %s", code, len(s.sent()), got)
				}
			case <-time.After(5 * time.Second):
				t.Error("it still waits for the rest of stdin")
			}
		})
	}
}
