package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// waysConfig binds the scalars of waysSDL.
var waysConfig = commandgen.Config{Scalars: map[string]string{"DateTime": commandspec.ArgTime, "Date": commandspec.ArgDate, "JSON": commandspec.ArgJSON}}

// H2: a literal a hook writes (an argument's Default, a field's, a named
// value's Default that fills an argument) is read by the rules of a flag:
// an age becomes a time, read at each run, an enum in any case its value.
// It was sent as written, so `Default = "7d"` failed every plain run with
// the API's own error. One the flag refuses fails generation, naming the
// setting.
func TestAppLiteralsAreReadAsFlags(t *testing.T) {
	matrix(t)
	t.Parallel()
	for _, tc := range waysCases {
		K := strings.ToUpper(tc.kind)
		field := tc.kind
		if field == "s" {
			field = "name"
		}
		ways := map[string]struct {
			set   func(m *commandgen.Model) error
			names string
			args  []string
			at    func(map[string]any) any
		}{
			"Default": {func(m *commandgen.Model) error { m.Field("probe" + K).Arg("v").Default = tc.data; return nil }, "Default", []string{"probe-" + tc.kind}, func(v map[string]any) any { return v["v"] }},
			"a field's Default": {func(m *commandgen.Model) error {
				m.Field("probeInput").Arg("input." + field).Default = tc.data
				return nil
			}, "Default", []string{"probe-input"}, func(v map[string]any) any {
				obj, _ := v["input"].(map[string]any)
				return obj[field]
			}},
		}
		if len(tc.words) == 1 && waysKinds[K] != "" {
			ways["a value's Default"] = struct {
				set   func(m *commandgen.Model) error
				names string
				args  []string
				at    func(map[string]any) any
			}{func(m *commandgen.Model) error {
				m.Values = map[string]*commandspec.Value{"pv": {Default: &tc.words[0]}}
				return m.Fill(m.Field("value"+K), "v", "pv")
			}, `Values["pv"].Default`, []string{"value-" + tc.kind}, func(v map[string]any) any { return v["v"] }}
		}
		for name, w := range ways {
			at := fmt.Sprintf("%s %#v as %s", tc.kind, tc.data, name)
			res, err := buildWith(t, waysSDL, waysConfig, hook(func(m *commandgen.Model) error {
				m.Add(&commandspec.Command{Name: "probe call", Kind: commandspec.KindCustom, Summary: "Unused", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
				return w.set(m)
			}))
			if tc.want == "" {
				if err == nil || !strings.Contains(err.Error(), w.names) {
					t.Errorf("%s: generation says %v; want a refusal that names %s", at, err, w.names)
				}
				continue
			}
			if err != nil {
				t.Errorf("%s: %v", at, err)
				continue
			}
			r := runWays(t, listJSON(t, res.Model.List), &waysCall{}, "", w.args...)
			if got, _ := json.Marshal(w.at(r.sent)); r.code != 0 || string(got) != tc.want {
				t.Errorf("%s: exit %d, sent %s, want %s: %s", at, r.code, got, tc.want, r.stderr)
			}
		}
	}
}

// H3: an argument's Choices are the only values it takes, for every kind
// they are accepted on and by every way a value comes in; help showed
// `one of 1|2` for a whole number, and 9 was sent. A kind they cannot
// limit, a choice that is no value of the kind and one the enum does not
// have fail generation.
func TestChoicesHoldByEveryWayIn(t *testing.T) {
	t.Parallel()
	kinds := map[string]struct {
		choices []string
		good    map[string]string // a value and the JSON it sends
		bad     string
	}{
		"S": {[]string{"Red", "blue"}, map[string]string{"Red": `"Red"`, "RED": `"Red"`, "Blue": `"blue"`}, "green"},
		"I": {[]string{"1", "2"}, map[string]string{"1": `1`, "02": `2`, " 2": `2`}, "9"},
		"F": {[]string{"0.5", "1"}, map[string]string{".5": `0.5`, "1.0": `1.0`}, "0.7"},
		"E": {[]string{"FICTION"}, map[string]string{"fiction": `"FICTION"`}, "HISTORY"},
		"T": {[]string{"7d", "2026-12-01"}, map[string]string{"7d": `"2026-12-12T12:00:00Z"`, "2026-12-01": `"2026-12-01T00:00:00Z"`}, "8d"},
		"D": {[]string{"7d", "2026-12-01"}, map[string]string{"7d": `"2026-12-12"`, "2026-12-01": `"2026-12-01"`}, "2026-12-02"},
	}
	atV := func(v map[string]any) any { return v["v"] }
	for K, k := range kinds {
		field := strings.ToLower(K)
		if K == "S" {
			field = "name"
		}
		atField := func(v map[string]any) any { obj, _ := v["input"].(map[string]any); return obj[field] }
		data := func(text string) any { // as JSON says it
			var v any
			if (K == "I" || K == "F") && json.Unmarshal([]byte(text), &v) == nil {
				return v
			}
			return text
		}
		build := func(more func(m *commandgen.Model) error) ([]byte, error) {
			res, err := buildWith(t, waysSDL, waysConfig, hook(func(m *commandgen.Model) error {
				m.Add(&commandspec.Command{Name: "probe call", Kind: commandspec.KindCustom, Summary: "Call", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
				m.Field("probe" + K).Arg("v").Choices = k.choices
				m.Field("value" + K).Arg("v").Choices = k.choices
				m.Field("hidden" + K).Arg("v").Choices = k.choices
				m.Field("probeInput").Arg("input." + field).Choices = k.choices
				m.Values = map[string]*commandspec.Value{"pv": {Flag: commandspec.Ptr("pv")}}
				if err := do(pos(m, "probe"+K, "v"), m.Fill(m.Field("value"+K), "v", "pv")); err != nil {
					return err
				}
				if more != nil {
					return more(m)
				}
				return nil
			}))
			if err != nil {
				return nil, err
			}
			return listJSON(t, res.Model.List), nil
		}
		list, err := build(nil)
		if err != nil {
			t.Fatalf("%s: %v", K, err)
		}
		low := strings.ToLower(K)
		check := func(value, want string) {
			obj, _ := json.Marshal(map[string]any{field: data(value)})
			for name, w := range map[string]struct {
				call *waysCall
				at   func(map[string]any) any
				in   string
				args []string
			}{
				"flag":            {&waysCall{}, atV, "", []string{"probe-" + low, "--v=" + value}},
				"word":            {&waysCall{}, atV, "", []string{"probe-" + low, "--", value}},
				"field flag":      {&waysCall{}, atField, "", []string{"probe-input", "--" + field + "=" + value}},
				"object JSON":     {&waysCall{}, atField, "", []string{"probe-input", "--input-json", string(obj)}},
				"object on stdin": {&waysCall{}, atField, string(obj), []string{"probe-input", "--input-json", "-"}},
				"value flag":      {&waysCall{}, atV, "", []string{"value-" + low, "--pv=" + value}},
				"app value":       {&waysCall{value: value}, atV, "", []string{"value-" + low}},
				"Call":            {&waysCall{command: "probe-" + low, vars: map[string]any{"v": data(value)}}, atV, "", []string{"probe", "call"}},
				"Call object":     {&waysCall{command: "probe-input", vars: map[string]any{"input": map[string]any{field: data(value)}}}, atField, "", []string{"probe", "call"}},
				"Call field":      {&waysCall{command: "probe-input", vars: map[string]any{"input." + field: data(value)}}, atField, "", []string{"probe", "call"}},
			} {
				r := runWays(t, list, w.call, w.in, w.args...)
				got, _ := json.Marshal(w.at(r.sent))
				switch {
				case want == "" && (r.code != commandspec.ExitUsage || r.sent != nil || !strings.Contains(r.stderr, "must be one of")):
					t.Errorf("%s %q by %s: exit %d, sent %s; want exit 2 naming the choices: %s", K, value, name, r.code, got, r.stderr)
				case want != "" && (r.code != 0 || number(string(got)) != number(want)):
					t.Errorf("%s %q by %s: exit %d, sent %s, want %s: %s", K, value, name, r.code, got, want, r.stderr)
				}
			}
			for name, set := range map[string]func(m *commandgen.Model) error{
				"Default":         func(m *commandgen.Model) error { m.Field("probe" + K).Arg("v").Default = data(value); return nil },
				"value's Default": func(m *commandgen.Model) error { m.Values["pv"].Default = &value; return nil },
			} {
				if _, err := build(set); (err == nil) != (want != "") {
					t.Errorf("%s %q as a %s: generation says %v", K, value, name, err)
				}
			}
		}
		check(k.bad, "")
		for value, want := range k.good {
			check(value, want)
		}
	}
	for what, set := range map[string]func(m *commandgen.Model){
		"bool":                 func(m *commandgen.Model) { m.Field("probeB").Arg("v").Choices = []string{"true"} },
		"json":                 func(m *commandgen.Model) { m.Field("probeJ").Arg("v").Choices = []string{"1"} },
		"no whole number":      func(m *commandgen.Model) { m.Field("probeI").Arg("v").Choices = []string{"1", "two"} },
		"no time":              func(m *commandgen.Model) { m.Field("probeT").Arg("v").Choices = []string{"soon"} },
		"no value of the enum": func(m *commandgen.Model) { m.Field("probeE").Arg("v").Choices = []string{"FICTION", "POETRY"} },
		"not of a list's enum": func(m *commandgen.Model) { m.Field("probeL").Arg("v").Choices = []string{"POETRY"} },
		"nor of a field's":     func(m *commandgen.Model) { m.Field("probeInput").Arg("input.e").Choices = []string{"POETRY"} },
	} {
		_, err := buildWith(t, waysSDL, waysConfig, hook(func(m *commandgen.Model) error { set(m); return nil }))
		if err == nil || !strings.Contains(err.Error(), "Choices") {
			t.Errorf("Choices with %s: generation says %v", what, err)
		}
	}
}

// number is a JSON number's shortest text (1.0 is 1); other JSON as it is.
func number(s string) string {
	var f float64
	if json.Unmarshal([]byte(s), &f) != nil {
		return s
	}
	return fmt.Sprint(f)
}

// H9: a value that fills a list argument follows the rules of the
// argument's own flag: the flag repeats and Flags.Lists.Comma splits it.
// `--ids c,d` sent the one id "c,d" and a second --ids was refused, so
// Fill took away the only way to give two. Every kind of item, every
// comma rule and every source of a value.
func TestValueFillsAListAsItsFlagDid(t *testing.T) {
	t.Parallel()
	const sdl = `
scalar DateTime
scalar Date
scalar JSON
enum Genre { FICTION HISTORY }
type Query { a: Int }
type Mutation { ids(v: [ID!]!): Boolean ints(v: [Int!]): Boolean genres(v: [Genre!]): Boolean times(v: [DateTime!]): Boolean grid(v: [[Int!]!]): Boolean }`
	kinds := map[string][2]string{ // two items of each kind
		"ids": {"c", "d"}, "ints": {"1", "2"}, "genres": {"fiction", "HISTORY"}, "times": {"2026-12-01", "2026-12-02"},
	}
	for _, comma := range commandspec.CommaValues {
		for field, k := range kinds {
			build := func(fill bool, literal *string) *commandspec.List {
				res, err := buildWith(t, sdl, waysConfig, hook(func(m *commandgen.Model) error {
					m.Flags.Lists.Comma = comma
					if !fill {
						return nil
					}
					m.Values = map[string]*commandspec.Value{"pv": {Flag: commandspec.Ptr("v"), Default: literal}}
					return m.Fill(m.Field(field), "v", "pv")
				}))
				if err != nil {
					if literal != nil {
						return nil
					}
					t.Fatal(err)
				}
				return res.Model.List
			}
			run := func(l *commandspec.List, app string, args ...string) (int, string) {
				var sent any
				a, err := Mount(appRoot(), decodeList(t, listJSON(t, l)), Options{
					Send: func(_ context.Context, _ *cobra.Command, req Request) (*Response, error) {
						sent = req.Variables["v"]
						return &Response{Data: json.RawMessage(`{"` + field + `":true}`)}, nil
					},
					Value:  func(context.Context, *cobra.Command, string) (string, bool, error) { return app, app != "", nil },
					Stdout: io.Discard, Stderr: io.Discard, Terminal: &Terminal{},
				})
				if err != nil {
					t.Fatal(err)
				}
				code := a.Run(append([]string{field}, args...))
				b, _ := json.Marshal(sent)
				return code, string(b)
			}
			own, filled := build(false, nil), build(true, nil)
			for _, args := range [][]string{{"--v", k[0]}, {"--v", k[0], "--v", k[1]}, {"--v", k[0] + "," + k[1]}, {"--v", k[0] + ", " + k[1], "--v", k[0]}} {
				wantCode, want := run(own, "", args...)
				if code, sent := run(filled, "", args...); code != wantCode || sent != want {
					t.Errorf("%s, comma %s, %q filled: exit %d sent %s; its own flag: exit %d sent %s", field, comma, args, code, sent, wantCode, want)
				}
				if len(args) > 2 {
					continue
				}
				if code, sent := run(filled, args[1]); code != wantCode || sent != want {
					t.Errorf("%s, comma %s, %q from the app: exit %d sent %s; its own flag: exit %d sent %s", field, comma, args[1], code, sent, wantCode, want)
				}
				literal := build(true, &args[1])
				if (literal == nil) != (wantCode != 0) {
					t.Errorf("%s, comma %s, %q as the value's default: refused %v; its own flag: exit %d", field, comma, args[1], literal == nil, wantCode)
				} else if literal != nil {
					if code, sent := run(literal, ""); code != wantCode || sent != want {
						t.Errorf("%s, comma %s, %q as the value's default: exit %d sent %s; its own flag: exit %d sent %s", field, comma, args[1], code, sent, wantCode, want)
					}
				}
			}
		}
	}
}

// H28: a required argument filled by a value nothing gives ended its error
// with "give it with ". Every set of sources a value may have: the error
// names each a person can use, and with none says that the app gives no way;
// a lookup that found nothing is told as that (J63), never as a way.
func TestAValueNotSetNamesItsSources(t *testing.T) {
	t.Parallel()
	const none = "pv is not set, and nothing can give it: the app declares no flag, default or lookup for it and answers none in Options.Value"
	for i := range 8 {
		flag, app, lookup := i&1 != 0, i&2 != 0, i&4 != 0
		list := decodeList(t, genListWith(t, `type Query { a: String } type Mutation { drop(v: ID!): Boolean }`, commandgen.Config{}, hook(func(m *commandgen.Model) error {
			v := &commandspec.Value{Flag: commandspec.Ptr("")}
			if flag {
				v.Flag = commandspec.Ptr("pv")
			}
			if lookup {
				v.Fallback = &commandspec.Fallback{Query: "query { a }", Pick: ".a"}
			}
			m.Values = map[string]*commandspec.Value{"pv": v}
			m.Add(&commandspec.Command{Name: "ask", Kind: commandspec.KindCustom, Summary: "Ask", Values: []string{"pv"}, Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
			return m.Fill(m.Field("drop"), "v", "pv")
		})))
		var names []string
		for name, has := range map[string]bool{"--pv": flag, "the app's settings": app} {
			if has {
				names = append(names, name)
			}
		}
		for _, command := range []string{"drop", "ask"} {
			var errOut strings.Builder
			opts := Options{
				Send: func(context.Context, *cobra.Command, Request) (*Response, error) {
					return &Response{Data: json.RawMessage(`{"a":null}`)}, nil
				},
				Stdout: io.Discard, Stderr: &errOut, Terminal: &Terminal{},
			}
			if app {
				opts.Value = func(context.Context, *cobra.Command, string) (string, bool, error) { return "", false, nil }
			}
			a, err := Mount(appRoot(), list, opts)
			if err != nil {
				t.Fatal(err)
			}
			a.Handle("ask", func(c *Ctx) error { _, err := c.RequireValue("pv"); return err })
			code := a.Run([]string{command})
			var line Error
			if err := json.Unmarshal([]byte(errOut.String()), &line); err != nil {
				t.Fatal(err, errOut.String())
			}
			said := line.Message
			ok := code == commandspec.ExitUsage && strings.TrimRight(said, " ,") == said && (len(names) == 0 && !lookup) == (said == none) && lookup == strings.Contains(said, "(its lookup found nothing)") && (len(names) > 0) == strings.Contains(said, "; give it with ")
			for _, n := range names {
				ok = ok && strings.Contains(said, n)
			}
			if !ok {
				t.Errorf("%s with %q: exit %d, %q", command, names, code, said)
			}
		}
	}
}
