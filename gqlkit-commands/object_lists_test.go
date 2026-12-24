package commands

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// TestAListOfObjectsTakesAJSONList (class guard, blind test 8, J40): help,
// describe and llms.txt describe a list of input objects as one JSON list,
// and its flag refused one ("ins[0] must be an input object"), though its
// --ins-stdin, when secret, took nothing else. The list as a flag, words
// and a secret × one object, a list of none, one and
// two, two flags, both × inline, a file, stdin × what is wrong in an item.
// A list of lists and of any JSON keep an inner list as one item.
func TestAListOfObjectsTakesAJSONList(t *testing.T) {
	t.Parallel()
	list := genListWith(t, `
		scalar JSON
		input In { name: String! n: Int }
		type Query { ok: Boolean }
		type Mutation { many(ins: [In!]!): Boolean loose(ins: [In]): Boolean words(ins: [In!]!): Boolean hidden(ins: [In!]!): Boolean grid(ins: [[In!]!]!): Boolean any(ins: [JSON]): Boolean }`,
		commandgen.Config{Scalars: map[string]string{"JSON": commandspec.ArgJSON}}, commandgen.Hook(func(m *commandgen.Model) error {
			m.App.Name = "acme"
			for _, c := range m.Commands {
				c.Name = c.Field
			}
			m.Field("hidden").Arg("ins").Secret = true
			return m.Positional(m.Field("words"), "ins...")
		}))
	const a, b = `{"name":"a"}`, `{"n":2,"name":"b"}`
	dir := t.TempDir()
	file := func(text string) string {
		p := filepath.Join(dir, fmt.Sprintf("%x.json", text))
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return "@" + p
	}
	run := func(want string, stdin string, args ...string) {
		t.Helper()
		e := newEnv(t, list)
		e.fake.on(args[0], "true")
		r := e.run(stdin, args...)
		if strings.HasPrefix(want, "[") {
			if r.code != 0 {
				t.Errorf("%q: exit %d %s", args, r.code, r.stderr)
				return
			}
			vars := e.fake.requests()[0].Variables
			got := vars["ins"]
			if b, err := json.Marshal(got); err != nil || string(b) != want {
				t.Errorf("%q: sent %s, want %s (%v)", args, b, want, err)
			}
			return
		}
		if r.code != commandspec.ExitUsage || len(e.fake.requests()) != 0 || !strings.Contains(r.stderr, want) {
			t.Errorf("%q: exit %d, want %q: %s", args, r.code, want, r.stderr)
		}
	}
	for _, in := range []struct{ command, flag, label string }{{"many", "--ins", "ins"}, {"loose", "--ins", "ins"}, {"words", "", "ins"}, {"words", "--ins", "ins"}} {
		args := func(texts ...string) []string {
			out := []string{in.command}
			for _, x := range texts {
				if in.flag != "" {
					out = append(out, in.flag)
				}
				out = append(out, x)
			}
			return out
		}
		for _, tc := range []struct{ text, want string }{
			{a, "[" + a + "]"}, {"[" + a + "]", "[" + a + "]"}, {"[" + a + "," + b + "]", "[" + a + "," + b + "]"}, {" [ ] ", "[]"}, {"\ufeff[" + b + "]", "[" + b + "]"},
			{`[1]`, in.label + "[0]"}, {`["x"]`, in.label + "[0]"}, {"[[" + a + "]]", in.label + "[0]"}, {"[" + a + `,{"n":1}]`, in.label + "[1].name"}, {"[" + a + `,{"nome":"x"}]`, in.label + "[1]"}, {"[", "not JSON"}, {"5", in.label + "[0]"},
		} {
			run(tc.want, "", args(tc.text)...)
			run(tc.want, "", args(file(tc.text))...)
			run(tc.want, tc.text, args("-")...)
		}
		run("["+a+","+b+","+a+"]", "", args("["+a+","+b+"]", a)...)
		run("["+a+","+b+","+a+"]", "["+b+","+a+"]", args(a, "-")...)
		run(in.label+"[2].name", "", args(a, "["+b+`,{"n":1}]`)...)
	}
	run("[null,"+a+"]", "", "loose", "--ins", "[null,"+a+"]")
	run("ins[1] is null", "", "many", "--ins", "["+a+",null]")
	run("["+a+","+b+"]", "["+a+","+b+"]", "hidden", "--ins-stdin")
	run("["+a+"]", a, "hidden", "--ins-stdin")
	// An inner list is one item.
	run("[["+a+"],["+b+"]]", "", "grid", "--ins", "["+a+"]", "--ins", "["+b+"]")
	run("[[1,2],[3]]", "", "any", "--ins", "[1,2]", "--ins", "[3]")

	// Every page says it.
	e := newEnv(t, list)
	const either, one = "JSON: an object or a list of them", "JSON: one item"
	for command, want := range map[string]string{"many": either, "loose": either, "words": either, "grid": one, "any": one, "hidden": "pipe the JSON list on stdin"} {
		help, describe := e.run("", command, "--help").stdout, e.run("", "describe", command, "--json").stdout
		section := e.run("", "describe", "--llms").stdout
		section = section[strings.Index(section, "### `acme "+command):]
		section, _, _ = strings.Cut(section[4:], "\n### ")
		if !strings.Contains(help, want) || !strings.Contains(section, want) || command != "hidden" && !strings.Contains(describe, want) {
			t.Errorf("%s: a page does not say %q:\n%s\n%s\n%s", command, want, help, section, describe)
		}
	}
}
