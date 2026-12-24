package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

const halvesSDL = `
scalar JSON
input In { doc: String j: JSON pw: String tags: [String!] sub: In }
type Row { id: ID! name: String j: JSON pw: String }
type Query { rows: [Row!]! row: Row blob: JSON }
type Mutation {
  put(j: JSON): String  many(j: [JSON!]): String  object(in: In): String  objects(in: [In!]): String
  sealed(j: JSON!): String  valued(j: JSON): String
}
`

func halvesList(t *testing.T) *commandspec.List {
	return decodeList(t, genListWith(t, halvesSDL, commandgen.Config{Scalars: map[string]string{"JSON": commandspec.ArgJSON}}, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Hooks.Before = []commandspec.HookRef{{Hook: "edit", Commands: []string{"put"}}}
		m.Hooks.After = []commandspec.HookRef{{Hook: "look", Commands: []string{"row"}}}
		m.Field("sealed").Arg("j").Secret = true
		m.Secrets.Fields = append(m.Secrets.Fields, "Row.pw")
		if err := m.Fill(m.Field("valued"), "j", "pv"); err != nil {
			return err
		}
		m.Values["pv"].Flag = commandspec.Ptr("pv")
		m.Output.Formats = map[string]*commandspec.Format{
			"ids": {Kind: commandspec.FormatLines, Path: ".name"}, "whole": {Kind: commandspec.FormatLines, Path: "."},
			"env": {Kind: commandspec.FormatKeyValue, Key: "id", Value: "name", Style: "plain"},
			"tpl": {Kind: commandspec.FormatTemplate, Text: "{{range .}}{{.name}}\n{{end}}"}, "own": {Kind: commandspec.FormatGo},
		}
		m.Add(&commandspec.Command{Name: "probe", Kind: commandspec.KindCustom, Summary: "Go code", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Positional: []string{"how"}}})
		return nil
	})))
}

// halfTexts are JSON texts of a string that escapes half of a surrogate
// pair alone; wholeTexts are those next to it that are right.
var (
	halfTexts  = []string{`"pw-\ud83d"`, `"\uD83D-pw"`, `"pw-\ude00-x"`, `"\ud83d\ud83d\ude00"`, `"\ude00\ud83d"`, `"\\\ud83d"`, `"\ud83d\n\ude00"`, `"\ud83d\\ude00"`}
	wholeTexts = map[string]string{`"\ud83d\ude00"`: "\U0001F600", `"\uD83D\uDE00"`: "\U0001F600", `"\\ud83d"`: `\ud83d`, `"\\\\ud83d"`: `\\ud83d`, `"\ufffd"`: "\uFFFD", "\"\uFFFD\"": "\uFFFD", `"\ud7ff\ue000"`: "\ud7ff\ue000"}
)

