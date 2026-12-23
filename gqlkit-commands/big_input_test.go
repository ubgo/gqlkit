package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// bigSize is the size of the suite's inputs and answers.
const bigSize = 2 << 20

// countingReader counts what a run took of its stdin.
type countingReader struct {
	r    io.Reader
	took int
}

func (c *countingReader) Read(b []byte) (int, error) {
	n, err := c.r.Read(b)
	c.took += n
	return n, err
}

// bigRun is one run: how it ended, what it took of stdin and how many
// bytes it allocated in all.
type bigRun struct {
	code, took int
	stderr     string
	allocated  int
}

// runBig runs the suite's list with send as the server.
func runBig(t *testing.T, list []byte, send Sender, stdin string, args ...string) bigRun {
	t.Helper()
	in := &countingReader{r: strings.NewReader(stdin)}
	var errOut bytes.Buffer
	a, err := Mount(appRoot(), decodeList(t, list), Options{Send: send, Stdin: in, Stdout: io.Discard, Stderr: &errOut, Terminal: &Terminal{}})
	if err != nil {
		t.Fatal(err)
	}
	a.Handle("probe call", func(c *Ctx) error { return nil })
	a.Handle("probe flags", func(c *Ctx) error { return nil })
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	code := a.Run(args)
	runtime.ReadMemStats(&after)
	return bigRun{code: code, took: in.took, stderr: errOut.String(), allocated: int(after.TotalAlloc - before.TotalAlloc)}
}

// bigTexts are inputs of bigSize by shape: prose of many different words,
// one long word, binary, and JSON of many values, whole or broken.
func bigTexts() map[string]string {
	var words, row strings.Builder
	for i := 0; words.Len() < bigSize; i++ {
		fmt.Fprintf(&words, "word%d, ", i*7919)
	}
	row.WriteString(`{"rows":["a"`)
	for i := 0; row.Len() < bigSize; i++ {
		fmt.Fprintf(&row, `,"value%d"`, i*7919)
	}
	whole := row.String() + `]}`
	half := len(whole) / 2
	return map[string]string{
		"words":           words.String(),
		"one word":        strings.Repeat("y", bigSize),
		"newlines":        strings.Repeat("y\n", bigSize/2),
		"not UTF-8":       strings.Repeat("\xff\x00", bigSize/2),
		"JSON":            whole,
		"broken half way": whole[:half] + "\x01" + whole[half:],
		"broken last":     whole + "x",
	}
}

