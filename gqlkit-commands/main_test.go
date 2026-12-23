package commands

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestMain removes the testapp binary the catalog and robustness suites
// built, pass or fail, and checks that the whole run (generator and runner)
// changed no exported slice or map of commandspec: they are shared by every
// list in a program and read-only.
func TestMain(m *testing.M) {
	if signal.Ignored(os.Interrupt) {
		// A shell that starts the suite in the background (go test &) has
		// it ignore Ctrl-C, and the programs it starts would too. One it
		// listens to is given to them as usual.
		signal.Notify(make(chan os.Signal, 1), os.Interrupt)
	}
	before := fmt.Sprint(sharedState())
	code := m.Run()
	if after := fmt.Sprint(sharedState()); after != before {
		fmt.Fprintf(os.Stderr, "the run changed a shared slice or map of commandspec:\nbefore %s\nafter  %s\n", before, after)
		code = 1
	}
	if testappDir != "" {
		_ = os.RemoveAll(testappDir)
	}
	os.Exit(code)
}

// matrix marks a test that walks thousands of runs, one after the other. The
// race detector makes it five times slower and has nothing to find in it, so
// the race pass skips it (go test -race -short); the pass without -race, which
// CI and task check make too, runs it whole.
func matrix(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("a matrix of runs: the pass without -short has it")
	}
}

// sharedState is every exported slice and map of commandspec by name.
func sharedState() map[string]any {
	return map[string]any{
		"ArgKindValues": commandspec.ArgKindValues, "BuiltinFormatNames": commandspec.BuiltinFormatNames, "CacheValues": commandspec.CacheValues,
		"CommaValues": commandspec.CommaValues, "CustomFlagValues": commandspec.CustomFlagValues,
		"DefaultHTTPExits": commandspec.DefaultHTTPExits, "DefaultVerbs": commandspec.DefaultVerbs, "ExitNames": commandspec.ExitNames, "ExitSubCodes": commandspec.ExitSubCodes,
		"FormatKindValues": commandspec.FormatKindValues, "GlobalFlagValues": commandspec.GlobalFlagValues, "EverywhereFlags": commandspec.EverywhereFlags, "HintConfirmVerbs": commandspec.HintConfirmVerbs,
		"HintSecretWords": commandspec.HintSecretWords, "HintSecretKeys": commandspec.HintSecretKeys, "KVStyleValues": commandspec.KVStyleValues, "KindValues": commandspec.KindValues,
		"ModeValues": commandspec.ModeValues, "PagingStyleValues": commandspec.PagingStyleValues, "PagingValues": commandspec.PagingValues,
		"MatchKinds": commandspec.MatchKinds, "PrettyValues": commandspec.PrettyValues, "ScalarKinds": commandspec.ScalarKinds,
		"SecretsValues": commandspec.SecretsValues, "TimeValues": commandspec.TimeValues, "Placeholder": commandspec.Placeholder,
	}
}

// TestSharedStateIsComplete: a new exported variable of commandspec is
// watched by TestMain too.
func TestSharedStateIsComplete(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("../gqlkit/pkg/commandspec/*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no commandspec sources (%v)", err)
	}
	state := sharedState()
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok || g.Tok != token.VAR {
				continue
			}
			for _, s := range g.Specs {
				for _, n := range s.(*ast.ValueSpec).Names {
					if _, ok := state[n.Name]; n.IsExported() && !ok {
						t.Errorf("sharedState misses commandspec.%s", n.Name)
					}
				}
			}
		}
	}
}