// TestHalfASurrogatePairIsRefused (blind test 8, J77): JSON that escapes
// half of a surrogate pair was sent as U+FFFD with exit 0, a password too,
// and two such keys became one. Every way JSON comes in refuses it, as text
// that is not UTF-8 is, and sends nothing; a whole pair, a backslash and
// U+FFFD itself are sent as given.
func TestHalfASurrogatePairIsRefused(t *testing.T) {
	t.Parallel()
	list, dir := halvesList(t), t.TempDir()
	file := func(text string) string {
		f, err := os.CreateTemp(dir, "*.json")
		if err == nil {
			_, err = f.WriteString(text)
			err = errors.Join(err, f.Close())
		}
		if err != nil {
			t.Fatal(err)
		}
		return f.Name()
	}
	type run struct {
		args  []string
		stdin string
		tty   bool
		value string
		goVal any
		hook  any
	}
	do := func(r run) (int, string, string) {
		var out, errOut bytes.Buffer
		sent := ""
		a, err := Mount(appRoot(), list, Options{
			Send: func(_ context.Context, _ *cobra.Command, req Request) (*Response, error) {
				b, err := json.Marshal(req.Variables)
				sent = string(b)
				return &Response{Data: rootAnswer(req.Document)}, err
			},
			Value: func(context.Context, *cobra.Command, string) (string, bool, error) {
				return r.value, r.value != "", nil
			},
			Stdin: strings.NewReader(r.stdin), Stdout: &out, Stderr: &errOut, Terminal: &Terminal{In: r.tty, Err: r.tty},
		})
		if err != nil {
			t.Fatal(err)
		}
		a.Format("own", func(io.Writer, any) error { return nil })
		a.Hook("look", func(*HookCtx) error { return nil })
		a.Hook("edit", func(h *HookCtx) error {
			if r.hook != nil {
				h.Variables["j"] = r.hook
			}
			return nil
		})
		a.Handle("probe", func(c *Ctx) error {
			if c.Args[0] == "call" {
				_, err := c.Call("put", map[string]any{"j": r.goVal})
				return err
			}
			return c.Query("mutation($j: JSON) { put(j: $j) }", map[string]any{"j": r.goVal}, nil)
		})
		code := a.Run(r.args)
		return code, sent, out.String() + errOut.String()
	}
	doc := "mutation($j: JSON) { put(j: $j) }"
	// Each way takes any JSON value; obj is one inside an object's field.
	ways := func(v string) map[string]run {
		obj := `{"sub":{"j":` + v + `}}`
		return map[string]run{
			"flag": {args: []string{"put", "--j", v}}, "@file": {args: []string{"put", "--j", "@" + file(v)}}, "stdin": {args: []string{"put", "--j", "-"}, stdin: v},
			"list item":    {args: []string{"many", "--j", "1", "--j", v}},
			"object":       {args: []string{"object", "--in-json", obj}},
			"object @file": {args: []string{"object", "--in-json", "@" + file(obj)}}, "object stdin": {args: []string{"object", "--in-json", "-"}, stdin: obj},
			"object field": {args: []string{"object", "--j", v}},
			"objects":      {args: []string{"objects", "--in", "[" + obj + "]"}},
			"secret stdin": {args: []string{"sealed", "--j-stdin"}, stdin: v}, "secret prompt": {args: []string{"sealed"}, stdin: v + "\n", tty: true},
			"value flag": {args: []string{"valued", "--pv", v}}, "app value": {args: []string{"valued"}, value: v},
			"--var":       {args: []string{"api", "graphql", "--query", doc, "--var", "j=" + v}},
			"--var-stdin": {args: []string{"api", "graphql", "--query", doc, "--var-stdin", "j"}, stdin: v},
			"--file":      {args: []string{"api", "graphql", "--file", file(doc), "--var", "j=[" + v + "]"}},
			"Call":        {args: []string{"probe", "call"}, goVal: json.RawMessage(v)}, "Call nested": {args: []string{"probe", "call"}, goVal: map[string]any{"a": []json.RawMessage{json.RawMessage(v)}}},
			"Query": {args: []string{"probe", "query"}, goVal: json.RawMessage(v)}, "Query nested": {args: []string{"probe", "query"}, goVal: struct{ A []json.RawMessage }{[]json.RawMessage{json.RawMessage(v)}}},
			"before hook": {args: []string{"put", "--j", "1"}, hook: json.RawMessage(v)},
		}
	}
	for _, half := range halfTexts {
		for _, v := range []string{half, "{" + half + ":1}", `[{"a":[` + half + "]}]"} {
			for name, r := range ways(v) {
				for _, dry := range []bool{false, true} {
					if dry && r.hook != nil {
						continue // a dry run runs no hook
					}
					if dry {
						r.args = append(r.args, "--dry-run")
					}
					code, sent, said := do(r)
					if code != commandspec.ExitUsage || sent != "" || !strings.Contains(said, "is not UTF-8 text") || strings.Contains(said, "pw-") {
						t.Errorf("%s %s (dry run %v): exit %d, sent %s; want exit 2 saying it is not UTF-8 text: %s", name, v, dry, code, sent, said)
					}
				}
			}
		}
	}
	for v, text := range wholeTexts {
		want, _ := json.Marshal(text)
		for name, r := range ways(v) {
			if code, sent, said := do(r); code != 0 || !strings.Contains(strings.ReplaceAll(sent, `\ud83d\ude00`, "\U0001F600"), string(want)) && !strings.Contains(sent, v) {
				t.Errorf("%s %s: exit %d, sent %s; want %s: %s", name, v, code, sent, want, said)
			}
		}
	}
	// A text is a text: its backslash is one.
	if code, sent, said := do(run{args: []string{"object", "--doc", `x \ud83d`}}); code != 0 || !strings.Contains(sent, `"x \\ud83d"`) {
		t.Errorf("text flag: exit %d, sent %s: %s", code, sent, said)
	}
}

