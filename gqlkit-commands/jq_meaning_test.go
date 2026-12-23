package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// jqMeaningFormats are a list-wide format of every kind, each written to
// print a plain value, a list of plain values or a list of rows, so a
// --jq result prints in each where it can.
var jqMeaningFormats = map[string]*commandspec.Format{
	"self":  {Kind: commandspec.FormatLines, Path: "."},
	"tmpl":  {Kind: commandspec.FormatTemplate, Text: `{{if eq (printf "%T" .) "[]interface {}"}}{{range .}}{{.}}` + "\n" + `{{end}}{{else}}{{.}}` + "\n" + `{{end}}`},
	"kv":    {Kind: commandspec.FormatKeyValue, Key: "id", Value: "id"},
	"gofmt": {Kind: commandspec.FormatGo},
}

// jqMeaningTokens is what a run printed, read back the same way for every
// format: each element of a list (or the one value), a row as its values.
func jqMeaningTokens(t *testing.T, format, stdout string) []string {
	t.Helper()
	var vals []any
	switch format {
	case "", "json", "gofmt":
		dec := json.NewDecoder(strings.NewReader(stdout))
		dec.UseNumber()
		for {
			var v any
			if err := dec.Decode(&v); errors.Is(err, io.EOF) {
				break
			} else if err != nil {
				t.Fatalf("%s output is not JSON: %q", format, stdout)
			}
			vals = append(vals, v)
		}
	case "yaml":
		var v any
		if err := yaml.Unmarshal([]byte(stdout), &v); err != nil {
			t.Fatalf("yaml output: %v in %q", err, stdout)
		}
		vals = append(vals, v)
	default:
		lines := strings.Split(strings.TrimRight(stdout, "\n"), "\n")
		if format == "table" && len(lines) > 0 && strings.HasPrefix(lines[0], "ID") {
			lines = lines[1:] // the header of rows
		}
		var out []string
		for _, l := range lines {
			l = strings.TrimSpace(l)
			var row map[string]any
			switch {
			case format == "kv":
				_, l, _ = strings.Cut(l, "=")
			case strings.HasPrefix(l, "map[") && strings.HasSuffix(l, "]"):
				// a template's {{.}} of a row: map[id:id-1]
				var vals []string
				for _, kv := range strings.Fields(l[4 : len(l)-1]) {
					_, v, _ := strings.Cut(kv, ":")
					vals = append(vals, v)
				}
				l = strings.Join(vals, ",")
			case json.Unmarshal([]byte(l), &row) == nil:
				vals = append(vals, row)
				continue
			}
			out = append(out, l)
		}
		if len(vals) == 0 {
			return out
		}
		for _, v := range vals {
			out = append(out, jqMeaningToken(v))
		}
		return out
	}
	var out []string
	for _, v := range vals {
		if l, ok := v.([]any); ok {
			for _, x := range l {
				out = append(out, jqMeaningToken(x))
			}
			continue
		}
		out = append(out, jqMeaningToken(v))
	}
	return out
}

// jqMeaningToken is one printed value: a row as its values in key order.
func jqMeaningToken(x any) string {
	m, ok := x.(map[string]any)
	if !ok {
		return fmt.Sprint(x)
	}
	parts := []string{}
	for _, k := range slices.Sorted(maps.Keys(m)) {
		parts = append(parts, fmt.Sprint(m[k]))
	}
	return strings.Join(parts, ",")
}

// TestJQSeesOneValueEverywhere (C1): --jq has one meaning whatever stdout
// is and whatever format prints its result. Every paging style, with and
// without --all, on a terminal and in a pipe, with Output.Unwrap on and
// off, in every format kind: a jq over the whole list (length, map(.id),
// map({id})) and over one item (.[0].id) gives the same values wherever
// the result is printable. Under --all those are the values of the whole
// list, worked out from the request alone. A result a format cannot print
// fails with exit 12 (the request ran), or with exit 2 and nothing sent
// where the document shows it, never exit 0 with nothing or exit 2 after
// sending.
func TestJQSeesOneValueEverywhere(t *testing.T) {
	matrix(t)
	t.Parallel()
	const total = 7 // two pages of matrixPageSize under --all
	ids := make([]string, total)
	for i := range ids {
		ids[i] = fmt.Sprint("id-", i+1)
	}
	exprs := []struct {
		jq   string
		want []string // under --all
	}{
		{"length", []string{fmt.Sprint(total)}},
		{"map(.id)", ids},
		{"map({id})", ids},
		{".[0].id", ids[:1]},
	}
	formats := []string{"json", "", "yaml", "table", "self", "tmpl", "kv", "gofmt"}
	for _, field := range []string{"relay", "cursor", "offset", "number"} {
		var op pagedOp
		for _, o := range pagedOps {
			if o.field == field {
				op = o
			}
		}
		for _, unwrap := range []bool{true, false} {
			list := genListWith(t, pagingSDL, commandgen.Config{}, hook(func(m *commandgen.Model) error {
				m.App.Name, m.Paging.PageSize = "acme", matrixPageSize
				m.Output.Formats = jqMeaningFormats
				m.Output.Unwrap = commandspec.Ptr(unwrap)
				return m.Edit(op.field, func(c *commandspec.Command) error { return m.Page(c, op.spec) })
			}))
			l := decodeList(t, list)
			for _, all := range []bool{true, false} {
				for _, ex := range exprs {
					var canon []string
					canonCode := -1
					for _, tty := range []bool{false, true} {
						for _, f := range formats {
							args := []string{op.field, "--jq", ex.jq}
							if all {
								args = append(args, "--all")
							}
							if f != "" {
								args = append(args, "-o", f)
							}
							s := &modelServer{schema: modelSchema(t, pagingSDL), total: total}
							r := runModelApp(t, l, s, func(a *App) {
								a.Format("gofmt", func(w io.Writer, data any) error {
									b, err := json.Marshal(data)
									if err != nil {
										return err
									}
									_, err = fmt.Fprintf(w, "%s\n", b)
									return err
								})
							}, func(o *Options) { o.Terminal = &Terminal{Out: tty} }, args...)
							name := fmt.Sprintf("unwrap=%v tty=%v %q", unwrap, tty, args)
							if r.code != 0 {
								if r.code != commandspec.ExitOutputFailed && (r.code != commandspec.ExitUsage || len(s.requests) > 0) {
									t.Errorf("%s: exit %d, want 0, 12, or 2 with nothing sent: %s", name, r.code, r.stderr)
								}
								if f == "json" && !tty {
									canonCode = r.code
								}
								continue
							}
							if strings.TrimSpace(r.stdout) == "" {
								t.Errorf("%s: exit 0 with nothing printed", name)
								continue
							}
							got := jqMeaningTokens(t, f, r.stdout)
							switch {
							case all && !slices.Equal(got, ex.want):
								t.Errorf("%s: printed %q, want the whole list's %q", name, got, ex.want)
							case f == "json" && !tty:
								canon = got
							case !all && canon != nil && !slices.Equal(got, canon):
								t.Errorf("%s: printed %q, the pipe's JSON printed %q", name, got, canon)
							case !all && canonCode > 0:
								t.Errorf("%s: printed %q, the pipe's JSON failed with exit %d", name, got, canonCode)
							}
						}
					}
				}
			}
		}
	}
}
