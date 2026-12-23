package commands

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// setPlace is a place a page lists a closed set of values: the text between
// from and to. rows reads the first cell of each row there, some says the
// text names other things too, so only a missing value is a fault.
type setPlace struct {
	page, from, to string
	rows, some     bool
}

// setPlaces are the closed sets of commandspec (its slices of strings) and
// where the pages list them; a set with no place says why.
var setPlaces = map[string]struct {
	values []string
	at     []setPlace
	why    string
}{
	"KindValues":    {values: commandspec.KindValues, at: []setPlace{{page: "generator.md", from: "| `Kind` | `query`", to: " for a command"}}},
	"ArgKindValues": {values: commandspec.ArgKindValues, at: []setPlace{{page: "generator.md", from: "The flag's kind: ", to: "."}}},
	"ScalarKinds":   {values: commandspec.ScalarKinds, at: []setPlace{{page: "generator.md", from: "one of `commandspec.ScalarKinds` (", to: ")"}}},
	"MatchKinds":    {values: commandspec.MatchKinds, why: "the refusal names them"},
	"CacheValues":   {values: commandspec.CacheValues, at: []setPlace{{page: "values.md", from: "| `Cache` | ", to: "\n"}}},
	"CommaValues": {values: commandspec.CommaValues, at: []setPlace{
		{page: "generator.md", from: "which also split at commas: ", to: "."},
		{page: "example-walkthrough.md", from: "which list flags also split at commas: ", to: ";"},
	}},
	"PrettyValues":      {values: commandspec.PrettyValues, at: []setPlace{{page: "generator.md", from: "| `Output.Pretty` | ", to: "\n"}}},
	"TimeValues":        {values: commandspec.TimeValues, at: []setPlace{{page: "generator.md", from: "Times in tables: ", to: "."}}},
	"FormatKindValues":  {values: commandspec.FormatKindValues, at: []setPlace{{page: "output.md", from: "beside the built-ins (", to: "\n\nA paged command", some: true}}},
	"KVStyleValues":     {values: commandspec.KVStyleValues, at: []setPlace{{page: "output.md", from: "| Style | Writes", to: "\n\n", rows: true}}},
	"SecretsValues":     {values: commandspec.SecretsValues, at: []setPlace{{page: "generator.md", from: "| `Secrets` | `mask` | ", to: " for this"}}},
	"PagingValues":      {values: commandspec.PagingValues, at: []setPlace{{page: "generator.md", from: "The paging style the answer looks like (", to: ")"}}},
	"PagingStyleValues": {values: commandspec.PagingStyleValues, at: []setPlace{{page: "paging.md", from: "| Style | Arguments", to: "\n\n", rows: true}}},
	"ModeValues":        {values: commandspec.ModeValues, at: []setPlace{{page: "generator.md", from: "| `Mode` | ", to: "\n", some: true}}},
	"CustomFlagValues": {values: commandspec.CustomFlagValues, at: []setPlace{
		{page: "generator.md", from: "CustomFlag{Type (", to: ")"},
		{page: "runner.md", from: "`Type` one of ", to: ";"},
	}},
	"GlobalFlagValues":   {values: commandspec.GlobalFlagValues, why: "TestDocsListEveryTranslationFlag"},
	"BuiltinFormatNames": {values: commandspec.BuiltinFormatNames, why: "they are among FormatKindValues"},
	"EverywhereFlags":    {values: commandspec.EverywhereFlags, why: "flags.md speaks of its one flag"},
	"DefaultVerbs":       {why: "an open list, a setting of the app"},
	"HintSecretWords":    {why: "words of a hint"},
	"HintSecretKeys":     {why: "words of a hint"},
	"HintConfirmVerbs":   {why: "words of a hint"},
}

// Blind test 8 (J9): the reference listed the kinds of an argument without
// date, so a hook that switched on them missed date arguments. Every
// closed set of commandspec has a place in the pages that names exactly
// its values, or a reason; a set or a value added fails until it does.
func TestDocsListEveryValueOfASet(t *testing.T) {
	t.Parallel()
	sets, consts := specSets(t)
	for _, name := range sets {
		if _, ok := setPlaces[name]; !ok {
			t.Errorf("commandspec.%s is in no page: add it to setPlaces with its place, or the reason it has none", name)
		}
	}
	for name, set := range setPlaces {
		if !slices.Contains(sets, name) {
			t.Errorf("setPlaces names %s, which commandspec does not have", name)
		}
		for _, at := range set.at {
			text := docSection(t, at.page, at.from)
			if at.from == "| `Kind` | `query`" {
				text = text[len("| `Kind` | "):]
			} else {
				text = text[len(at.from):]
			}
			text, _, ok := strings.Cut(text+"\n\n", at.to)
			if !ok {
				t.Errorf("%s: no %q after %q", at.page, at.to, at.from)
				continue
			}
			listed := docValues(text, at.rows, consts)
			for _, v := range set.values {
				if !slices.Contains(listed, v) {
					t.Errorf("%s, %q: the values of %s are listed without %s", at.page, at.from, name, v)
				}
			}
			for _, v := range listed {
				if !at.some && !slices.Contains(set.values, v) {
					t.Errorf("%s, %q: lists %s, which %s does not have", at.page, at.from, v, name)
				}
			}
		}
	}
}

// docValues are the values a text lists: its words in backquotes (a
// constant's name is its value), else its words between commas.
func docValues(text string, rows bool, consts map[string]string) []string {
	var out []string
	add := func(s string) {
		s = strings.Trim(strings.TrimPrefix(s, "commandspec."), `"`)
		if v, ok := consts[s]; ok {
			s = v
		}
		if s != "" {
			out = append(out, s)
		}
	}
	if rows {
		_, below, _ := strings.Cut(text, "|---")
		for _, line := range strings.Split(below, "\n")[1:] {
			cells := strings.Split(line, "|")
			if len(cells) > 1 {
				for i, s := range strings.Split(cells[1], "`") {
					if i%2 == 1 {
						add(s)
					}
				}
			}
		}
		return out
	}
	if !strings.Contains(text, "`") {
		for _, s := range strings.Split(text, ", ") {
			add(s)
		}
		return out
	}
	for i, s := range strings.Split(text, "`") {
		if i%2 == 1 {
			add(s)
		}
	}
	return out
}

// specSets are the names of commandspec's slices of strings, and the value
// of each of its string constants by name.
func specSets(t *testing.T) (sets []string, consts map[string]string) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("..", "gqlkit", "pkg", "commandspec", "*.go"))
	if err != nil || len(files) == 0 {
		t.Fatalf("commandspec sources: %v", err)
	}
	consts = map[string]string{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range file.Decls {
			gen, ok := d.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, s := range gen.Specs {
				spec, ok := s.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for i, id := range spec.Names {
					if i >= len(spec.Values) || !id.IsExported() {
						continue
					}
					switch v := spec.Values[i].(type) {
					case *ast.BasicLit:
						if s, err := strconv.Unquote(v.Value); err == nil && v.Kind == token.STRING {
							consts[id.Name] = s
						}
					case *ast.CompositeLit:
						if a, ok := v.Type.(*ast.ArrayType); ok && a.Len == nil {
							if el, ok := a.Elt.(*ast.Ident); ok && el.Name == "string" {
								sets = append(sets, id.Name)
							}
						}
					}
				}
			}
		}
	}
	return sets, consts
}