// TestHalfASurrogatePairInAnAnswer (J77): an answer that escapes half of a
// pair prints as the server wrote it where JSON goes out, --jq included, no
// key lost; every other format shows the escape as its six characters. A
// secret that holds one is masked wherever it stands.
func TestHalfASurrogatePairInAnAnswer(t *testing.T) {
	t.Parallel()
	list := halvesList(t)
	const secret = `s3c\ud83dret\ude00xx`
	row := `{"id":"1","name":"cut \ud83d","pw":"` + secret + `","j":{"\ud83d":1,"\ud83e":[2,"\ude00"],"\\ud83d":3}}`
	run := func(handler Handler, args ...string) (int, string, string) {
		var out, errOut bytes.Buffer
		a, err := Mount(appRoot(), list, Options{
			Send: func(_ context.Context, _ *cobra.Command, req Request) (*Response, error) {
				if strings.Contains(req.Document, "put") {
					return &Response{Errors: []GraphQLError{{Message: "bad s3c\uFFFDret\uFFFDxx, bad " + secret}}}, nil
				}
				if strings.Contains(req.Document, "blob") {
					return &Response{Data: json.RawMessage(`{"blob":[` + row + `]}`)}, nil
				}
				return &Response{Data: picked(req.Document, json.RawMessage(`{"rows":[`+row+`],"row":`+row+`}`))}, nil
			},
			Stdout: &out, Stderr: &errOut, Terminal: &Terminal{},
		})
		if err != nil {
			t.Fatal(err)
		}
		a.Format("own", func(w io.Writer, data any) error {
			b, err := json.Marshal(data)
			_, _ = w.Write(b)
			return err
		})
		if handler == nil {
			handler = func(*Ctx) error { return nil }
		}
		a.Hook("look", func(h *HookCtx) error {
			if strings.Contains(string(h.Data), "s3c") || strings.Contains(string(h.Data), `\ufffd`) {
				t.Errorf("the after hook sees %s", h.Data)
			}
			return nil
		})
		a.Hook("edit", func(*HookCtx) error { return nil })
		a.Handle("probe", handler)
		code := a.Run(args)
		return code, out.String(), errOut.String()
	}
	sel := []string{"--select", "id name j pw"}
	for _, c := range []struct {
		args []string
		want []string
	}{
		{[]string{"rows", "-o", "json"}, []string{`"cut \ud83d"`, `"\ud83d":1`, `"\ud83e":[2,"\ude00"]`, `"\\ud83d":3`}},
		{[]string{"rows", "--jq", ".[].name"}, []string{`"cut \ud83d"`}},
		{[]string{"rows", "--jq", ".[].j | length"}, []string{"3"}},
		{[]string{"rows", "--jq", ".[].j"}, []string{`"\ud83d":1`, `"\ud83e":[2,"\ude00"]`, `"\\ud83d":3`}},
		{[]string{"rows", "-o", "yaml"}, []string{`name: cut \ud83d`, `"\\\\ud83d": 1`, `"\\ud83e":`, `"\\ud83d": 3`}},
		{[]string{"rows", "-o", "table"}, []string{`cut \ud83d`}},
		{[]string{"row", "-o", "table", "--jq", ".name"}, []string{`cut \ud83d` + "\n"}},
		{[]string{"row", "-o", "table", "--jq", `.j`}, []string{`\UD83D`, `\\UD83D`}},
		{[]string{"rows", "-o", "ids"}, []string{`cut \ud83d` + "\n"}},
		{[]string{"rows", "-o", "whole"}, []string{`"name":"cut \ud83d"`, `"\ud83d":1`}},
		{[]string{"rows", "-o", "env"}, []string{`cut \ud83d`}},
		{[]string{"rows", "-o", "tpl"}, []string{`cut \ud83d` + "\n"}},
		{[]string{"rows", "-o", "own"}, []string{`"cut \\ud83d"`}},
		{[]string{"blob", "-o", "json"}, []string{`"cut \ud83d"`, `"\ud83d":1`}},
		{[]string{"api", "graphql", "--query", "{ rows { id name j } }"}, []string{`"cut \ud83d"`, `"\ud83d":1`}},
	} {
		args := c.args
		if args[0] != "blob" && args[0] != "api" {
			args = append(args, sel...)
		}
		code, out, stderr := run(nil, args...)
		if code != 0 || strings.ContainsRune(out, 0xFFFD) {
			t.Errorf("%q: exit %d, printed %s; want no U+FFFD: %s", c.args, code, out, stderr)
		}
		for _, w := range c.want {
			if !strings.Contains(out, w) {
				t.Errorf("%q printed %s; want %s in it", c.args, out, w)
			}
		}
		if args[0] != "blob" && strings.Contains(out, "s3c") {
			t.Errorf("%q printed the secret field: %s", c.args, out)
		}
	}
	// The secret in a field of its own is hidden from a hook in a longer text
	// too, and put back.
	was := row
	row = `{"id":"1","name":"` + secret + `!","pw":"` + secret + `","j":"\ud83d"}`
	if code, out, stderr := run(nil, "row", "-o", "json", "--select", "id name j pw"); code != 0 || !strings.Contains(out, `"j":"\ud83d"`) {
		t.Errorf("after a hook: exit %d, printed %s: %s", code, out, stderr)
	}
	row = was
	// What a handler makes of a secret it got, in each form Go holds it.
	for name, print := range map[string]func(c *Ctx, r *Result) error{
		"Raw":     func(c *Ctx, r *Result) error { return c.Print(r.Raw) },
		"decoded": func(c *Ctx, r *Result) error { var v any; return errors.Join(r.Decode(&v), c.Print(v)) },
		"one text": func(c *Ctx, r *Result) error {
			var v struct{ PW string }
			return errors.Join(r.Decode(&v), c.Print(map[string]any{"note": v.PW, v.PW: 1}))
		},
		"RawMessage": func(c *Ctx, r *Result) error {
			var v struct{ PW json.RawMessage }
			return errors.Join(r.Decode(&v), c.Print(map[string]any{"note": v.PW}))
		},
		"error": func(c *Ctx, r *Result) error { _, err := c.Call("put", nil); return err },
	} {
		_, out, stderr := run(func(c *Ctx) error {
			r, err := c.Call("row", nil)
			if err != nil {
				return err
			}
			return print(c, r)
		}, "probe", "x")
		if all := out + stderr; strings.Contains(all, "s3c") || all == "" {
			t.Errorf("%s: printed %s; want the secret masked", name, all)
		}
	}
}
