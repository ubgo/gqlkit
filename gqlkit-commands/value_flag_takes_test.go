package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// takesKind is one kind of argument: its type, a text its flag takes and one
// it refuses ("" where it takes any), and what a hook sets on it.
type takesKind struct {
	typ, ok, bad string
	set          func(a *commandspec.Arg)
	// typeWord is the type help prints for a value's flag.
	typeWord string
	// says are words that the three pages have beside the notes.
	says string
}

var takesKinds = map[string]takesKind{
	"enum":    {typ: "E", ok: "ON", bad: "zz", typeWord: "string", says: "one of ON|OFF"},
	"choices": {typ: "String", ok: "red", bad: "zz", typeWord: "string", says: "one of red|blue", set: func(a *commandspec.Arg) { a.Choices = []string{"red", "blue"} }},
	"text":    {typ: "String", ok: "zz", typeWord: "string"},
	"id":      {typ: "ID", ok: "zz", typeWord: "string"},
	"int":     {typ: "Int", ok: "5", bad: "zz", typeWord: "int"},
	"float":   {typ: "Float", ok: "1.5", bad: "zz", typeWord: "float"},
	"bool":    {typ: "Boolean", ok: "true", bad: "zz", typeWord: "string", says: "one of true|false"},
	"time":    {typ: "T", ok: "2030-01-02", bad: "zz", typeWord: "string", says: "RFC 3339, or"},
	"date":    {typ: "D", ok: "2030-01-02", bad: "zz", typeWord: "string", says: "YYYY-MM-DD, or"},
	"json":    {typ: "J", ok: `{"a":1}`, bad: "zz", typeWord: "string", says: "JSON, @file or -"},
	"object":  {typ: "P", ok: `{"x":"a","e":"ON"}`, bad: "zz", typeWord: "string", says: "must hold x"},
	"file":    {typ: "String", ok: "FILE", bad: "zz", typeWord: "string", says: "a file path, or - for stdin", set: func(a *commandspec.Arg) { a.File = true }},
	"grid":    {typ: "[[Int!]!]", ok: "[[1]]", bad: "zz", typeWord: "string", says: "each value int"},
	"texts":   {typ: "[String!]", ok: "zz", typeWord: "stringArray", says: "repeat the flag"},
	"ints":    {typ: "[Int!]", ok: "5", bad: "zz", typeWord: "stringArray", says: "repeat the flag"},
	"enums":   {typ: "[E!]", ok: "ON", bad: "zz", typeWord: "stringArray", says: "one of ON|OFF"},
	"jsons":   {typ: "[J!]", ok: `[{"a":1}]`, bad: "zz", typeWord: "string", says: "JSON: one item or the whole list"},
	"objects": {typ: "[P!]", ok: `[{"x":"a","e":"ON"}]`, bad: "zz", typeWord: "string", says: "JSON: an object or a list of them"},
}

const takesTypes = `scalar T scalar J scalar D enum E { ON OFF } input P { x: String! e: E }
`

var takesScalars = map[string]string{"T": commandspec.ArgTime, "J": commandspec.ArgJSON, "D": commandspec.ArgDate}

// takesPages are what help, describe and llms.txt say of one flag of a
// command, and what the shell completes after it.
type takesPages struct {
	help, llms string
	desc       map[string]any
	complete   []string
	files      bool // file names are offered
}

// pagesOf reads the pages of --flag on a command; value names the value whose
// flag it is, "" for an argument's own.
func pagesOf(t *testing.T, e *env, command, flag, value string) takesPages {
	t.Helper()
	var p takesPages
	for line := range strings.Lines(e.run("", command, "--help").stdout) {
		if strings.HasPrefix(strings.TrimSpace(line), "--"+flag+" ") || strings.Contains(line, ", --"+flag+" ") {
			p.help = strings.TrimSpace(line)
		}
	}
	page := e.run("", "describe", "--llms").stdout
	for line := range strings.Lines(llmsSection(page, "acme", command)) {
		if strings.HasPrefix(line, "- `--"+flag+"`") {
			p.llms = strings.TrimSpace(line)
		}
	}
	key := "flags"
	if value != "" {
		key = "values"
		_, values, _ := strings.Cut(page, "## Values\n")
		values, _, _ = strings.Cut(values, "\n## ")
		for line := range strings.Lines(values) {
			if strings.HasPrefix(line, "- `"+value+"`") {
				p.llms += "\n" + strings.TrimSpace(line)
			}
		}
	}
	var d struct{ Command map[string]json.RawMessage }
	if err := json.Unmarshal([]byte(e.run("", "describe", "--json", command).stdout), &d); err != nil {
		t.Fatal(err)
	}
	var flags []map[string]any
	if err := json.Unmarshal(d.Command[key], &flags); err != nil {
		t.Fatal(err)
	}
	for _, f := range flags {
		if f["flag"] == flag {
			p.desc = f
		}
	}
	lines := strings.Split(strings.TrimSpace(e.run("", "__complete", command, "--"+flag, "").stdout), "\n")
	p.complete, p.files = lines[:len(lines)-1], lines[len(lines)-1] == ":0"
	return p
}

