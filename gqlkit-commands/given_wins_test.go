package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// givenSDL has an argument of every kind a Source or a hook's default can
// fill: a string, an ID, a whole number, an enum, a file's text, JSON, a
// list, a secret and a secret JSON argument, an input object given whole,
// its fields (one secret, one two levels down) and a list of input
// objects.
const givenSDL = `
scalar JSON
enum Color { RED BLUE }
input Creds { user: String token: String }
input Conn { name: String size: Int secret: String creds: Creds }
type Query { master: String }
type Mutation {
  str(v: String): String
  id(v: ID): String
  num(v: Int): String
  enumOf(v: Color): String
  text(v: String): String
  json(v: JSON): String
  many(v: [String!]): String
  pass(v: String): String
  keys(v: JSON): String
  conn(input: Conn): String
  conns(inputs: [Conn!]): String
}
`

// givenCase is one argument given one way: the command line and stdin, or
// Ctx.Call's variables, and what is sent in place of what fills it.
type givenCase struct {
	name, field, arg string
	args             []string
	stdin            string
	call             map[string]any
	// filled is what fills the argument, as its flag's text; want is the
	// path of the value sent and the value as JSON.
	filled, path, want string
}

func givenCases(dir string) []givenCase {
	f := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			panic(err)
		}
		return p
	}
	mine, theirs := f("mine.txt", "MINE"), f("theirs.txt", "THEIRS")
	out := []givenCase{
		{name: "string", field: "str", arg: "v", args: []string{"--v", "MINE"}, filled: "THEIRS", path: "v", want: `"MINE"`},
		{name: "string word", field: "str", arg: "v", args: []string{"MINE"}, filled: "THEIRS", path: "v", want: `"MINE"`},
		{name: "id", field: "id", arg: "v", args: []string{"--v", "7"}, filled: "9", path: "v", want: `"7"`},
		{name: "int", field: "num", arg: "v", args: []string{"--v", "7"}, filled: "9", path: "v", want: `7`},
		{name: "enum", field: "enumOf", arg: "v", args: []string{"--v", "red"}, filled: "BLUE", path: "v", want: `"RED"`},
		{name: "file", field: "text", arg: "v", args: []string{"--v", mine}, filled: theirs, path: "v", want: `"MINE"`},
		{name: "file stdin", field: "text", arg: "v", args: []string{"--v", "-"}, stdin: "MINE", filled: theirs, path: "v", want: `"MINE"`},
		{name: "json", field: "json", arg: "v", args: []string{"--v", `{"m":1}`}, filled: `{"t":1}`, path: "v", want: `{"m":1}`},
		{name: "list", field: "many", arg: "v", args: []string{"--v", "a", "--v", "b"}, filled: "THEIRS", path: "v", want: `["a","b"]`},
		{name: "secret", field: "pass", arg: "v", args: []string{"--v-stdin"}, stdin: "MINE\n", filled: "THEIRS", path: "v", want: `"MINE"`},
		{name: "secret json", field: "keys", arg: "v", args: []string{"--v-stdin"}, stdin: `{"m":1}`, filled: `{"t":1}`, path: "v", want: `{"m":1}`},
		{name: "whole object", field: "conn", arg: "input", args: []string{"--input-json", `{"name":"MINE"}`}, filled: `{"name":"THEIRS"}`, path: "input", want: `{"name":"MINE"}`},
		{name: "list of objects", field: "conns", arg: "inputs", args: []string{"--inputs", `{"name":"MINE"}`}, filled: `{"name":"THEIRS"}`, path: "inputs", want: `[{"name":"MINE"}]`},
	}
	for _, c := range out {
		if c.field == "conns" || c.name == "string word" || c.name == "file stdin" {
			continue
		}
		var v any
		if err := json.Unmarshal([]byte(c.want), &v); err != nil {
			panic(err)
		}
		c.name, c.args, c.stdin, c.call = c.name+" Call", nil, "", map[string]any{c.arg: v}
		out = append(out, c)
	}
	// The fields of an input object: by their flag and by every way the
	// object's JSON comes in, null and a parent that is null included.
	for _, fld := range []struct{ path, mine, filled string }{
		{"name", `"MINE"`, "THEIRS"}, {"size", `7`, "9"}, {"secret", `"MINE"`, "THEIRS"}, {"creds.user", `"MINE"`, "THEIRS"}, {"creds.token", `"MINE"`, "THEIRS"}, {"name", `null`, "THEIRS"}, {"creds", `null`, "THEIRS"},
	} {
		obj := `{"` + strings.ReplaceAll(fld.path, ".", `":{"`) + `":` + fld.mine + strings.Repeat("}", 1+strings.Count(fld.path, "."))
		arg := "input." + fld.path
		if fld.path == "creds" {
			arg = "input.creds.token"
		}
		base := givenCase{field: "conn", arg: arg, filled: fld.filled, path: "input." + fld.path, want: fld.mine}
		add := func(way string, set func(c *givenCase)) {
			c := base
			c.name = "field " + fld.path + "=" + fld.mine + " " + way
			set(&c)
			out = append(out, c)
		}
		secret := strings.HasSuffix(arg, "secret") || strings.HasSuffix(arg, "token")
		if !secret {
			add("inline JSON", func(c *givenCase) { c.args = []string{"--input-json", obj} })
		}
		add("JSON stdin", func(c *givenCase) { c.args, c.stdin = []string{"--input-json", "-"}, obj })
		file := f(strings.ReplaceAll(fld.path, ".", "-")+fmt.Sprint(len(fld.mine))+".json", obj)
		add("JSON file", func(c *givenCase) { c.args = []string{"--input-json", "@" + file} })
		var whole map[string]any
		if err := json.Unmarshal([]byte(obj), &whole); err != nil {
			panic(err)
		}
		add("Call whole", func(c *givenCase) { c.call = map[string]any{"input": whole} })
		if fld.mine == "null" {
			continue
		}
		flag := strings.ReplaceAll(fld.path, "creds.", "")
		if secret {
			add("stdin", func(c *givenCase) { c.args, c.stdin = []string{"--" + flag + "-stdin"}, "MINE\n" })
		} else {
			add("flag", func(c *givenCase) { c.args = []string{"--" + flag, strings.Trim(fld.mine, `"`)} })
		}
	}
	return out
}

