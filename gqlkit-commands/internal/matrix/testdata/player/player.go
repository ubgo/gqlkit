// Package player runs generated commands in this process and reports what each
// run did. It judges nothing: the test beside it does, from a model that knows
// neither the generator nor the library.
package player

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

// Run is one command line.
type Run struct {
	Command string
	Args    []string
	Stdin   string
	// Values are what the app's functions give, by their names, and Ends the
	// other ends one may have: "notset", "nil" or "lookup".
	Values map[string]json.RawMessage
	Ends   map[string]string
	// Answers are the server's, in order; the last one repeats. None: every
	// field is true.
	Answers []json.RawMessage
	// Server answers instead.
	Server *Server
	// Mask turns the mask mode on.
	Mask bool
}

// Seen is what a run did.
type Seen struct {
	Exit   int
	Sent   []json.RawMessage
	Out    string
	Err    string
	Called []string
	Panic  string
}

// App runs one command line with the commands of one generated package.
type App func(Run) Seen

// Of is the app of a generated package, whose Code type is its own; own sets
// the functions the app wrote itself.
func Of[C any](set commands.Settings, list map[string]func(*commands.App, C) *cobra.Command, own func(*C)) App {
	return func(r Run) (seen Seen) {
		defer func() {
			if p := recover(); p != nil {
				seen.Panic = fmt.Sprint(p)
			}
		}()
		var out, errs bytes.Buffer
		root := &cobra.Command{Use: "acme"}
		var code C
		own(&code)
		wire(reflect.ValueOf(&code).Elem(), r, &seen)
		app, err := commands.New(root, set, commands.Options{
			Stdin: strings.NewReader(r.Stdin), Stdout: &out, Stderr: &errs, Terminal: &commands.Terminal{},
			Now:         func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) },
			MaskSecrets: func() bool { return r.Mask },
			Send: func(_ context.Context, _ *cobra.Command, q commands.Request) (*commands.Response, error) {
				seen.Sent = append(seen.Sent, q.Variables)
				return answer(r, len(seen.Sent), q)
			},
		})
		if err != nil {
			panic(err)
		}
		if err := app.Add(list[r.Command](app, code)); err != nil {
			panic(err)
		}
		seen.Exit = app.Execute(append([]string{r.Command}, r.Args...))
		seen.Out, seen.Err = out.String(), errs.String()
		return seen
	}
}

func answer(r Run, n int, q commands.Request) (*commands.Response, error) {
	const runaway = 5000 // requests; a loop that never ends must not hang the test
	switch {
	case n > runaway:
		return nil, errors.New("the run never stops asking")
	case r.Server != nil:
		return r.Server.answer(q, n)
	case len(r.Answers) == 0:
		return &commands.Response{Status: 200, Data: json.RawMessage(`{"` + q.Operation + `":true}`)}, nil
	}
	var a struct {
		Data   json.RawMessage
		Errors []commands.GraphQLError
	}
	if err := json.Unmarshal(r.Answers[min(n, len(r.Answers))-1], &a); err != nil {
		return nil, err
	}
	return &commands.Response{Status: 200, Data: a.Data, Errors: a.Errors}, nil
}

// wire gives every function of a Code struct a body.
func wire(code reflect.Value, r Run, seen *Seen) {
	for i := range code.NumField() {
		if !code.Field(i).IsNil() {
			continue // the app's own
		}
		name, typ := code.Type().Field(i).Name, code.Field(i).Type()
		code.Field(i).Set(reflect.MakeFunc(typ, func(in []reflect.Value) []reflect.Value {
			seen.Called = append(seen.Called, name)
			if w, ok := in[0].Interface().(io.Writer); ok { // a format
				body, err := json.Marshal(in[1].Interface())
				if err == nil {
					_, err = fmt.Fprintf(w, "%v\n%s\n", in[1], body)
				}
				return []reflect.Value{fault(err)}
			}
			v := reflect.New(typ.Out(0))
			var err error
			switch r.Ends[name] {
			case "notset":
				err = commands.ErrNotSet
			case "lookup":
				err = commands.ErrDryRun
			case "":
				if raw := r.Values[name]; raw != nil {
					if err := json.Unmarshal(raw, v.Interface()); err != nil {
						panic(err)
					}
				}
			}
			if typ.NumOut() == 1 {
				return []reflect.Value{v.Elem()}
			}
			return []reflect.Value{v.Elem(), fault(err)}
		}))
	}
}

func fault(err error) reflect.Value {
	v := reflect.New(reflect.TypeFor[error]()).Elem()
	if err != nil {
		v.Set(reflect.ValueOf(err))
	}
	return v
}

// Main reads runs from stdin, a JSON value each, and writes what each did, in
// the same order.
func Main(apps map[string]App) {
	type job struct {
		App string
		Run
		done chan Seen
	}
	workers := runtime.GOMAXPROCS(0)
	todo, order := make(chan *job, workers), make(chan *job, 64*workers)
	var wait sync.WaitGroup
	for range workers {
		wait.Go(func() {
			for j := range todo {
				j.done <- apps[j.App](j.Run)
			}
		})
	}
	go func() {
		in := json.NewDecoder(os.Stdin)
		for {
			j := &job{done: make(chan Seen, 1)}
			if err := in.Decode(j); err != nil {
				if !errors.Is(err, io.EOF) {
					panic(err)
				}
				break
			}
			order <- j
			todo <- j
		}
		close(todo)
		close(order)
	}()
	out := json.NewEncoder(os.Stdout)
	for j := range order {
		if err := out.Encode(<-j.done); err != nil {
			panic(err)
		}
	}
	wait.Wait()
}