// fillAny is Model.Fill, for a whole input object too.
func fillAny(m *commandgen.Model, c *commandspec.Command, arg, value string) error {
	if w := c.Whole(arg); w != nil {
		w.Source, w.Flag = &commandspec.ArgSource{Value: value}, ""
		c.Values = append(c.Values, value)
		return nil
	}
	return m.Fill(c, arg, value)
}

// takesEnv is an app with one query per kind, named after it, whose argument
// a has its own flag, or is filled by a value of its own (v-<kind>).
func takesEnv(t *testing.T, filled bool, needed string) *env {
	t.Helper()
	sdl := takesTypes + "type Query {\n"
	for _, k := range sortedKeys(takesKinds) {
		sdl += fmt.Sprintf("  %s(a: %s%s): Int\n", k, takesKinds[k].typ, needed)
	}
	flatten := 0
	e := newEnv(t, genListWith(t, sdl+"}", commandgen.Config{Scalars: takesScalars, InputObjects: commandgen.InputObjects{Flatten: &flatten}}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Values = map[string]*commandspec.Value{}
		for k, kind := range takesKinds {
			c := m.Field(k)
			if kind.set != nil {
				kind.set(c.Arg("a"))
			}
			if k == "object" && !filled {
				c.Whole("a").Flag = "a"
			}
			if filled {
				m.Values["v-"+k] = &commandspec.Value{Flag: commandspec.Ptr("v-" + k)}
				if err := fillAny(m, c, "a", "v-"+k); err != nil {
					return err
				}
			}
		}
		return nil
	})))
	for k := range takesKinds {
		e.fake.on(k, "1")
	}
	return e
}

// TestAValueFlagSaysWhatItTakes (blind test 9, K21): each kind of argument
// (18 of them: every kind, Choices, a file, lists of each sort, a list of
// lists) × needed or not. The flag of a value that fills it says in help,
// describe and llms.txt, and offers in shell completion, what the argument's
// own flag does; the type word of help is right; and the texts said to be
// taken are taken, the others refused.
//
// Before, all of it went with the argument's flag: help had "v-e string v-e",
// describe no kind, and an enum's values stood nowhere. K10 had given a value's
// flag the words on lists alone, and the guard compared lists alone.
func TestAValueFlagSaysWhatItTakes(t *testing.T) {
	t.Parallel()
	for _, needed := range []string{"!", ""} {
		own, filled := takesEnv(t, false, needed), takesEnv(t, true, needed)
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "note.txt"), []byte("hello"), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, name := range sortedKeys(takesKinds) {
			kind := takesKinds[name]
			id := name + needed
			of, by := pagesOf(t, own, name, "a", ""), pagesOf(t, filled, name, "v-"+name, "v-"+name)
			if by.help == "" || by.llms == "" || by.desc == nil {
				t.Fatalf("%s: a page has no line of the flag: %+v", id, by)
			}
			// Every note of the argument's own flag, but whether it is needed
			// and the word of a switch.
			_, notes, _ := strings.Cut(strings.TrimSuffix(of.help, ")"), "(")
			for _, n := range strings.Split(notes, "; ") {
				switch {
				case n == "" || strings.HasPrefix(n, "required") || strings.HasPrefix(n, "--a=false"):
					continue
				case n == "repeat the flag" && kind.typeWord == "string", strings.HasPrefix(n, "JSON: ") || strings.Contains(n, " when a is given"):
					continue // a value gives a list of JSON whole; an optional object
				}
				if !strings.Contains(by.help, n) || !strings.Contains(by.llms, n) {
					t.Errorf("%s: its own flag says %q; the value's says\n%s\n%s", id, n, by.help, by.llms)
				}
			}
			if !strings.Contains(by.help, kind.says) || !strings.Contains(by.llms, kind.says) {
				t.Errorf("%s: want %q in help and llms.txt:\n%s\n%s", id, kind.says, by.help, by.llms)
			}
			if word := strings.Fields(by.help)[1]; word != kind.typeWord {
				t.Errorf("%s: help calls it %s, want %s", id, word, kind.typeWord)
			}
			for _, key := range []string{"type", "kind", "list", "choices", "items", "listForm", "file", "forms", "needs", "needsWhen"} {
				want := of.desc[key]
				switch {
				case name == "bool" && key == "kind":
					want = "string" // no switch
				case name == "bool" && key == "choices":
					want = []any{"true", "false"}
				case key == "list" && of.desc["listForm"] != nil && kind.typeWord == "string",
					key == "listForm" && kind.typeWord == "string",
					key == "forms" && strings.HasPrefix(fmt.Sprint(want), "JSON"):
					if by.desc[key] == want && want != nil && key != "forms" {
						t.Errorf("%s: describe says %s of a flag that is given once", id, key)
					}
					continue
				}
				if fmt.Sprint(by.desc[key]) != fmt.Sprint(want) {
					t.Errorf("%s: describe has %s %v, its own flag %v", id, key, by.desc[key], want)
				}
			}
			complete := of.complete
			if name == "bool" {
				complete = []string{"true", "false"}
			}
			if !slices.Equal(by.complete, complete) || name != "bool" && by.files != of.files {
				t.Errorf("%s: the shell offers %q (files %v), after its own flag %q (files %v)", id, by.complete, by.files, of.complete, of.files)
			}
			ok := kind.ok
			if ok == "FILE" {
				ok = filepath.Join(dir, "note.txt")
			}
			if r := filled.run("", name, "--v-"+name, ok); r.code != 0 {
				t.Errorf("%s: %s is said to be taken: exit %d %s", id, ok, r.code, r.stderr)
			}
			if r := filled.run("", name, "--v-"+name, kind.bad); kind.bad != "" && r.code != commandspec.ExitUsage {
				t.Errorf("%s: zz: exit %d", id, r.code)
			}
		}
	}
}

