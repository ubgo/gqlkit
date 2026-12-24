package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// waysSDL has one command per input kind, each taking v (positional, with
// its flag too), an input object with a field of every kind and nested
// lists whose items may not be null, required secrets (an argument, an
// input field) and a paged query.
var waysSDL = `
scalar DateTime
scalar Date
scalar JSON
enum Genre { FICTION HISTORY }
input SectionInput { code: String! tags: [String!] }
input ShelfInput { label: String! sections: [SectionInput!]! }
input ProbeInput { name: String i: Int f: Float b: Boolean e: Genre l: [Genre!] t: DateTime d: Date j: JSON shelves: [ShelfInput!] g: [[Int!]!] }
input RefInput { ref: ID! }
input TokenInput { name: String token: String! }
input FilterInput { user: String! note: String }
type Out { id: ID! }
type OutEdge { node: Out! cursor: String! }
type PageInfo { hasNextPage: Boolean! endCursor: String }
type OutConnection { edges: [OutEdge!]! pageInfo: PageInfo! }
type Query {
  books(first: Int, after: String): OutConnection!
}
type Mutation {
  probeS(v: String): Out!
  probeI(v: Int): Out!
  probeF(v: Float): Out!
  probeB(v: Boolean): Out!
  probeE(v: Genre): Out!
  probeL(v: [Genre!]): Out!
  probeT(v: DateTime): Out!
  probeD(v: Date): Out!
  probeJ(v: JSON): Out!
  probeSecret(v: String!): Out!
  probeInput(input: ProbeInput!): Out!
  probeToken(input: TokenInput!): Out!
  probeFilter(filter: FilterInput): Out!
  probeId(v: ID!): Out!
  probeRef(input: RefInput!): Out!
` + waysByKind + `}
`

// waysKinds are the one-word kinds (field suffix and GraphQL type) that
// also come in as a named value (its flag, the app's settings) and a
// resolver's hidden flag; the secret ones (stdin, prompt, Call) are the
// kinds a secret may have.
var waysKinds = map[string]string{"S": "String", "I": "Int", "F": "Float", "B": "Boolean", "E": "Genre", "T": "DateTime", "D": "Date", "J": "JSON"}

// waysWays are the ways in that waysByKind has a mutation for, per kind.
func waysWays(k string) []string {
	if k == "S" || k == "J" {
		return []string{"secret", "value", "hidden"}
	}
	return []string{"value", "hidden"}
}

// waysByKind is a mutation per one-word kind for each of those ways:
// secretS(v: String), valueS(v: String), hiddenS(v: String) and so on.
var waysByKind = func() string {
	var b strings.Builder
	for _, k := range slices.Sorted(maps.Keys(waysKinds)) {
		for _, way := range waysWays(k) {
			req := ""
			if way == "secret" {
				req = "!" // required: a terminal asks for it
			}
			fmt.Fprintf(&b, "  %s%s(v: %s%s): Out!\n", way, k, waysKinds[k], req)
		}
	}
	return b.String()
}()

// waysAnswer answers every field of waysSDL, and of asTypedSDL with null.
var waysAnswer = func() json.RawMessage {
	data := map[string]any{"books": map[string]any{"edges": []any{}, "pageInfo": map[string]any{"hasNextPage": false, "endCursor": nil}}}
	for _, f := range []string{"probeS", "probeI", "probeF", "probeB", "probeE", "probeL", "probeT", "probeD", "probeJ", "probeSecret", "probeInput", "probeToken", "probeFilter", "probeId", "probeRef"} {
		data[f] = map[string]any{"id": "1"}
	}
	for _, k := range []string{"T", "D", "E", "S"} {
		data["one"+k], data["many"+k], data["filled"+k], data["object"] = nil, nil, nil, nil
	}
	for k := range waysKinds {
		for _, way := range waysWays(k) {
			data[way+k] = map[string]any{"id": "1"}
		}
	}
	b, _ := json.Marshal(data)
	return b
}()