// Blind test 5, F1: a secret, file or input-field argument with a Source
// dropped what the person gave and sent the value or lookup instead. What
// is given wins for every kind of argument, by every way in, over every
// way the app fills one (a value from its default, the app's settings or
// a fallback query, a lookup, a hook's Default), whether or not the flag
// is hidden, and no lookup is sent for it. With nothing given the
// argument is filled as before.
func TestGivenValueWinsOverItsSource(t *testing.T) {
	matrix(t)
	t.Parallel()
	sources := []string{"value default", "value app", "value fallback", "lookup", "hook default"}
	for _, tc := range givenCases(t.TempDir()) {
		for _, src := range sources {
			for _, hidden := range []bool{false, true} {
				for _, given := range []bool{true, false} {
					if hidden && !given {
						continue // a hidden flag not given is no other case
					}
					what := fmt.Sprintf("%s over %s (hidden %v, given %v)", tc.name, src, hidden, given)
					runGiven(t, what, tc, src, hidden, given)
				}
			}
		}
	}
}

func runGiven(t *testing.T, what string, tc givenCase, src string, hidden, given bool) {
	t.Helper()
	two := 2
	filledJSON := json.RawMessage(tc.filled)
	if !json.Valid(filledJSON) || tc.field == "id" {
		filledJSON, _ = json.Marshal(tc.filled)
	}
	list := genListWith(t, givenSDL, commandgen.Config{InputObjects: commandgen.InputObjects{Flatten: &two}, Scalars: map[string]string{"JSON": commandspec.ArgJSON}}, commandgen.Hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Field("text").Arg("v").File = true
		m.Field("pass").Arg("v").Secret = true
		m.Field("keys").Arg("v").Secret = true
		m.Field("conn").Arg("input.secret").Secret = true
		m.Field("conn").Arg("input.creds.token").Secret = true
		c := m.Field(tc.field)
		a := c.Arg(tc.arg)
		if tc.name == "whole object" || tc.name == "whole object Call" {
			a = c.Whole("input")
		}
		if tc.name == "string word" {
			if err := m.Positional(c, "v"); err != nil {
				return err
			}
		}
		a.HiddenFlag = hidden
		switch src {
		case "lookup":
			m.Arguments["lk"] = &commandspec.ListBinding{Resolve: &commandspec.Resolve{Query: "query { master }", Pick: ".master"}}
			a.Source = &commandspec.ArgSource{Resolve: "lk"}
		case "hook default":
			if tc.field == "conns" || tc.field == "many" {
				filledJSON = json.RawMessage("[" + string(filledJSON) + "]")
			}
			if err := json.Unmarshal(filledJSON, &a.Default); err != nil {
				return err
			}
		default:
			v := &commandspec.Value{Flag: commandspec.Ptr("")}
			switch src {
			case "value default":
				v.Default = &tc.filled
			case "value fallback":
				v.Fallback = &commandspec.Fallback{Query: "query { master }", Pick: ".master"}
			}
			m.Values["fill"] = v
			a.Source = &commandspec.ArgSource{Value: "fill"}
			c.Values = append(c.Values, "fill")
		}
		m.Add(&commandspec.Command{Name: "probe call", Kind: commandspec.KindCustom, Summary: "Send through Ctx.Call", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		return nil
	}))
	decoded := decodeList(t, list)
	name := ""
	for _, c := range decoded.Commands {
		if c.Field == tc.field {
			name = c.Name
		}
	}
	var lookups int
	var sent map[string]any
	var errOut bytes.Buffer
	args := append(strings.Fields(name), tc.args...)
	if tc.call != nil {
		args = []string{"probe", "call"}
	}
	stdin := tc.stdin
	call := tc.call
	if !given {
		call, stdin = map[string]any{}, ""
		if tc.call == nil {
			args = strings.Fields(name)
		}
	}
	a, err := Mount(appRoot(), decoded, Options{
		Send: func(_ context.Context, _ *cobra.Command, req Request) (*Response, error) {
			if strings.Contains(req.Document, "master") {
				lookups++
				b, _ := json.Marshal(map[string]any{"master": filledJSON})
				if src == "value fallback" {
					b, _ = json.Marshal(map[string]any{"master": tc.filled})
				}
				return &Response{Data: b}, nil
			}
			b, _ := json.Marshal(req.Variables)
			_ = json.Unmarshal(b, &sent)
			return &Response{Data: json.RawMessage(`{"` + tc.field + `":"ok"}`)}, nil
		},
		Value: func(_ context.Context, _ *cobra.Command, name string) (string, bool, error) {
			return tc.filled, src == "value app" && name == "fill", nil
		},
		Stdin: strings.NewReader(stdin), Stdout: &bytes.Buffer{}, Stderr: &errOut, Terminal: &Terminal{},
	})
	if err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	a.Handle("probe call", func(c *Ctx) error {
		_, err := c.Call(name, call)
		return err
	})
	code := a.Run(args)
	var got any = sent
	for _, p := range strings.Split(tc.path, ".") {
		obj, _ := got.(map[string]any)
		got = obj[p]
	}
	text, _ := json.Marshal(got)
	if !given {
		if code != 0 || strings.Contains(string(text), "MINE") || sent == nil {
			t.Errorf("%s: exit %d, sent %v; want it filled: %s", what, code, sent, errOut.String())
		}
		return
	}
	if code != 0 || string(text) != tc.want {
		t.Errorf("%s: exit %d, sent %v; want %s at %s: %s", what, code, sent, tc.want, tc.path, errOut.String())
	}
	if lookups != 0 {
		t.Errorf("%s: sent %d lookups for a value that was given", what, lookups)
	}
}
