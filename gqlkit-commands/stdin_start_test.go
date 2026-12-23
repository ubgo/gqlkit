package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/spf13/cobra"
)

// jsonWays are the ways JSON is read from stdin; {} takes "-" or a file.
var jsonWays = map[string][]string{
	"JSON argument": {"probe-j", "-"}, "input object": {"probe-input", "--input-json", "-"}, "secret JSON": {"secret-j", "--v-stdin"},
	"variable": {"api", "graphql", "--query", "mutation($v:ProbeInput!){probeInput(input:$v){id}}", "--var-stdin", "v"},
}

// runStdin runs the suite's list with stdin and gives what it sent.
func runStdin(t *testing.T, list []byte, stdin io.Reader, args ...string) (code int, stderr string, sent []byte) {
	t.Helper()
	var errOut bytes.Buffer
	send := func(_ context.Context, _ *cobra.Command, req Request) (*Response, error) {
		sent, _ = json.Marshal(req.Variables)
		return &Response{Data: picked(req.Document, waysAnswer)}, nil
	}
	a, err := Mount(appRoot(), decodeList(t, list), Options{Send: send, Stdin: stdin, Stdout: io.Discard, Stderr: &errOut, Terminal: &Terminal{}})
	if err != nil {
		t.Fatal(err)
	}
	a.Handle("probe call", func(*Ctx) error { return nil })
	a.Handle("probe flags", func(*Ctx) error { return nil })
	code = a.Run(args)
	return code, errOut.String(), sent
}

// TestAWrongStartIsRefusedWhileStdinIsOpen (class guard, blind test 8, J6):
// a wrong first character was refused at once only where 512 bytes had
// come, since the look waited for as many. Every way JSON is read from
// stdin × every kind of start, from a pipe nobody closes: the run ends, with
// the words it has for the same text whole. A start that may be JSON is
// waited for and read as it came, a byte at a time too.
func TestAWrongStartIsRefusedWhileStdinIsOpen(t *testing.T) {
	t.Parallel()
	list := waysList(t)
	long := strings.Repeat(" \n", 5000)
	for way, args := range jsonWays {
		for name, start := range map[string]string{
			"one letter": "y", "HTML": "<html>\n", "spaces": " \t\r\n y", "long spaces": long + "<", "mark": byteOrderMark + "y", "mark, spaces": byteOrderMark + " }", "two bytes": "é", "four bytes": "🙂", "not UTF-8": "\xff", "not UTF-8 later": "y\xff", "two marks": byteOrderMark + byteOrderMark + "{",
		} {
			t.Run(way+"/"+name, func(t *testing.T) {
				t.Parallel()
				in, out := io.Pipe()
				defer func() { _ = out.Close() }()
				go func() { _, _ = io.WriteString(out, start) }() // and never closes it
				type end struct {
					code   int
					stderr string
				}
				ended := make(chan end, 1)
				go func() {
					code, stderr, _ := runStdin(t, list, in, args...)
					ended <- end{code, stderr}
				}()
				select {
				case e := <-ended:
					_, whole, sent := runStdin(t, list, strings.NewReader(start), args...)
					if e.code != 2 || sent != nil || e.stderr != whole {
						t.Errorf("exit %d, %q while open, %q closed", e.code, e.stderr, whole)
					}
					if args[len(args)-1] != "-" {
						return
					}
					file := filepath.Join(t.TempDir(), "f")
					if err := os.WriteFile(file, []byte(start), 0o600); err != nil {
						t.Fatal(err)
					}
					if _, byFile, _ := runStdin(t, list, strings.NewReader(""), append(args[:len(args)-1:len(args)-1], "@"+file)...); byFile != e.stderr {
						t.Errorf("%q by stdin, %q by file", e.stderr, byFile)
					}
				case <-time.After(8 * time.Second):
					t.Error("still waiting for the rest of stdin")
				}
			})
		}
		for name, before := range map[string]string{"plain": "", "spaces": "\n  ", "long spaces": long, "mark": byteOrderMark, "mark, spaces": byteOrderMark + long} {
			t.Run(way+"/JSON after "+name, func(t *testing.T) {
				t.Parallel()
				_, plain, want := runStdin(t, list, strings.NewReader(`{"g":[[1]]}`), args...)
				code, stderr, got := runStdin(t, list, iotest.OneByteReader(strings.NewReader(before+`{"g":[[1]]}`)), args...)
				if code != 0 || want == nil || !bytes.Equal(got, want) {
					t.Errorf("exit %d, sent %s, want %s: %s%s", code, got, want, stderr, plain)
				}
			})
		}
	}
}
