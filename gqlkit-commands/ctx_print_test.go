package commands

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// ctxPrintFormats are list-wide formats of every kind, some reading a
// field the printed rows have (key), some one they lack (id, name).
var ctxPrintFormats = map[string]*commandspec.Format{
	"ids":     {Kind: commandspec.FormatLines, Path: ".id"},
	"keys":    {Kind: commandspec.FormatLines, Path: ".key"},
	"card":    {Kind: commandspec.FormatTemplate, Text: "{{.key}} {{.count}}\n"},
	"each":    {Kind: commandspec.FormatTemplate, Text: "{{range .}}{{.key}}\n{{end}}"},
	"names":   {Kind: commandspec.FormatTemplate, Text: "{{range .}}{{.name}}\n{{end}}"},
	"env":     {Kind: commandspec.FormatKeyValue, Key: "key", Value: "count"},
	"nameenv": {Kind: commandspec.FormatKeyValue, Key: "name", Value: "count", Style: commandspec.KVShell},
	"gofmt":   {Kind: commandspec.FormatGo},
}

// ctxPrintValues are what a handler prints, by name.
var ctxPrintValues = map[string]any{
	"rows":   []any{map[string]any{"key": "ACTIVE", "count": 2}, map[string]any{"key": "DONE", "count": 1}},
	"object": map[string]any{"key": "ACTIVE", "count": 2},
	"plain":  7,
	"words":  []any{"a", "b"},
	"empty":  []any{},
	// one row per key in a table (KEY, then the inner fields)
	"keyed": map[string]any{"alice": map[string]any{"open": 1}, "bob": map[string]any{"open": 2}},
}

// ctxPrintFits is which formats can print which value: the others must be
// refused with exit 12, naming what the format reads.
var ctxPrintFits = map[string]map[string]bool{
	"rows":   {"json": true, "yaml": true, "table": true, "gofmt": true, "keys": true, "each": true, "env": true},
	"object": {"json": true, "yaml": true, "table": true, "gofmt": true, "keys": true, "card": true, "env": true},
	"plain":  {"json": true, "yaml": true, "table": true, "gofmt": true},
	"words":  {"json": true, "yaml": true, "table": true, "gofmt": true},
	"keyed":  {"json": true, "yaml": true, "table": true, "gofmt": true},
}

// TestCtxPrintChecksTheFormat (C6): a custom command's c.Print goes
// through the checks a generated command's answer does. Every format kind
// against a list of objects, one object, a plain value, a list of plain
// values and an empty list, as printed and through --jq '.': a format the
// value can fill prints something with exit 0; one that reads a field the
// rows lack, a field of a plain value or of a list is exit 12 (the
// handler's requests ran) naming what it reads, with nothing printed. An
// empty list prints nothing with exit 0 (JSON and YAML print []).
func TestCtxPrintChecksTheFormat(t *testing.T) {
	t.Parallel()
	list := genListWith(t, `type Query { ping: String! }`, commandgen.Config{}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Output.Formats = ctxPrintFormats
		m.Add(&commandspec.Command{Name: "stats", Kind: commandspec.KindCustom, Summary: "Print a value", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{
			"value": {Type: commandspec.CustomFlagString, Doc: "which value"},
		}}})
		return nil
	}))
	formats := []string{"json", "yaml", "table", "ids", "keys", "card", "each", "names", "env", "nameenv", "gofmt"}
	for name := range ctxPrintValues {
		for _, f := range formats {
			for _, jq := range []string{"", "."} {
				args := []string{"stats", "--value", name, "-o", f}
				if jq != "" {
					args = append(args, "--jq", jq)
				}
				e := newEnv(t, list)
				e.setup = func(a *App) {
					a.Handle("stats", func(c *Ctx) error { return c.Print(ctxPrintValues[c.Flags.String("value")]) })
					a.Format("gofmt", func(w io.Writer, data any) error {
						b, err := json.Marshal(data)
						if err != nil {
							return err
						}
						_, err = fmt.Fprintf(w, "%s\n", b)
						return err
					})
				}
				r := e.run("", args...)
				label := fmt.Sprintf("%s %q", name, args)
				switch {
				case name == "empty" && f != "card":
					if r.code != 0 || (f == "json" || f == "yaml") && !strings.Contains(r.stdout, "[]") {
						t.Errorf("%s: exit %d %q %s", label, r.code, r.stdout, r.stderr)
					}
				case ctxPrintFits[name][f]:
					if r.code != 0 || strings.TrimSpace(r.stdout) == "" {
						t.Errorf("%s: exit %d printing %q: %s", label, r.code, r.stdout, r.stderr)
					}
				default:
					if r.code != commandspec.ExitOutputFailed || r.stdout != "" || !strings.Contains(r.stderr, "cannot print this answer: it r") {
						t.Errorf("%s: exit %d %q %s, want exit 12 naming what the format reads", label, r.code, r.stdout, r.stderr)
					}
				}
			}
		}
	}
}

// TestJQResultsChecked (C6, its --jq side): a --jq result a format cannot
// fill is exit 12 naming what the format reads, never exit 0 with nothing
// printed, for a generated command as for c.Print.
func TestJQResultsChecked(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"many", "--jq", "map({key: .name})", "-o", "names"}, "which the rows do not have"},
		{[]string{"many", "--jq", ".[0].id", "-o", "names"}, "a row is a plain value"},
		{[]string{"one", "--id", "i1", "--jq", "{key: .id}", "-o", "card"}, "which the answer does not have"},
	} {
		s := &modelServer{schema: modelSchema(t, printSDL), total: 3}
		r := runModelApp(t, printList(t), s, nil, nil, tc.args...)
		if r.code != commandspec.ExitOutputFailed || r.stdout != "" || !strings.Contains(r.stderr, tc.want) {
			t.Errorf("%q: exit %d %q %s", tc.args, r.code, r.stdout, r.stderr)
		}
	}
}
