package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"tryit"

	"mockapi/graph"

	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/transport"
	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
)

// The variant tests build acme's list with one more hook than acme uses
// (noAgents, adminSwitch), mount it and run the walkthrough's blocks
// tagged for that hook, so the page shows what the hook really does.

// walkthrough is the page with the variants' blocks.
const walkthrough = "../../../../docs/commands/example-walkthrough.md"

// variantApp is the app's name in the variants' transcripts.
const variantApp = "acme"

// variant mounts acme's list built with one more hook and runs the
// blocks tagged tag against mockapi served in-process.
func variant(t *testing.T, tag string, hook func(*commandgen.Model) error) {
	t.Helper()
	page, err := os.ReadFile(walkthrough)
	if err != nil {
		t.Fatal(err)
	}
	runs, err := tryit.Runs(string(page), tag)
	if err != nil || len(runs) == 0 {
		t.Fatalf("%s: no transcript tagged %q (%v)", walkthrough, tag, err)
	}
	srv := handler.New(graph.NewExecutableSchema(graph.Config{Resolvers: &graph.Resolver{}}))
	srv.AddTransport(transport.POST{})
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	for _, r := range runs {
		if r.Args[0] != variantApp {
			t.Fatalf("%s: the test cannot run %q", r, r.Args[0])
		}
		var out bytes.Buffer
		stdin := ""
		if r.Stdin != nil {
			stdin = *r.Stdin
		}
		// A new list per run: Mount fills it in place.
		res, err := commandgen.Build(config(".."), append(options(), commandgen.Hook(hook))...)
		if err != nil {
			t.Fatal(err)
		}
		app := commands.MustMount(&cobra.Command{Use: variantApp}, res.Model.List, commands.Options{
			Send:  commands.HTTPSender(ts.URL, func(*http.Request) error { return nil }),
			Stdin: strings.NewReader(stdin), Stdout: &out, Stderr: &out, Terminal: &commands.Terminal{},
		})
		app.Handle("todo stats", func(*commands.Ctx) error { return nil })
		app.Hook("trace", func(*commands.HookCtx) error { return nil })
		app.Run(r.Args[1:])
		if got := r.Shown(out.String()); got != r.Want {
			t.Errorf("%s\n got:\n%s\nwant (the page):\n%s", r, got, r.Want)
		}
	}
}

func TestNoAgentsVariant(t *testing.T) { variant(t, "no-agents", noAgents) }

func TestAdminSwitchVariant(t *testing.T) { variant(t, "admin-switch", adminSwitch) }
