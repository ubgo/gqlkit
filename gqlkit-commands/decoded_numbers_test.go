package commands

import (
	"context"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
)

// serverNumbers are numbers a float64 rounds or writes another way.
var serverNumbers = []string{"9007199254740993", "-9007199254740993", "98765432109876543210", "12345678901.123456789", "1.10", "1.0", "1e3", "2.50E-7", "0", "7"}

// decodedInto are the Go values app code decodes an answer {"n": number}
// into, each with its number.
var decodedInto = map[string]func() (into any, number func() any){
	"any":              func() (any, func() any) { var v any; return &v, func() any { return v.(map[string]any)["n"] } },
	"a map":            func() (any, func() any) { var v map[string]any; return &v, func() any { return v["n"] } },
	"a struct of any":  func() (any, func() any) { var v struct{ N any }; return &v, func() any { return v.N } },
	"a map of structs": func() (any, func() any) { var v map[string]*any; return &v, func() any { return *v["n"] } },
}

// TestDecodedNumbersKeepTheirDigits (blind test 9, K26): c.Query and
// Result.Decode into an any gave a float64, so c.Print wrote another id than
// the server's and the next c.Call acted on it. Every number x what it is
// decoded into x how it came prints and is sent with the server's digits.
func TestDecodedNumbersKeepTheirDigits(t *testing.T) {
	t.Parallel()
	list := genListWith(t, `scalar BigInt type Row { n: BigInt } type Query { row: Row } type Mutation { drop(n: BigInt): Boolean }`,
		commandgen.Config{}, hook(func(m *commandgen.Model) error {
			m.App.Name = "acme"
			m.Add(runCommand(nil))
			return nil
		}))
	came := map[string]func(c *Ctx, into any) error{
		"c.Query": func(c *Ctx, into any) error { return c.Query("{ n }", nil, into) },
		"Result.Decode": func(c *Ctx, into any) error {
			res, err := c.Call("row", nil)
			if err != nil {
				return err
			}
			return res.Decode(into)
		},
	}
	for name, get := range came {
		for as, target := range decodedInto {
			for _, n := range serverNumbers {
				e, sent := newEnv(t, list), ""
				send := func(_ context.Context, _ *cobra.Command, req Request) (*Response, error) {
					vars, err := json.Marshal(req.Variables)
					switch {
					case strings.Contains(req.Document, "drop"):
						sent = string(vars)
						return &Response{Data: json.RawMessage(`{"drop":true}`)}, err
					case strings.Contains(req.Document, "row"):
						return &Response{Data: json.RawMessage(`{"row":{"n":` + n + `}}`)}, err
					}
					return &Response{Data: json.RawMessage(`{"n":` + n + `}`)}, err
				}
				e.setup = func(a *App) {
					answersWith(a, send)
					a.Handle("run", func(c *Ctx) error {
						into, number := target()
						if err := get(c, into); err != nil {
							return err
						}
						if _, err := c.Call("drop", map[string]any{"n": number()}); err != nil {
							return err
						}
						return c.Print(map[string]any{"n": number()})
					})
				}
				r := e.run("", "run")
				if want := `{"n":` + n + "}\n"; r.code != 0 || r.stdout != want {
					t.Errorf("%s into %s: exit %d, %q, want %q %s", name, as, r.code, r.stdout, want, r.stderr)
				}
				if want := `{"n":` + n + "}"; r.code == 0 && sent != want {
					t.Errorf("%s into %s: sent %s, want %s", name, as, sent, want)
				}
			}
		}
	}
}

// An error the server sent keeps its numbers too, for a hook and for the
// code read of it.
func TestErrorNumbersKeepTheirDigits(t *testing.T) {
	t.Parallel()
	for _, n := range serverNumbers {
		var e GraphQLError
		sent := `{"code":` + n + `,"extensions":{"code":` + n + `},"message":"no","path":["a",0]}`
		if err := json.Unmarshal([]byte(sent), &e); err != nil {
			t.Fatal(err)
		}
		if _, isFloat := e.Path[1].(float64); !isFloat {
			t.Errorf("a list index of a path is %T, a float64 before", e.Path[1])
		}
		b, err := json.Marshal(e)
		if err != nil || string(b) != sent {
			t.Errorf("%s: %v\n%s", sent, err, b)
		}
	}
}

