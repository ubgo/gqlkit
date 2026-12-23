package main

import (
	"bytes"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"examples/commands/output/cmdlist"
	"examples/commands/output/fakeapi"
	"examples/commands/output/names"
	"tryit"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestGeneratedCodeIsFresh fails when cmdlist is stale (run `go run
// ./gen`), and checks the compiled List() is the very model the hooks
// built.
func TestGeneratedCodeIsFresh(t *testing.T) {
	res, err := commandgen.Build(config(".."), options()...)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range res.Files {
		have, err := os.ReadFile(filepath.Join("..", "cmdlist", name))
		if err != nil || !bytes.Equal(have, want) {
			t.Errorf("cmdlist/%s is stale: run `go run ./gen`", name)
		}
	}
	if got := cmdlist.List(); !commandspec.Equal(got, res.Model.List) {
		t.Error("cmdlist.List() differs from the generated model")
	}
}

// TestJSONLook runs the guide's transcripts tagged json-look against a
// list built with the jsonLook hook added, in-process, in a pipe.
func TestJSONLook(t *testing.T) {
	res, err := commandgen.Build(config(".."), append(options(), commandgen.Hook(jsonLook))...)
	if err != nil {
		t.Fatal(err)
	}
	page, err := os.ReadFile("../../../../docs/commands/output.md")
	if err != nil {
		t.Fatal(err)
	}
	runs, err := tryit.Runs(string(page), "json-look")
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) == 0 {
		t.Fatal("no json-look transcript in the guide")
	}
	srv := httptest.NewServer(fakeapi.New(nil))
	t.Cleanup(srv.Close)
	for _, r := range runs {
		args, err := r.AppArgs(names.AppName)
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		app, err := commands.Mount(&cobra.Command{Use: names.AppName}, res.Model.List, commands.Options{
			Send:   commands.HTTPSender(srv.URL, nil),
			Stdout: &out, Stderr: &out,
			Terminal: &commands.Terminal{},
		})
		if err != nil {
			t.Fatal(err)
		}
		// Run refuses a list whose Go parts are not registered; these
		// transcripts use neither.
		app.Format(names.FormatMarkdown, func(io.Writer, any) error { return nil })
		app.Handle(names.CommandVariableValue, func(*commands.Ctx) error { return nil })
		app.Run(args)
		if out.String() != r.Want {
			t.Errorf("%s\n got:\n%s\nwant (the page):\n%s", r, out.String(), r.Want)
		}
	}
}