// TestAValueOfTwoKindsSaysWhatHoldsForBoth (blind test 9, K21): every pair of
// kinds of one value, that a run takes at once. The texts the pages say are
// taken pass both arguments, a text only one of them takes is refused, and
// choices are those of both; two kinds with no text in common say so, and the
// generator notes it.
func TestAValueOfTwoKindsSaysWhatHoldsForBoth(t *testing.T) {
	t.Parallel()
	matrix(t)
	kinds := map[string]takesKind{"other": {typ: "F", ok: "ON"}, "numbers": {typ: "String", ok: "5", set: func(a *commandspec.Arg) { a.Choices = []string{"5", "x"} }}}
	for k, kind := range takesKinds {
		if k != "file" && k != "grid" { // a file and a text are refused at generation (K22)
			kinds[k] = kind
		}
	}
	texts := []string{"ON", "OFF", "red", "blue", "5", "x", "1.5", "true", "false", "2030-01-02", `{"a":1}`, `{"x":"a"}`, `[{"x":"a"}]`, "zz"}
	names := sortedKeys(kinds)
	for i, one := range names {
		t.Run(one, func(t *testing.T) {
			t.Parallel()
			sdl := takesTypes + "enum F { ON AUTO }\ntype Query {\n"
			for _, two := range names[i:] {
				sdl += fmt.Sprintf("  q%s(a: %s!, b: %s!): Int\n", two, kinds[one].typ, kinds[two].typ)
			}
			flatten := 0
			res, err := buildWith(t, sdl+"}", commandgen.Config{Scalars: takesScalars, InputObjects: commandgen.InputObjects{Flatten: &flatten}}, hook(func(m *commandgen.Model) error {
				m.App.Name = "acme"
				m.Values = map[string]*commandspec.Value{}
				for _, two := range names[i:] {
					c := m.Field("q" + two)
					m.Values["v"+two] = &commandspec.Value{Flag: commandspec.Ptr("v")}
					for arg, k := range map[string]takesKind{"a": kinds[one], "b": kinds[two]} {
						if k.set != nil {
							k.set(c.Arg(arg))
						}
						if err := fillAny(m, c, arg, "v"+two); err != nil {
							return err
						}
					}
				}
				return nil
			}))
			if err != nil {
				t.Fatal(err)
			}
			e := newEnv(t, listJSON(t, res.Model.List))
			for _, two := range names[i:] {
				command := res.Model.Field("q" + two).Name
				e.fake.on("q"+two, "1")
				p := pagesOf(t, e, command, "v", "v"+two)
				var taken []string
				for _, s := range texts {
					if e.run("", command, "--v", s, "--dry-run").code == 0 {
						taken = append(taken, s)
					}
				}
				choices, limited := p.desc["choices"].([]any)
				if limited {
					var said []string
					for _, c := range choices {
						said = append(said, c.(string))
					}
					for _, s := range said {
						if e.run("", command, "--v", s, "--dry-run").code != 0 {
							t.Errorf("%s, %s: %s is said to be taken, and is refused", one, two, s)
						}
					}
					for _, s := range taken {
						if !slices.Contains(said, s) {
							t.Errorf("%s, %s: %s is taken, and the choices are %q", one, two, s, said)
						}
					}
					if len(said) > 0 && !strings.Contains(p.help, "one of "+strings.Join(said, "|")) {
						t.Errorf("%s, %s: help does not say the choices %q: %s", one, two, said, p.help)
					}
				}
				none := strings.Contains(p.help, "no text fits a and b at once")
				noted := slices.ContainsFunc(res.Summary.Notes, func(n string) bool { return strings.Contains(n, "the value v"+two+" fills a and b") })
				if none != (len(taken) == 0) || none != noted || none != strings.Contains(p.llms, "no text fits") || none != (limited && len(choices) == 0) {
					t.Errorf("%s, %s: takes %q; help %q, noted %v, choices %v", one, two, taken, p.help, noted, p.desc["choices"])
				}
			}
		})
	}
}

