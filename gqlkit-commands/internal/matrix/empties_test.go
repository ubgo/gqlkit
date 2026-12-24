package matrix

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Values that are there and empty: a password that is cleared, a key that has no
// text. What is there is sent and printed, a secret as every other type.
const emptySDL = `
input Inner { open: String secret: String must: String! }
input Outer { open: String secret: String must: String! list: [String!] in: Inner }
type Held { open: String secret: String must: String! }
type Kept { open: String secret: String must: String! list: [String!] in: Held }
type Query { kept: Kept! }
type Mutation {
  keep(x: Outer!): Kept!
  put(open: String, secret: String, must: String!, list: [String!], in: Inner): Kept!
}
`

// putOwn sends the variables it is given as the text of one, and prints what comes back.
const putOwn = `code.Put = func(c *commands.Ctx, args PutArgs, _ func() error) error {
	var vars PutVars
	if err := json.Unmarshal([]byte(args.Must.Reveal()), &vars); err != nil {
		return err
	}
	kept, err := commands.Do(c, PutOp, vars)
	if err != nil {
		return err
	}
	return commands.Print(c, kept)
}`

// objects are every object of some fields, each absent or one of its values.
func objects(fields map[string][]string, always string) []string {
	out := []string{""}
	for _, name := range sorted(fields) {
		var next []string
		for _, o := range out {
			if name != always {
				next = append(next, o)
			}
			for _, v := range fields[name] {
				next = append(next, strings.TrimPrefix(o+","+fmt.Sprintf("%q:%s", name, v), ","))
			}
		}
		out = next
	}
	for i := range out {
		out[i] = "{" + out[i] + "}"
	}
	return out
}

func TestEmptySecrets(t *testing.T) {
	t.Parallel()
	report := newReport(t)
	// put sends and prints from Go of the app, and typed hands the answer to it.
	// Both hold a secret in the library's own type, which the others do not.
	a := app{name: "empties", sdl: emptySDL, flatten: -1, hook: func(m *commandgen.Model) error {
		m.Secrets.Fields = []string{"Kept.secret", "Kept.must", "Kept.list", "Held.secret", "Held.must"}
		return nil
	}, code: putOwn, recipes: []recipe{
		{"keep", "keep", func(m *commandgen.Model, c *commandspec.Command) error {
			c.Whole("x").SecretFields = []string{"secret", "must"}
			return m.Fill(c, "x", "FillX")
		}},
		{"put", "put", func(_ *commandgen.Model, c *commandspec.Command) error {
			c.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap, OwnRequest: true}
			c.Arg("secret").Secret, c.Arg("must").Secret = true, true
			return nil
		}},
		{"kept", "kept", func(_ *commandgen.Model, c *commandspec.Command) error {
			c.Output = &commandspec.CommandOutput{Define: map[string]*commandspec.Format{"typed": {Kind: commandspec.FormatGo, Code: "Typed"}}}
			return nil
		}},
	}}
	some := []string{`""`, `"a"`}
	inner := objects(map[string][]string{"open": some, "secret": some, "must": some}, "must")
	all := objects(map[string][]string{"open": some, "secret": some, "must": some, "list": {`[]`, `[""]`, `["a",""]`}, "in": inner}, "must")
	program := compile(t, []app{a}, func(name, why string) { t.Errorf("%s does not compile: %s", name, why) })
	var runs []job
	for _, x := range all {
		answer := func(field string) []json.RawMessage {
			return []json.RawMessage{json.RawMessage(`{"Data":{"` + field + `":` + x + `}}`)}
		}
		hidden := masked(x, "••••••")
		for _, one := range []struct {
			line          run
			sent, printed string
		}{
			{run{Command: "keep", Args: []string{"--json"}, Values: map[string]json.RawMessage{"FillX": json.RawMessage(x)}}, `{"x":` + x + `}`, hidden},
			{run{Command: "put", Args: []string{"--json", "--must-stdin"}, Stdin: x}, x, hidden},
			{run{Command: "kept", Args: []string{"--json"}}, `{}`, hidden},
			{run{Command: "kept", Args: []string{"--json", "--show-secrets"}}, `{}`, x},
			{run{Command: "kept", Args: []string{"-o", "typed"}}, `{}`, "[" + masked(x, hiddenText) + "]"},
		} {
			line := one.line
			line.App, line.Answers = a.name, answer(line.Command)
			runs = append(runs, job{line, func(got seen) {
				out := strings.TrimSpace(got.Out)
				if line.Args[0] == "-o" {
					out = out[strings.LastIndex(out, "\n")+1:] // the line of JSON
				}
				wrong := ""
				switch {
				case got.Exit != 0 || got.Panic != "":
					wrong = "fails"
				case len(got.Sent) != 1 || !same(string(got.Sent[0]), one.sent):
					wrong = "sends other values"
				case !same(out, one.printed):
					wrong = "prints other values"
				}
				if wrong != "" {
					report.add(line.Command+" | "+wrong, fmt.Sprintf("value     %s\n$ %s\ngot       exit %d %s %s %s %s", x, line.line(), got.Exit, got.Sent, out, got.fault(), got.Panic))
				}
			}})
		}
	}
	program.play(t, slices.Values(runs))
	t.Logf("%d command lines", len(runs))
}

func same(got, want string) bool { return text(value(got)) == text(value(want)) }

// masked is an object as it is printed with hidden in place of its secrets.
func masked(object, hidden string) string {
	var hide func(v any, secret bool) any
	hide = func(v any, secret bool) any {
		switch v := v.(type) {
		case map[string]any:
			for name, x := range v {
				v[name] = hide(x, name != "open" && name != "in")
			}
		case []any:
			for i := range v {
				v[i] = hide(v[i], secret)
			}
		case string:
			if secret {
				return hidden
			}
		}
		return v
	}
	return text(hide(plain(object), false))
}
