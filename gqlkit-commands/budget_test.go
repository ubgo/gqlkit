package commands_test

import (
	"fmt"
	"io"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

// The budgets here are of memory asked for and bytes read, never of time: they
// are the same on a busy machine. None of these tests is parallel, so what
// they count is their own.

// spent is what f asks of the memory, in bytes and in objects.
func spent(f func()) (size, objects float64) {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return float64(after.TotalAlloc - before.TotalAlloc), float64(after.Mallocs - before.Mallocs)
}

// words is n bytes of text in which nothing repeats.
func words(n int) string {
	var b strings.Builder
	for i := 0; b.Len() < n; i++ {
		fmt.Fprintf(&b, "%x ", uint64(i+1)*0x9E3779B97F4A7C15)
	}
	return b.String()[:n-1] + "z"
}

// H64: looking for a big secret in an error took 750 times its size, since
// every part of the secret was kept. A secret that the server quoted whole was
// compared once for each of its bytes: 1 MB had no end, which the time limit
// shows. That is no budget: a run that is right takes a fraction of a second.
func TestABigSecretInAnError(t *testing.T) { //nolint:paralleltest // it counts the memory of the process
	const size, most, unending = 1 << 20, 150, 2 * time.Minute
	text := words(size)
	s := &session{t: t, stdin: strings.NewReader(text), answer: func(asked) string {
		return `{"data":null,"errors":[{"message":` + quoted("cannot store "+text) + `}]}`
	}}
	code, done := 0, make(chan struct{})
	got, _ := spent(func() {
		go func() {
			defer close(done)
			code = s.run("variable", "set", "KEY", "--project", "x", "--value-stdin")
		}()
		select {
		case <-done:
		case <-time.After(unending):
			t.Fatal("the run does not end")
		}
	})
	if code != 1 || !strings.Contains(s.stderr.String(), "cannot store [redacted]") {
		t.Fatalf("exit %d: %.300s", code, s.stderr.String())
	}
	if got /= size; got > most {
		t.Errorf("a secret of 1 MB takes %.0f times its size, over the budget of %d", got, most)
	}
}

// endless is a stream that never ends, and counts what is read of it.
type endless struct{ read int }

func (e *endless) Read(b []byte) (int, error) {
	for i := range b {
		b[i] = 'x'
	}
	e.read += len(b)
	return len(b), nil
}

// I72: a secret from a stream that never ends took all the memory there is. A
// secret ends at 4 MiB, and JSON that starts wrong where it does (H64): all of
// it was read first.
func TestInputThatNeverEnds(t *testing.T) { //nolint:paralleltest // as above
	for name, tc := range map[string]struct {
		args []string
		says string
		most int
	}{
		"a secret": {[]string{"set", "KEY", "--project", "x", "--value-stdin"}, "is longer than", 4<<20 + 1},
		"JSON":     {[]string{"import", "--project", "x", "--items", "-"}, "is not JSON", 1 << 16},
	} {
		in := &endless{}
		s := &session{t: t, stdin: in}
		if code := s.run(append([]string{"variable"}, tc.args...)...); code != 2 || !strings.Contains(s.stderr.String(), tc.says) {
			t.Fatalf("%s: exit %d: %s", name, code, s.stderr.String())
		}
		if in.read > tc.most {
			t.Errorf("%s: %d bytes were read, over the budget of %d", name, in.read, tc.most)
		}
	}
}

// K63: a run and its help cost what their flags cost, once each.
func TestManyFlags(t *testing.T) { //nolint:paralleltest // as above
	const few, many = 250, 1000
	for _, last := range []string{"--help", "--dry-run"} {
		cost := map[int]float64{}
		for _, n := range []int{few, many} {
			args := []string{"wide"}
			for i := range n {
				args = append(args, fmt.Sprintf("--flag%d", i), "x")
			}
			root := &cobra.Command{Use: "acme"}
			var out, errs strings.Builder
			app, err := commands.New(root, commands.Settings{Name: "acme"}, commands.Options{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errs, Terminal: &commands.Terminal{}, Send: func(contextOf, cobraCommand, commands.Request) (*commands.Response, error) { return nil, io.EOF }})
			if err != nil {
				t.Fatal(err)
			}
			cmd := &cobra.Command{Use: "wide", Args: commands.Words(0)}
			flags := make([]*commands.Flag[string], n)
			for i := range flags {
				flags[i] = commands.StringFlag(cmd, fmt.Sprintf("flag%d", i), "one of many")
			}
			app.DryRun(cmd)
			read := 0
			app.Run(cmd, func(*commands.Ctx, []string) error {
				for _, f := range flags {
					if v, given, err := f.Get(); err == nil && given && v == "x" {
						read++
					}
				}
				return nil
			})
			if err := app.Add(cmd); err != nil {
				t.Fatal(err)
			}
			code := 0
			size, objects := spent(func() { code = app.Execute(append(args, last)) })
			if code != 0 || last == "--dry-run" && read != n || last == "--help" && !strings.Contains(out.String(), "--flag9 ") {
				t.Fatalf("exit %d, %d flags read: %s", code, read, errs.String())
			}
			cost[n] = size + objects
			t.Logf("%s with %d flags: %.0f bytes, %.0f objects", last, n, size, objects)
		}
		if grew := cost[many] / cost[few]; grew > 6 {
			t.Errorf("%s: %d flags cost %.1f times what %d do", last, many, grew, few)
		}
	}
}