// TestAValueOfALookupSaysWhatItTakes (blind test 9, K21): a value no argument
// takes itself, which a list lookup or another value's fallback has a variable
// of each kind for. Its flag says what that variable takes, as a run reads the
// text; one that fills an argument too says what holds for both.
func TestAValueOfALookupSaysWhatItTakes(t *testing.T) {
	t.Parallel()
	kinds := map[string]string{"enum": "E!", "int": "Int!", "float": "Float", "bool": "Boolean = true", "time": "T!", "date": "D", "text": "String!", "id": "ID!"}
	sdl := takesTypes + "type Query {\n  all(e: E, t: T, d: D): Int\n"
	for _, k := range sortedKeys(kinds) {
		typ, _, _ := strings.Cut(kinds[k], " ")
		sdl += fmt.Sprintf("  %s(org: ID!): Int\n  fall%s(org: ID!): Int\n  both%s(org: ID!, s: String): Int\n  find%s(v: %s): ID\n", k, k, k, k, typ)
	}
	e := newEnv(t, genListWith(t, sdl+"}", commandgen.Config{Scalars: takesScalars}, hook(func(m *commandgen.Model) error {
		m.App.Name = "acme"
		m.Values, m.Arguments = map[string]*commandspec.Value{}, map[string]*commandspec.ListBinding{}
		for k, typ := range kinds {
			query, pick := fmt.Sprintf("query($v%s: %s) { find%s(v: $v%s) }", k, typ, k, k), ".find"+k
			m.Values["v"+k] = &commandspec.Value{Flag: commandspec.Ptr("v")}
			m.Values["org"+k] = &commandspec.Value{Flag: commandspec.Ptr("org"), Fallback: &commandspec.Fallback{Query: query, Pick: pick}}
			m.Arguments["org"+k] = &commandspec.ListBinding{Resolve: &commandspec.Resolve{Uses: []string{"v" + k}, Query: query, Pick: pick}}
			m.Field(k).Arg("org").Source = &commandspec.ArgSource{Resolve: "org" + k}
			m.Field("both" + k).Arg("org").Source = &commandspec.ArgSource{Resolve: "org" + k}
			if err := errors.Join(m.Fill(m.Field("both"+k), "s", "v"+k), m.Fill(m.Field("fall"+k), "org", "org"+k)); err != nil {
				return err
			}
		}
		return nil
	})))
	for k := range kinds {
		kind := takesKinds[k]
		for _, f := range []string{k, "fall" + k, "both" + k} {
			e.fake.on(f, "1")
			e.fake.on("find"+k, `"o1"`)
			p := pagesOf(t, e, f, "v", "v"+k)
			if !strings.Contains(p.help, kind.says) || !strings.Contains(p.llms, kind.says) || strings.Fields(p.help)[1] != kind.typeWord || p.desc["kind"] == nil {
				t.Errorf("%s: want %s and %q:\n%s\n%s\n%v", f, kind.typeWord, kind.says, p.help, p.llms, p.desc)
			}
			if r := e.run("", f, "--v", kind.ok); r.code != 0 {
				t.Errorf("%s: %s: exit %d %s", f, kind.ok, r.code, r.stderr)
			}
			if r := e.run("", f, "--v", "zz"); kind.bad != "" && r.code != commandspec.ExitUsage {
				t.Errorf("%s: zz: exit %d, sent %d", f, r.code, e.sent)
			}
		}
	}
}