// H64: stdin that was not JSON took 64 times its size and was read to its
// end before it was refused (40 MB of "y": 2.6 GB, 10 seconds); the search
// of an error line for the run's values cut every input in pieces and
// kept each. Every way a big text comes in, of every shape, refused by the
// runner or by a server that quotes a piece of it, allocates a small
// multiple of its size; a big answer with an error does too. The bound is
// on bytes, not on time, which depends on the machine.
func TestBigInputCostsLittle(t *testing.T) {
	matrix(t)
	list := waysList(t)
	texts := bigTexts()
	fine := func(_ context.Context, _ *cobra.Command, req Request) (*Response, error) {
		return &Response{Data: picked(req.Document, waysAnswer)}, nil
	}
	quoting := func(context.Context, *cobra.Command, Request) (*Response, error) {
		return nil, &Error{Exit: 11, Message: `bad value "word7919" near value7919: ` + strings.Repeat("y", 60)}
	}
	const (
		text   = 24  // times its size, for what is no secret
		doc    = 60  // for a document: the GraphQL parser quotes a word it refuses
		secret = 60  // for a secret, looked for in every encoding
		values = 40  // for JSON of 150,000 values that are no secrets
		each   = 200 // for as many secrets
	)
	// {} is the text's file.
	ways := map[string]struct {
		args  string
		stdin bool
		most  int
	}{
		"JSON argument by stdin":  {"probe-j -", true, text},
		"JSON argument by file":   {"probe-j @{}", false, text},
		"input object by stdin":   {"probe-input --input-json -", true, text},
		"input object by file":    {"probe-input --input-json @{}", false, text},
		"input object by path":    {"probe-input --input-json {}", false, text},
		"document by stdin":       {"api graphql --file -", true, doc},
		"document by file":        {"api graphql --file {}", false, doc},
		"variable by stdin":       {"", true, secret},
		"secret by stdin":         {"probe-secret --v-stdin", true, secret},
		"secret JSON by stdin":    {"secret-j --v-stdin", true, secret},
		"secret JSON no terminal": {"secret-j", true, text},
	}
	for _, way := range slices.Sorted(maps.Keys(ways)) {
		for _, shape := range slices.Sorted(maps.Keys(texts)) {
			for server, send := range map[string]Sender{"answers": fine, "quotes": quoting} {
				t.Run(way+"/"+shape+"/"+server, func(t *testing.T) {
					w := ways[way]
					file, stdin := filepath.Join(t.TempDir(), "f"), ""
					if w.stdin {
						stdin = texts[shape]
					} else if err := os.WriteFile(file, []byte(texts[shape]), 0o600); err != nil {
						t.Fatal(err)
					}
					args := strings.Fields(strings.ReplaceAll(w.args, "{}", file))
					if strings.HasPrefix(way, "variable") {
						args = []string{"api", "graphql", "--query", "query($v:JSON){probeJ(v:$v){id}}", "--var-stdin", "v"}
					}
					r := runBig(t, list, send, stdin, args...)
					switch {
					case shape != "JSON" || strings.HasPrefix(way, "document"):
					case strings.HasPrefix(way, "secret") || w.most == secret:
						w.most = each
					default:
						w.most = values
					}
					times := float64(r.allocated) / bigSize
					t.Logf("exit %d, %.1f times its size", r.code, times)
					if times > float64(w.most) {
						t.Errorf("allocated %.1f times the size of the text, want at most %d; exit %d, stderr %.200q", times, w.most, r.code, r.stderr)
					}
				})
			}
		}
	}
	t.Run("answer with an error", func(t *testing.T) {
		data, _ := json.Marshal(map[string]any{"probeJ": map[string]any{"id": texts["words"]}})
		r := runBig(t, list, func(context.Context, *cobra.Command, Request) (*Response, error) {
			return &Response{Data: data, Errors: []GraphQLError{{Message: "no word7919"}}}, nil
		}, "", "probe-j", "1")
		times := float64(r.allocated) / bigSize
		t.Logf("exit %d, %.1f times its size", r.code, times)
		if times > values {
			t.Errorf("allocated %.1f times the size of the answer, want at most %d; exit %d, stderr %.200q", times, values, r.code, r.stderr)
		}
	})
}

// H64: stdin that cannot start a JSON value is refused at its first bytes:
// a stream that never ends ("yes |") is not read to its end.
func TestStdinThatIsNoJSONIsRefusedAtOnce(t *testing.T) {
	list := waysList(t)
	never := func(context.Context, *cobra.Command, Request) (*Response, error) {
		t.Error("sent")
		return nil, nil
	}
	for _, args := range []string{"probe-j -", "probe-input --input-json -", "secret-j --v-stdin"} {
		for _, start := range []string{"y\n", "  \n y\n", "é", "<html>", "\xef\xbb\xbfy", "}"} {
			r := runBig(t, list, never, start+strings.Repeat("y\n", bigSize/2), strings.Fields(args)...)
			if r.code != 2 || !strings.Contains(r.stderr, "is not JSON") || r.took > 1<<16 {
				t.Errorf("%s with stdin %q: exit %d after %d bytes, stderr %.200q", args, start, r.code, r.took, r.stderr)
			}
			// The same words, and the same byte, as for a file read whole.
			at, ok := strings.CutSuffix(args, " -")
			if !ok {
				continue
			}
			file := filepath.Join(t.TempDir(), "f")
			if err := os.WriteFile(file, []byte(start), 0o600); err != nil {
				t.Fatal(err)
			}
			if whole := runBig(t, list, never, "", strings.Fields(at+" @"+file)...); whole.stderr != r.stderr {
				t.Errorf("%s with %q: %q by stdin, %q by file", args, start, r.stderr, whole.stderr)
			}
		}
	}
}