// waysList is the list of waysSDL, with a custom command whose handler
// sends what the test gives it through Ctx.Call or Ctx.CallAll.
func waysList(t *testing.T) []byte {
	return genListWith(t, waysSDL, commandgen.Config{Scalars: map[string]string{"DateTime": commandspec.ArgTime, "Date": commandspec.ArgDate, "JSON": commandspec.ArgJSON}}, commandgen.Hook(func(m *commandgen.Model) error {
		for _, f := range []string{"probeS", "probeI", "probeF", "probeB", "probeE", "probeT", "probeD", "probeJ", "probeId"} {
			if err := pos(m, f, "v"); err != nil {
				return err
			}
		}
		if err := pos(m, "probeL", "v..."); err != nil {
			return err
		}
		m.Field("probeSecret").Arg("v").Secret = true
		for k := range waysKinds {
			if slices.Contains(waysWays(k), "secret") {
				m.Field("secret" + k).Arg("v").Secret = true
			}
			if err := m.Fill(m.Field("value"+k), "v", "pv"); err != nil {
				return err
			}
			a := m.Field("hidden" + k).Arg("v")
			a.Source, a.HiddenFlag = &commandspec.ArgSource{Resolve: "rv"}, true
		}
		m.Values["pv"].Flag = commandspec.Ptr("pv")
		m.Arguments["rv"] = &commandspec.ListBinding{Resolve: &commandspec.Resolve{Query: "query { books { pageInfo { endCursor } } }", Pick: ".books.pageInfo.endCursor"}}
		m.Field("probeToken").Arg("input.token").Secret = true
		m.Add(&commandspec.Command{Name: "probe call", Kind: commandspec.KindCustom, Summary: "Send through Ctx.Call", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		typed := &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Flags: map[string]*commandspec.CustomFlag{}}
		typed.Flags["i"] = &commandspec.CustomFlag{Type: commandspec.CustomFlagInt, Doc: "a whole number"}
		typed.Flags["b"] = &commandspec.CustomFlag{Type: commandspec.CustomFlagBool, Doc: "a switch"}
		typed.Flags["c"] = &commandspec.CustomFlag{Type: commandspec.CustomFlagString, Doc: "a colour", Choices: []string{"Red", "blue"}}
		typed.Flags["cl"] = &commandspec.CustomFlag{Type: commandspec.CustomFlagList, Doc: "genres", Choices: []string{"FICTION", "HISTORY"}}
		typed.Flags["dur"] = &commandspec.CustomFlag{Type: commandspec.CustomFlagDuration, Doc: "how long"}
		m.Add(&commandspec.Command{Name: "probe flags", Kind: commandspec.KindCustom, Summary: "Send a custom command's typed flags", Custom: typed})
		return m.Page(m.Field("books"), commandspec.PagingSpec{Style: commandspec.PagingRelay})
	}))
}

// waysRun is one run's outcome: the exit, stderr and the variables of the
// last request sent (nil: none was sent).
type waysRun struct {
	code   int
	stderr string
	sent   map[string]any
}

// waysCall is what the "probe call" handler sends, and the run's
// terminal (tty: a prompt asks) and the app's value for pv.
type waysCall struct {
	command string
	vars    map[string]any
	all     bool
	tty     bool
	value   string
}

func runWays(t *testing.T, list []byte, call *waysCall, stdin string, args ...string) waysRun {
	t.Helper()
	var out, errOut bytes.Buffer
	var sent map[string]any
	a, err := Mount(appRoot(), decodeList(t, list), Options{
		Send: func(_ context.Context, _ *cobra.Command, req Request) (*Response, error) {
			b, _ := json.Marshal(req.Variables)
			sent = map[string]any{}
			_ = json.Unmarshal(b, &sent)
			return &Response{Data: picked(req.Document, waysAnswer)}, nil
		},
		Value: func(_ context.Context, _ *cobra.Command, name string) (string, bool, error) {
			return call.value, name == "pv" && call.value != "", nil
		},
		Stdin: strings.NewReader(stdin), Stdout: &out, Stderr: &errOut, Terminal: &Terminal{In: call.tty, Err: call.tty},
		Now: func() time.Time { return time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if a.list.Command("probe flags") != nil {
		a.Handle("probe flags", func(c *Ctx) error {
			// A custom command's flags, as the handler reads them.
			switch {
			case c.Flags.Changed("c"):
				_, err := c.Call("probe-s", map[string]any{"v": c.Flags.String("c")})
				return err
			case c.Flags.Changed("cl"):
				_, err := c.Call("probe-s", map[string]any{"v": strings.Join(c.Flags.Strings("cl"), ",")})
				return err
			case c.Flags.Changed("dur"):
				_, err := c.Call("probe-s", map[string]any{"v": c.Flags.Duration("dur").String()})
				return err
			}
			if c.Flags.Changed("i") {
				_, err := c.Call("probe-i", map[string]any{"v": c.Flags.Int("i")})
				return err
			}
			_, err := c.Call("probe-b", map[string]any{"v": c.Flags.Bool("b")})
			return err
		})
	}
	a.Handle("probe call", func(c *Ctx) error {
		if call.all {
			_, err := c.CallAll(call.command, call.vars)
			return err
		}
		_, err := c.Call(call.command, call.vars)
		return err
	})
	return waysRun{code: a.Run(args), stderr: errOut.String(), sent: sent}
}

// wayCase is one value of one kind: its flag text (words, for a list),
// the same value as data (a Call variable, an input object's JSON field),
// and the variable it sends as JSON ("" when it is refused).
type wayCase struct {
	kind  string
	words []string
	data  any
	want  string
}

// waysCases are good and bad values of every kind.
var waysCases = []wayCase{
	{"s", []string{"abc"}, "abc", `"abc"`},
	{"i", []string{"5"}, 5, `5`},
	{"i", []string{"5"}, "5", `5`},
	{"i", []string{"-3"}, -3.0, `-3`},
	{"i", []string{"5.5"}, 5.5, ""},
	{"i", []string{"abc"}, "abc", ""},
	{"i", []string{"true"}, true, ""},
	{"f", []string{"1.5"}, 1.5, `1.5`},
	{"f", []string{"2"}, "2", `2`},
	{"f", []string{"x"}, "x", ""},
	{"b", []string{"true"}, true, `true`},
	{"b", []string{"false"}, "false", `false`},
	{"b", []string{"maybe"}, "maybe", ""},
	{"b", []string{" true"}, " true", `true`},
	{"e", []string{"fiction"}, "fiction", `"FICTION"`},
	{"e", []string{"HISTORY"}, "HISTORY", `"HISTORY"`},
	{"e", []string{"nope"}, "nope", ""},
	{"e", []string{"1"}, 1, ""},
	{"l", []string{"fiction", "HISTORY"}, []string{"fiction", "HISTORY"}, `["FICTION","HISTORY"]`},
	{"l", []string{"fiction", "HISTORY"}, []any{"fiction", "HISTORY"}, `["FICTION","HISTORY"]`},
	{"l", []string{"nope"}, []any{"nope"}, ""},
	{"l", nil, []any{nil}, ""},
	{"l", nil, []any{"fiction", nil}, ""},
	{"t", []string{"2026-12-01"}, "2026-12-01", `"2026-12-01T00:00:00Z"`},
	{"t", []string{"7d"}, "7d", `"2026-12-12T12:00:00Z"`},
	{"t", []string{"2026-12-01T10:00:00+02:00"}, time.Date(2026, 12, 1, 10, 0, 0, 0, time.FixedZone("", 2*3600)), `"2026-12-01T10:00:00+02:00"`},
	{"t", []string{"bad"}, "bad", ""},
	{"t", nil, 5, ""},
	{"d", []string{"2026-12-01T10:00:00Z"}, "2026-12-01T10:00:00Z", `"2026-12-01"`},
	{"d", []string{"2026-12-01"}, "2026-12-01", `"2026-12-01"`},
	{"d", []string{"bad"}, "bad", ""},
	{"j", []string{`{"a":1}`}, map[string]any{"a": 1}, `{"a":1}`},
}

// C9, C10, C11, C14: one value was accepted or refused, or sent, otherwise
// depending on the way it came in: Ctx.Call vars skipped the flag rules
// (case-insensitive enums, choices), an input object's JSON was not
// checked field by field, a null item of [ShelfInput!] went out, an empty
// read of a required secret was sent as "", and a page size below 1 was
// replaced by Max under --all. Every input kind × every way in (flag,
// positional, a field flag, --input-json inline, @file and stdin, Call
// vars by argument, by whole object and by field) must accept or refuse
// the same value alike and send the same variable. The input stage owns
// every way, so the walk covers a secret's --v-stdin, its prompt and its
// Call var (for the kinds a secret may have), a named value's flag and
// the app's value, a resolver's hidden flag, and a custom command's int
// and bool flags (pflag read those apart, with other rules: base 0 for
// "0x10", no spaces around a bool). api graphql's --var, the one way in
// with no argument kind, keeps its documented rule (JSON, else text) in
// the stage too.
func TestEveryWayInChecksAlike(t *testing.T) {
	t.Parallel()
	list := waysList(t)
	file := filepath.Join(t.TempDir(), "input.json")
	// The input object's field of each kind is named as the kind, but
	// the string's (name).
	field := func(kind string) string {
		if kind == "s" {
			return "name"
		}
		return kind
	}
	commands := map[string]string{"s": "probe-s", "i": "probe-i", "f": "probe-f", "b": "probe-b", "e": "probe-e", "l": "probe-l", "t": "probe-t", "d": "probe-d", "j": "probe-j"}
	for _, tc := range waysCases {
		cmd := commands[tc.kind]
		var ways []struct {
			name, stdin string
			call        *waysCall
			args        []string
			at          func(map[string]any) any
		}
		add := func(name, stdin string, call *waysCall, at func(map[string]any) any, args ...string) {
			ways = append(ways, struct {
				name, stdin string
				call        *waysCall
				args        []string
				at          func(map[string]any) any
			}{name, stdin, call, args, at})
		}
		atV := func(v map[string]any) any { return v["v"] }
		atField := func(v map[string]any) any {
			obj, _ := v["input"].(map[string]any)
			return obj[field(tc.kind)]
		}
		if tc.words != nil {
			flagArgs := []string{cmd}
			fieldArgs := []string{"probe-input"}
			for _, w := range tc.words {
				flagArgs = append(flagArgs, "--v="+w)
				fieldArgs = append(fieldArgs, "--"+field(tc.kind)+"="+w)
			}
			add("flag", "", nil, atV, flagArgs...)
			if (tc.kind == "i" || tc.kind == "b") && len(tc.words) == 1 {
				add("custom flag", "", nil, atV, "probe", "flags", "--"+tc.kind+"="+tc.words[0])
			}
			add("positional", "", nil, atV, append([]string{cmd, "--"}, tc.words...)...)
			add("field flag", "", nil, atField, fieldArgs...)
		}
		obj, err := json.Marshal(map[string]any{field(tc.kind): tc.data})
		if err != nil {
			t.Fatal(err)
		}
		add("--input-json", "", nil, atField, "probe-input", "--input-json", string(obj))
		add("--input-json @file", "", nil, atField, "probe-input", "--input-json", "@"+file)
		add("--input-json -", string(obj), nil, atField, "probe-input", "--input-json", "-")
		add("Call", "", &waysCall{command: cmd, vars: map[string]any{"v": tc.data}}, atV, "probe", "call")
		add("Call object", "", &waysCall{command: "probe-input", vars: map[string]any{"input": map[string]any{field(tc.kind): tc.data}}}, atField, "probe", "call")
		add("Call field", "", &waysCall{command: "probe-input", vars: map[string]any{"input." + field(tc.kind): tc.data}}, atField, "probe", "call")
		if k := strings.ToUpper(tc.kind); waysKinds[k] != "" {
			// One word of a kind as a secret, a named value and a
			// resolver's hidden flag.
			lower := strings.ToLower(k)
			secret := slices.Contains(waysWays(k), "secret")
			if secret {
				add("Call secret", "", &waysCall{command: "secret-" + lower, vars: map[string]any{"v": tc.data}}, atV, "probe", "call")
			}
			if len(tc.words) == 1 {
				w := tc.words[0]
				if secret {
					add("--v-stdin", w, nil, atV, "secret-"+lower, "--v-stdin")
					add("prompt", w+"\n", &waysCall{tty: true}, atV, "secret-"+lower)
				}
				add("value flag", "", nil, atV, "value-"+lower, "--pv="+w)
				add("app value", "", &waysCall{value: w}, atV, "value-"+lower)
				add("hidden flag", "", nil, atV, "hidden-"+lower, "--v="+w)
			}
		}
		for _, w := range ways {
			if w.name == "--input-json @file" {
				// One file per case, written before the run that reads it.
				if err := os.WriteFile(file, obj, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			call := w.call
			if call == nil {
				call = &waysCall{}
			}
			r := runWays(t, list, call, w.stdin, w.args...)
			what := fmt.Sprintf("%s %q via %s", tc.kind, tc.words, w.name)
			if tc.want == "" {
				if r.code != commandspec.ExitUsage || r.sent != nil {
					t.Errorf("%s (data %#v): exit %d, sent %v; want exit 2, nothing sent: %s", what, tc.data, r.code, r.sent, r.stderr)
				}
				continue
			}
			if r.code != 0 || r.sent == nil {
				t.Errorf("%s (data %#v): exit %d, want 0: %s", what, tc.data, r.code, r.stderr)
				continue
			}
			got, _ := json.Marshal(w.at(r.sent))
			if string(got) != tc.want {
				t.Errorf("%s (data %#v): sent %s, want %s", what, tc.data, got, tc.want)
			}
		}
	}
	// api graphql --var: NAME=VALUE, NAME a GraphQL name given once; a
	// JSON value is sent as JSON, any other as text, where the document
	// declares a type the list does not check (a custom scalar); one it
	// declares a built-in scalar is admitted as a flag of that type.
	jsonDoc := "mutation($v: JSON) { probeJ(v: $v) { id } }"
	intDoc := "mutation($v: Int) { probeI(v: $v) { id } }"
	for _, tc := range []struct {
		doc  string
		vars []string
		want string // the variable v sent as JSON; "" refused with exit 2
	}{
		{jsonDoc, []string{"v=5"}, `5`},
		{jsonDoc, []string{"v=abc"}, `"abc"`},
		{jsonDoc, []string{`v={"a":1}`}, `{"a":1}`},
		{jsonDoc, []string{"v= true"}, `true`},
		{jsonDoc, []string{"v"}, ""},
		{jsonDoc, []string{"1v=2"}, ""},
		{jsonDoc, []string{"v-x=2"}, ""},
		{jsonDoc, []string{"v=1", "v=2"}, ""},
		{intDoc, []string{"v=5"}, `5`},
		{intDoc, []string{"v= 5"}, `5`},
		{intDoc, []string{"v=abc"}, ""},
		{intDoc, []string{`v={"a":1}`}, ""},
		{intDoc, []string{"v=1.5"}, ""},
	} {
		args := []string{"api", "graphql", "--query", tc.doc}
		for _, v := range tc.vars {
			args = append(args, "--var", v)
		}
		r := runWays(t, list, &waysCall{}, "", args...)
		if tc.want == "" {
			if r.code != commandspec.ExitUsage || r.sent != nil {
				t.Errorf("--var %q: exit %d, sent %v; want exit 2, nothing sent: %s", tc.vars, r.code, r.sent, r.stderr)
			}
			continue
		}
		got, _ := json.Marshal(r.sent["v"])
		if r.code != 0 || string(got) != tc.want {
			t.Errorf("--var %q: exit %d, sent %s, want %s: %s", tc.vars, r.code, got, tc.want, r.stderr)
		}
	}
	waysRefuseBlank(t, list, file)
	waysBlameTheirFlag(t, list, file)
	waysRefuseWrongShapes(t, list, file)
	waysFoldCustomChoices(t, list)
	waysKeepSecretsOffArgv(t, list)
}

// waysRefuseBlank (D23, D25, blind test 3): a required secret of only
// spaces was sent ("   "), and `--id=` sent an empty required ID. Empty
// and blank values of a required secret and of a required ID are refused
// by every way they come in, nothing sent.
func waysRefuseBlank(t *testing.T, list []byte, file string) {
	t.Helper()
	for _, blank := range []string{"", "   ", "\t \r\n"} {
		type way struct {
			name, stdin string
			call        *waysCall
			args        []string
		}
		obj := func(field string) string {
			b, _ := json.Marshal(map[string]any{field: blank, "name": "n"})
			return string(b)
		}
		ways := []way{
			{"secret --v-stdin", blank, nil, []string{"probe-secret", "--v-stdin"}},
			{"secret prompt", blank + "\n", &waysCall{tty: true}, []string{"probe-secret"}},
			{"secret Call", "", &waysCall{command: "probe-secret", vars: map[string]any{"v": blank}}, []string{"probe", "call"}},
			{"secret field --token-stdin", blank, nil, []string{"probe-token", "--token-stdin", "--name", "n"}},
			{"secret field --input-json -", obj("token"), nil, []string{"probe-token", "--input-json", "-"}},
			{"secret field --input-json @file", "", nil, []string{"probe-token", "--input-json", "@" + file}},
			{"secret field Call object", "", &waysCall{command: "probe-token", vars: map[string]any{"input": map[string]any{"token": blank, "name": "n"}}}, []string{"probe", "call"}},
			{"secret field Call field", "", &waysCall{command: "probe-token", vars: map[string]any{"input.token": blank, "input.name": "n"}}, []string{"probe", "call"}},
			{"ID positional", "", nil, []string{"probe-id", "--", blank}},
			{"ID flag", "", nil, []string{"probe-id", "--v=" + blank}},
			{"ID Call", "", &waysCall{command: "probe-id", vars: map[string]any{"v": blank}}, []string{"probe", "call"}},
			{"ID field flag", "", nil, []string{"probe-ref", "--ref=" + blank}},
			{"ID --input-json", "", nil, []string{"probe-ref", "--input-json", obj("ref")}},
			{"ID --input-json -", obj("ref"), nil, []string{"probe-ref", "--input-json", "-"}},
			{"ID Call object", "", &waysCall{command: "probe-ref", vars: map[string]any{"input": map[string]any{"ref": blank}}}, []string{"probe", "call"}},
			{"ID Call field", "", &waysCall{command: "probe-ref", vars: map[string]any{"input.ref": blank}}, []string{"probe", "call"}},
		}
		for _, w := range ways {
			if strings.Contains(w.name, "@file") {
				if err := os.WriteFile(file, []byte(obj("token")), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			call := w.call
			if call == nil {
				call = &waysCall{}
			}
			r := runWays(t, list, call, w.stdin, w.args...)
			if r.code != commandspec.ExitUsage || r.sent != nil {
				t.Errorf("blank %q via %s: exit %d, sent %v; want exit 2, nothing sent: %s", blank, w.name, r.code, r.sent, r.stderr)
			}
		}
	}
	// A value with text in it is sent, spaces and all.
	if r := runWays(t, list, &waysCall{}, " pw \n", "probe-secret", "--v-stdin"); r.code != 0 || r.sent["v"] != " pw " {
		t.Errorf("secret with spaces around: exit %d, sent %v: %s", r.code, r.sent, r.stderr)
	}
}

// waysBlameTheirFlag (D17, blind test 3): a null item in a list given by
// its field's own flag (--g '[1,null]', one inner list per item) was blamed on --input-json.
// The error names the way the list came in.
func waysBlameTheirFlag(t *testing.T, list []byte, file string) {
	t.Helper()
	text := `{"g":[[1,null]]}`
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, stdin string
		args        []string
		blame       string
	}{
		{"field flag", "", []string{"probe-input", "--g", `[1,null]`}, "it came from --g"},
		{"field flag over the JSON", "", []string{"probe-input", "--input-json", `{"g":[[1]]}`, "--g", `[1,null]`}, "it came from --g"},
		{"--input-json", "", []string{"probe-input", "--input-json", text}, "it came from --input-json"},
		{"--input-json @file", "", []string{"probe-input", "--input-json", "@" + file}, "it came from --input-json"},
		{"--input-json -", text, []string{"probe-input", "--input-json", "-"}, "it came from --input-json"},
	} {
		r := runWays(t, list, &waysCall{}, tc.stdin, tc.args...)
		if r.code != commandspec.ExitUsage || r.sent != nil || !strings.Contains(r.stderr, "input.g[0][1] is null") || !strings.Contains(r.stderr, tc.blame) {
			t.Errorf("null item via %s: exit %d, sent %v; want exit 2 saying %q: %s", tc.name, r.code, r.sent, tc.blame, r.stderr)
		}
	}
}

// waysRefuseWrongShapes (D18, blind test 3): the Needs checks skipped a
// value of the wrong shape (`{"shelves":"x"}` was sent, though a shelf
// needs its label). Text, a number or a list item of either where an
// input object goes is refused through every way the object comes in (a
// list of objects has no flag of its own);
// one object where a list goes is that list's one item, as GraphQL
// takes it.
func waysRefuseWrongShapes(t *testing.T, list []byte, file string) {
	t.Helper()
	for _, tc := range []struct {
		json string
		at   string // "" is sent
	}{
		{`{"shelves":"x"}`, "input.shelves must be an input object"},
		{`{"shelves":5}`, "input.shelves must be an input object"},
		{`{"shelves":["x"]}`, "input.shelves[0] must be an input object"},
		{`{"shelves":[{"label":"a","sections":"x"}]}`, "input.shelves[0].sections must be an input object"},
		{`{"shelves":[{"label":"a","sections":[{"code":"c"},7]}]}`, "input.shelves[0].sections[1] must be an input object"},
		{`{"shelves":{"label":"a","sections":{"code":"c"}}}`, ""},
		{`{"shelves":"x","name":"n"}`, "input.shelves must be an input object"},
	} {
		checkObjectWays(t, list, file, tc.json, tc.at)
	}
}

// waysFoldCustomChoices (D25, blind test 3): a custom flag's Choices were
// matched exactly while an enum flag takes any case. Both take any case
// (List.Flags.Enums.CaseInsensitive), and the handler reads the choice as
// the list spells it, as an enum is sent.
func waysFoldCustomChoices(t *testing.T, list []byte) {
	t.Helper()
	for _, tc := range []struct {
		args []string
		want string // the text the handler read; "" refused
	}{
		{[]string{"--c", "red"}, "Red"},
		{[]string{"--c", "BLUE"}, "blue"},
		{[]string{"--c=Red"}, "Red"},
		{[]string{"--c", "green"}, ""},
		{[]string{"--cl", "fiction", "--cl", "History"}, "FICTION,HISTORY"},
		{[]string{"--cl", "fiction", "--cl", "nope"}, ""},
	} {
		r := runWays(t, list, &waysCall{}, "", append([]string{"probe", "flags"}, tc.args...)...)
		if tc.want == "" {
			if r.code != commandspec.ExitUsage || r.sent != nil {
				t.Errorf("%q: exit %d, sent %v; want exit 2: %s", tc.args, r.code, r.sent, r.stderr)
			}
			continue
		}
		if r.code != 0 || r.sent["v"] != tc.want {
			t.Errorf("%q: exit %d, handler read %v, want %q: %s", tc.args, r.code, r.sent["v"], tc.want, r.stderr)
		}
	}
}

// waysKeepSecretsOffArgv (D24, blind test 3): api graphql --var took a
// variable the document passes to a secret argument on argv. Such a
// variable (passed as the argument, inside an input-object literal, or as
// a whole object whose JSON holds a secret field) is refused on --var and
// taken by --var-stdin NAME; --var-stdin refuses a blank value, a name
// --var gives too and a second stdin reader. A variable the document
// declares String or ID is sent as text by both.
func waysKeepSecretsOffArgv(t *testing.T, list []byte) {
	t.Helper()
	argDoc := "mutation($t: String!) { probeSecret(v: $t) { id } }"
	litDoc := `mutation($t: String!) { probeToken(input: {name: "n", token: $t}) { id } }`
	objDoc := "mutation($in: TokenInput!) { probeToken(input: $in) { id } }"
	strDoc := "mutation($v: String, $n: Int) { probeS(v: $v) { id } }"
	for _, tc := range []struct {
		name, stdin string
		args        []string
		want        string // variable=JSON sent; "" refused with exit 2
	}{
		{"argument on --var", "", []string{"--query", argDoc, "--var", "t=pw"}, ""},
		{"literal field on --var", "", []string{"--query", litDoc, "--var", "t=pw"}, ""},
		{"object on --var", "", []string{"--query", objDoc, "--var", `in={"name":"n","token":"pw"}`}, ""},
		{"object on --var, null secret", "", []string{"--query", objDoc, "--var", `in={"name":"n","token":null}`}, ""},
		{"object without its required secret on --var", "", []string{"--query", objDoc, "--var", `in={"name":"n"}`}, ""},
		{"argument on --var-stdin", "pw\n", []string{"--query", argDoc, "--var-stdin", "t"}, `t="pw"`},
		{"literal field on --var-stdin", "pw", []string{"--query", litDoc, "--var-stdin", "t"}, `t="pw"`},
		{"object on --var-stdin", `{"name":"n","token":"pw"}`, []string{"--query", objDoc, "--var-stdin", "in"}, `in={"name":"n","token":"pw"}`},
		{"digits as String on --var-stdin", "1234\n", []string{"--query", argDoc, "--var-stdin", "t"}, `t="1234"`},
		{"digits as String on --var", "", []string{"--query", strDoc, "--var", "v=1234"}, `v="1234"`},
		{"digits as Int on --var", "", []string{"--query", strDoc, "--var", "n=12"}, `n=12`},
		{"blank --var-stdin", "  \n", []string{"--query", argDoc, "--var-stdin", "t"}, ""},
		{"empty --var-stdin", "", []string{"--query", argDoc, "--var-stdin", "t"}, ""},
		{"--var-stdin and --var", "pw", []string{"--query", strDoc, "--var", "v=a", "--var-stdin", "v"}, ""},
		{"--var-stdin bad name", "pw", []string{"--query", strDoc, "--var-stdin", "1v"}, ""},
		{"--var-stdin and --file -", "pw", []string{"--file", "-", "--var-stdin", "v"}, ""},
	} {
		r := runWays(t, list, &waysCall{}, tc.stdin, append([]string{"api", "graphql"}, tc.args...)...)
		if tc.want == "" {
			if r.code != commandspec.ExitUsage || r.sent != nil {
				t.Errorf("%s: exit %d, sent %v; want exit 2, nothing sent: %s", tc.name, r.code, r.sent, r.stderr)
			}
			if strings.Contains(r.stderr, "pw") {
				t.Errorf("%s: the error repeats the secret: %s", tc.name, r.stderr)
			}
			continue
		}
		k, v, _ := strings.Cut(tc.want, "=")
		got, _ := json.Marshal(r.sent[k])
		if r.code != 0 || string(got) != v {
			t.Errorf("%s: exit %d, sent %s=%s, want %s: %s", tc.name, r.code, k, got, v, r.stderr)
		}
	}
}

// C10: a null item where an input object's list takes none, at every
// depth, is refused like a missing field through every way the object
// comes in; null where null is allowed is sent.
func TestNullItemsRefusedAtEveryDepth(t *testing.T) {
	t.Parallel()
	list := waysList(t)
	file := filepath.Join(t.TempDir(), "input.json")
	for _, tc := range []struct {
		json string
		want string // the error names it; "" means it is sent
	}{
		{`{"shelves":[null]}`, "input.shelves[0] is null"},
		{`{"shelves":[{"label":"a","sections":[null]}]}`, "input.shelves[0].sections[0] is null"},
		{`{"shelves":[{"label":"a","sections":[{"code":"c","tags":["x",null]}]}]}`, "input.shelves[0].sections[0].tags[1] is null"},
		{`{"l":["FICTION",null]}`, "input.l[1] is null"},
		{`{"shelves":null}`, ""},
		{`{"shelves":[{"label":"a","sections":[{"code":"c","tags":null}]}]}`, ""},
	} {
		checkObjectWays(t, list, file, tc.json, tc.want)
	}
}

// C9: a required secret that comes empty (an unset variable piped in) is
// refused, never sent as "", through every way in: an argument's and an
// input field's --<flag>-stdin, Call vars by argument, by object and by
// field, and the object's JSON from stdin.
func TestEmptyRequiredSecretRefused(t *testing.T) {
	t.Parallel()
	list := waysList(t)
	for _, tc := range []struct {
		name, stdin string
		call        *waysCall
		args        []string
		says        string
	}{
		{"argument stdin", "", nil, []string{"probe-secret", "--v-stdin"}, "--v-stdin read nothing"},
		{"argument stdin newline", "\n", nil, []string{"probe-secret", "--v-stdin"}, "--v-stdin read nothing"},
		{"field stdin", "", nil, []string{"probe-token", "--token-stdin"}, "--token-stdin read nothing"},
		{"object stdin", `{"token":""}`, nil, []string{"probe-token", "--input-json", "-"}, "input.token is empty"},
		{"Call argument", "", &waysCall{command: "probe-secret", vars: map[string]any{"v": ""}}, []string{"probe", "call"}, "v is empty"},
		{"Call object", "", &waysCall{command: "probe-token", vars: map[string]any{"input": map[string]any{"token": ""}}}, []string{"probe", "call"}, "input.token is empty"},
		{"Call field", "", &waysCall{command: "probe-token", vars: map[string]any{"input.token": ""}}, []string{"probe", "call"}, "input.token is empty"},
	} {
		call := tc.call
		if call == nil {
			call = &waysCall{}
		}
		r := runWays(t, list, call, tc.stdin, tc.args...)
		if r.code != commandspec.ExitUsage || r.sent != nil || !strings.Contains(r.stderr, tc.says) {
			t.Errorf("%s: exit %d, sent %v, want exit 2 saying %q: %s", tc.name, r.code, r.sent, tc.says, r.stderr)
		}
	}
	// A value is sent as read, by each way.
	for name, r := range map[string]waysRun{
		"argument stdin": runWays(t, list, &waysCall{}, "pw\n", "probe-secret", "--v-stdin"),
		"field stdin":    runWays(t, list, &waysCall{}, "tk", "probe-token", "--token-stdin"),
		"Call":           runWays(t, list, &waysCall{command: "probe-secret", vars: map[string]any{"v": "pw"}}, "", "probe", "call"),
	} {
		if r.code != 0 || r.sent == nil {
			t.Errorf("%s: exit %d: %s", name, r.code, r.stderr)
		}
	}
}

// C14: a page size below 1 through the page-size argument was replaced by
// Max under --all and sent as given without it. It is refused (as --limit
// 0 is) by the flag, with and without --all, and by Call and CallAll vars.
func TestPageSizeBelowOneRefused(t *testing.T) {
	t.Parallel()
	list := waysList(t)
	for _, n := range []string{"0", "-2"} {
		v, _ := json.Number(n).Int64()
		for name, r := range map[string]waysRun{
			"flag":       runWays(t, list, &waysCall{}, "", "books", "--first", n),
			"flag --all": runWays(t, list, &waysCall{}, "", "books", "--first", n, "--all"),
			"flag=":      runWays(t, list, &waysCall{}, "", "books", "--first="+n, "--all"),
			"Call":       runWays(t, list, &waysCall{command: "books", vars: map[string]any{"first": v}}, "", "probe", "call"),
			"Call text":  runWays(t, list, &waysCall{command: "books", vars: map[string]any{"first": n}}, "", "probe", "call"),
			"CallAll":    runWays(t, list, &waysCall{command: "books", vars: map[string]any{"first": v}, all: true}, "", "probe", "call"),
		} {
			if r.code != commandspec.ExitUsage || r.sent != nil || !strings.Contains(r.stderr, "1 or more") {
				t.Errorf("first %s via %s: exit %d, sent %v, want exit 2 (1 or more): %s", n, name, r.code, r.sent, r.stderr)
			}
		}
	}
	for name, r := range map[string]waysRun{
		"flag":    runWays(t, list, &waysCall{}, "", "books", "--first", "2", "--all"),
		"CallAll": runWays(t, list, &waysCall{command: "books", vars: map[string]any{"first": 2}, all: true}, "", "probe", "call"),
	} {
		if r.code != 0 || r.sent["first"] != 2.0 {
			t.Errorf("first 2 via %s: exit %d, sent %v: %s", name, r.code, r.sent, r.stderr)
		}
	}
}

// A page-size argument the runner's --limit fills (Arg.Global) has no
// flag, but Call and CallAll vars can give it: 0 there was sent. The
// input stage refuses it as it refuses --limit 0.
func TestGlobalPageSizeBelowOneRefused(t *testing.T) {
	t.Parallel()
	list := genListWith(t, pagedSDL, commandgen.Config{}, commandgen.Hook(func(m *commandgen.Model) error {
		m.Add(&commandspec.Command{Name: "probe call", Kind: commandspec.KindCustom, Summary: "Send through Ctx.Call", Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd}})
		return m.Page(m.Field("byOffset"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Max: 50})
	}))
	if a := decodeList(t, list).Command("by-offset").Arg("limit"); a == nil || a.Global != commandspec.FlagLimit {
		t.Fatalf("by-offset's limit is not filled by --limit: %+v", a)
	}
	for _, all := range []bool{false, true} {
		for _, n := range []any{0, -1, "0"} {
			r := runWays(t, list, &waysCall{command: "by-offset", vars: map[string]any{"limit": n, "offset": 0}, all: all}, "", "probe", "call")
			if r.code != commandspec.ExitUsage || r.sent != nil || !strings.Contains(r.stderr, "1 or more") {
				t.Errorf("limit %v (CallAll %v): exit %d, sent %v, want exit 2 (1 or more): %s", n, all, r.code, r.sent, r.stderr)
			}
		}
		if r := runWays(t, list, &waysCall{command: "by-offset", vars: map[string]any{"limit": 3, "offset": 0}, all: all}, "", "probe", "call"); r.sent == nil {
			t.Errorf("limit 3 (CallAll %v): nothing sent: %s", all, r.stderr)
		}
	}
}

// promptSDL has a secret of every kind a prompt asks for: an argument, an
// input object's field and a nested field (flattened two levels).
const promptSDL = `
type Out { id: ID! }
input OwnerInput { adminToken: String! }
input SignUpInput { name: String adminToken: String! owner: OwnerInput! }
type Query { ping: Out! }
type Mutation { register(pin: String!): Out! signUp(input: SignUpInput!): Out! }
`

// C13: the secret prompt and its error named a field by its internal
// path (`input.adminToken:`, "no terminal to ask for the
// input.adminToken"). Each kind of secret is asked for by a readable name,
// and the error without a terminal names the --<flag>-stdin to pass.
func TestSecretPromptNamesTheFlag(t *testing.T) {
	t.Parallel()
	two := 2
	list := genListWith(t, promptSDL, commandgen.Config{InputObjects: commandgen.InputObjects{Flatten: &two}}, commandgen.Hook(func(m *commandgen.Model) error {
		m.Field("register").Arg("pin").Secret = true
		m.Field("signUp").Arg("input.adminToken").Secret = true
		m.Field("signUp").Arg("input.owner.adminToken").Secret = true
		return nil
	}))
	l := decodeList(t, list)
	var flags []string
	for _, c := range l.Commands {
		for _, a := range c.Args {
			if a.Secret {
				flags = append(flags, a.Flag)
			}
		}
	}
	run := func(tty bool, stdin string, args ...string) (int, string) {
		var out, errOut bytes.Buffer
		a, err := Mount(appRoot(), decodeList(t, list), Options{
			Send: func(_ context.Context, _ *cobra.Command, req Request) (*Response, error) {
				return &Response{Data: picked(req.Document, json.RawMessage(`{"register":{"id":"1"},"signUp":{"id":"1"}}`))}, nil
			},
			Stdin: strings.NewReader(stdin), Stdout: &out, Stderr: &errOut, Terminal: &Terminal{In: tty, Err: tty},
		})
		if err != nil {
			t.Fatal(err)
		}
		return a.Run(args), errOut.String()
	}
	for _, tc := range []struct {
		args    []string
		prompts []string
	}{
		{[]string{"register"}, []string{"pin: "}},
		{[]string{"sign-up"}, []string{"input admin token: ", "input owner admin token: "}},
	} {
		code, stderr := run(true, "a\nb\n", tc.args...)
		if code != 0 || strings.Contains(stderr, "input.") {
			t.Errorf("%v on a terminal: exit %d, stderr %q", tc.args, code, stderr)
		}
		for _, p := range tc.prompts {
			if !strings.Contains(stderr, p) {
				t.Errorf("%v: no prompt %q in %q", tc.args, p, stderr)
			}
		}
		code, stderr = run(false, "", tc.args...)
		if code != commandspec.ExitUsage || strings.Contains(stderr, "input.") || !strings.Contains(stderr, "-stdin") {
			t.Errorf("%v without a terminal: exit %d, %s", tc.args, code, stderr)
		}
	}
	// C9 at a prompt: nothing typed for a required secret is refused too.
	if code, stderr := run(true, "\n", "register"); code != commandspec.ExitUsage || !strings.Contains(stderr, "nothing typed for the pin") {
		t.Errorf("an empty answer at the prompt: exit %d, %s", code, stderr)
	}
	// The two adminToken fields' flags keep their paths apart.
	if len(flags) != 3 || flags[1] != "input-admin-token" || flags[2] != "input-owner-admin-token" {
		t.Fatalf("secret flags %v: the prompts above assume pin, input-admin-token, input-owner-admin-token", flags)
	}
	_, stderr := run(false, "", "sign-up")
	if !strings.Contains(stderr, "no terminal to ask for the input admin token; pass it with --input-admin-token-stdin") {
		t.Errorf("the error does not name --admin-token-stdin: %s", stderr)
	}
}

// A required field with a flag of its own, in an optional input object
// given only through its JSON ({} for FilterInput, user: String!), was
// sent and refused by the server (exit 9). Wherever the object is sent,
// by the flag, a file, stdin or Call, its required fields are checked
// before sending; an object left out needs none of them.
func TestRequiredFieldOfOptionalObject(t *testing.T) {
	t.Parallel()
	list := waysList(t)
	file := filepath.Join(t.TempDir(), "filter.json")
	for _, tc := range []struct {
		json string
		ok   bool
	}{
		{`{}`, false},
		{`{"note":"n"}`, false},
		{`{"user":null}`, false},
		{`{"user":"alice"}`, true},
		{`null`, true},
	} {
		if err := os.WriteFile(file, []byte(tc.json), 0o600); err != nil {
			t.Fatal(err)
		}
		var obj any
		if err := json.Unmarshal([]byte(tc.json), &obj); err != nil {
			t.Fatal(err)
		}
		for name, r := range objectWays(t, list, "probe-filter", "filter", file, tc.json, obj) {
			if tc.ok != (r.code == 0) || !tc.ok && (r.code != commandspec.ExitUsage || r.sent != nil || !strings.Contains(r.stderr, "--user")) {
				t.Errorf("%s via %s: exit %d, sent %v (want ok=%v; refused naming --user): %s", tc.json, name, r.code, r.sent, tc.ok, r.stderr)
			}
		}
	}
	for name, r := range map[string]waysRun{
		"no object":  runWays(t, list, &waysCall{}, "", "probe-filter"),
		"field flag": runWays(t, list, &waysCall{}, "", "probe-filter", "--user", "alice"),
		"flag fills": runWays(t, list, &waysCall{}, "", "probe-filter", "--filter-json", `{"note":"n"}`, "--user", "alice"),
	} {
		if r.code != 0 {
			t.Errorf("%s: exit %d: %s", name, r.code, r.stderr)
		}
	}
}

// checkObjectWays runs probe-input with the input object's JSON text by
// every way it comes in (objectWays): each sends it (want "") or is exit 2
// with nothing sent, the error naming want.
func checkObjectWays(t *testing.T, list []byte, file, text, want string) {
	t.Helper()
	var obj map[string]any
	if err := json.Unmarshal([]byte(text), &obj); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, r := range objectWays(t, list, "probe-input", "input", file, text, obj) {
		if want == "" {
			if r.code != 0 {
				t.Errorf("%s via %s: exit %d: %s", text, name, r.code, r.stderr)
			}
			continue
		}
		if r.code != commandspec.ExitUsage || r.sent != nil || !strings.Contains(r.stderr, want) {
			t.Errorf("%s via %s: exit %d, sent %v, want exit 2 naming %q: %s", text, name, r.code, r.sent, want, r.stderr)
		}
	}
}

// objectWays runs command with an input object's JSON every way it comes
// in: --<arg>-json inline, @file (file already holds text), stdin, and
// Call vars (obj, the same JSON decoded).
func objectWays(t *testing.T, list []byte, command, arg, file, text string, obj any) map[string]waysRun {
	t.Helper()
	flag := "--" + arg + "-json"
	return map[string]waysRun{
		"inline": runWays(t, list, &waysCall{}, "", command, flag, text),
		"@file":  runWays(t, list, &waysCall{}, "", command, flag, "@"+file),
		"stdin":  runWays(t, list, &waysCall{}, text, command, flag, "-"),
		"Call":   runWays(t, list, &waysCall{command: command, vars: map[string]any{arg: obj}}, "", "probe", "call"),
	}
}