// Decode takes one JSON value, as json.Unmarshal does.
func TestDecodeRefusesMoreThanOneValue(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{`{"a":1} {"a":2}`, `{"a":1}]`, `{"a":`, ""} {
		var v any
		if err := (&Result{Raw: json.RawMessage(raw)}).Decode(&v); err == nil {
			t.Errorf("%q decoded as %v", raw, v)
		}
	}
	var typed *json.UnmarshalTypeError
	var n struct{ A int }
	if err := (&Result{Raw: json.RawMessage(`{"a":"x"}`)}).Decode(&n); !errors.As(err, &typed) {
		t.Errorf("a wrong type: %v", err)
	}
	if err := (&Result{Raw: json.RawMessage(" {\"a\":1}\n")}).Decode(&n); err != nil || n.A != 1 {
		t.Errorf("spaces around it: %v %v", n, err)
	}
}

// untyped is the type of a variable that json.Unmarshal rounds numbers in.
var untyped = regexp.MustCompile(`\bany\b|interface\{\}`)

// TestExamplesDecodeWithTheServersDigits: no Go code an app copies (the
// examples and the code of the guides) decodes JSON into an any with
// json.Unmarshal, which rounds an id past 2^53. The runner's own code
// neither.
func TestExamplesDecodeWithTheServersDigits(t *testing.T) {
	t.Parallel()
	seen := 0
	for _, glob := range []string{"*.go", "../examples/commands/*/*.go", "../examples/commands/*/*/*.go", "../docs/commands/*.md", "../docs/choosing/*.md"} {
		files, err := filepath.Glob(glob)
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range files {
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			b, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			sources := []string{string(b)}
			if strings.HasSuffix(file, ".md") {
				sources = nil
				for _, block := range regexp.MustCompile("(?s)```go\n(.*?)```").FindAllStringSubmatch(string(b), -1) {
					code := block[1]
					if !strings.HasPrefix(code, "package ") && !strings.Contains(code, "\npackage ") {
						code = "package p\n" + code
					}
					sources = append(sources, code)
				}
			}
			for _, src := range sources {
				for _, bad := range roundedIn(src) {
					t.Errorf("%s: json.Unmarshal into %s, an any: a json.Decoder with UseNumber (or Result.Decode) keeps the digits", file, bad)
				}
				seen += strings.Count(src, "json.Unmarshal")
			}
		}
	}
	if seen < 10 {
		t.Errorf("only %d uses of json.Unmarshal seen", seen)
	}
	if got := roundedIn("package p\nfunc f(b []byte) { var v map[string]any; _ = json.Unmarshal(b, &v) }"); len(got) != 1 {
		t.Errorf("the check finds %v in a function that rounds", got)
	}
}

// roundedIn are the variables of a source declared with an any and filled by
// json.Unmarshal. Source that is no whole Go file has none.
func roundedIn(src string) []string {
	f, err := parser.ParseFile(token.NewFileSet(), "", src, parser.SkipObjectResolution)
	if err != nil {
		return nil
	}
	var out []string
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		loose := map[string]bool{}
		ast.Inspect(fn, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.ValueSpec:
				if x.Type != nil && untyped.MatchString(src[x.Type.Pos()-1:x.Type.End()-1]) {
					for _, name := range x.Names {
						loose[name.Name] = true
					}
				}
			case *ast.CallExpr:
				sel, ok := x.Fun.(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "Unmarshal" || len(x.Args) != 2 {
					return true
				}
				if to, ok := x.Args[1].(*ast.UnaryExpr); ok {
					if id, ok := to.X.(*ast.Ident); ok && loose[id.Name] {
						out = append(out, id.Name)
					}
				}
			}
			return true
		})
	}
	return out
}
