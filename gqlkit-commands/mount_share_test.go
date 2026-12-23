package commands

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// sharedList is a list that Mount would change if it worked in place:
// no App.Name (Mount takes the root's), defaults left unset (FillList), a
// nil command, argument and value (dropped), and a Go function.
func sharedList(t testing.TB) *commandspec.List {
	t.Helper()
	l := decodeList(t, genList(t, shopSDL, hook(shopSettings)))
	l.App.Name = ""
	l.Output.Pretty, l.Output.Unwrap, l.Output.Table = "", nil, commandspec.TableConfig{}
	l.Paging = commandspec.Paging{}
	l.Errors.HTTP = nil
	l.Hooks = commandspec.Hooks{}
	l.Commands = append(l.Commands, nil)
	l.Commands[0].Args = append(l.Commands[0].Args, nil)
	l.Commands[0].Aliases = nil
	l.Values["gone"] = nil
	l.Commands[0].Confirm = &commandspec.Confirm{If: func(map[string]any) bool { return false }}
	return l
}

// mountShared mounts l with a sender that answers order get.
func mountShared(l *commandspec.List, out, errOut *bytes.Buffer) (*App, error) {
	return Mount(appRoot(), l, Options{
		Send: func(context.Context, *cobra.Command, Request) (*Response, error) {
			return &Response{Data: []byte(`{"order":{"id":"5","number":"alice-5"}}`)}, nil
		},
		Stdout: out, Stderr: errOut, Terminal: &Terminal{},
	})
}

// TestMountLeavesTheListAlone: Mount works on its own copy of the list,
// so the list it was given is the same after it as before (deep), and a
// run changes nothing in it either. Blind test 4, E8.
func TestMountLeavesTheListAlone(t *testing.T) {
	l := sharedList(t)
	before := commandspec.Clone(l)
	if !commandspec.Equal(l, before) {
		t.Fatal("Clone is not equal to the list it copies")
	}
	var out, errOut bytes.Buffer
	a, err := mountShared(l, &out, &errOut)
	if err != nil {
		t.Fatal(err)
	}
	if code := a.Run([]string{"order", "get", "5"}); code != commandspec.ExitOK {
		t.Fatalf("order get: exit %d: %s", code, errOut.String())
	}
	if !commandspec.Equal(l, before) {
		t.Fatal("Mount or Run changed the list it was given; it must work on its own copy")
	}
}

// TestOneListMountedAtOnce mounts one list in many goroutines at once
// and runs a command in each: run it with -race (go test -race -run
// TestOneListMountedAtOnce). Blind test 4, E8.
func TestOneListMountedAtOnce(t *testing.T) {
	l := sharedList(t)
	var wg sync.WaitGroup
	errs := make(chan string, 16)
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var out, errOut bytes.Buffer
			a, err := mountShared(l, &out, &errOut)
			if err != nil {
				errs <- err.Error()
				return
			}
			if code := a.Run([]string{"order", "get", "5"}); code != commandspec.ExitOK || !strings.Contains(out.String(), "alice") {
				errs <- errOut.String()
			}
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
}
