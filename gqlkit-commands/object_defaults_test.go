package commands

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
)

// objectDefaults are the ways an argument of an input object has a default
// of its own, by command.
var objectDefaults = map[string]string{
	"none":     `Opts`,
	"needed":   `Opts!`,
	"empty":    `Opts = {}`,
	"one":      `Opts = {days: 0}`,
	"many":     `Opts! = {dir: DESC, force: true, tags: "b", id: 8, note: "x", deep: {n: 0}, mode: "third"}`,
	"nulls":    `Opts = {days: null, note: null, deep: null, bare: {}}`,
	"nested":   `Opts = {bare: {n: 1, tag: "t"}, deep: {}}`,
	"null":     `Opts = null`,
	"list":     `[Opts!] = [{days: 0}]`,
	"required": `Must = {days: 0, must: 1}`,
}

const objectDefaultTypes = `enum Dir { ASC DESC }
input Deep { n: Int = 30 tag: String }
input Opts { days: Int = 30 force: Boolean = false dir: Dir = ASC note: String tags: [String!] = ["a"] id: ID = 7 mode: String = "on" deep: Deep = {n: 5} bare: Deep }
input Must { must: Int! days: Int = 30 }
type Query { a: Int }
`

// acting is v as a GraphQL server acts on it for a type, by the rules of the
// specification alone: the test's own reading, not the runner's.
func acting(s *ast.Schema, t *ast.Type, v any) any {
	if v == nil {
		return nil
	}
	if t.Elem != nil {
		items, ok := v.([]any)
		if !ok {
			items = []any{v}
		}
		out := []any{}
		for _, x := range items {
			out = append(out, acting(s, t.Elem, x))
		}
		return out
	}
	def := s.Types[t.NamedType]
	if t.NamedType == "ID" {
		return fmt.Sprint(v)
	}
	if def.Kind != ast.InputObject {
		return v
	}
	in, out := v.(map[string]any), map[string]any{}
	for _, f := range def.Fields {
		if x, given := in[f.Name]; given {
			out[f.Name] = acting(s, f.Type, x)
		} else if f.DefaultValue != nil {
			out[f.Name] = acting(s, f.Type, commandspec.PlainValue(f.DefaultValue))
		}
	}
	return out
}

// saidDefault is what describe says of a flag's defaults.
type saidDefault struct {
	Flag, Arg        string
	Default          json.RawMessage
	ArgDefault       json.RawMessage
	Sends            map[string]any
	FalseForm        string
	ReplacedByFields bool
	RequiredWhen     string
	DefaultWhen      []saidDefault
	When             string
	ByJSON           bool
}

// value is the argument's value the claim stands for.
func (d saidDefault) value(of saidDefault) (v any, said bool) {
	raw := d.Default
	if raw == nil {
		raw = d.ArgDefault
	}
	if raw == nil {
		return nil, false
	}
	_ = json.Unmarshal(raw, &v)
	if on, isBool := v.(bool); isBool && of.Sends != nil {
		return of.Sends[fmt.Sprint(on)], true
	}
	return v, true
}

// applies is the claim that counts for a request's variables.
func (d saidDefault) applies(vars map[string]any, json bool) saidDefault {
	out := d
	for _, w := range d.DefaultWhen {
		_, there := pathOf(vars, w.When).(map[string]any)
		if there && (!w.ByJSON || json) {
			out = w
		}
	}
	return out
}

func pathOf(v any, path string) any {
	for _, p := range strings.Split(path, ".") {
		obj, _ := v.(map[string]any)
		v = obj[p]
	}
	return v
}

// Blind test 8, J19: the default help, describe and llms.txt gave a field's
// flag was its type's, also where the argument has a default object of its
// own, which is what the server uses when no field is given: "--days
// (default 30)" of `purge(opts: Opts = {days: 0})`, and purge with no flags
// deleted everything. Every default of the object × the defaults of its
// fields and of an object in it × flags one and two levels deep × what a
// hook changed × nothing, each field, and the whole object given: what each
// page says of a flag left out is what a server acts on, and so are the
// confirmation's text and its condition; the request holds what was given and
// no default nobody set.
func TestObjectDefaultsAreTheOnesTheRunUses(t *testing.T) {
	matrix(t)
	t.Parallel()
	sdl := objectDefaultTypes + "type Mutation {"
	for _, name := range sortedKeys(objectDefaults) {
		sdl += fmt.Sprintf(" %s(opts: %s): Boolean", name, objectDefaults[name])
	}
	sdl += " }"
	schema, err := gqlparser.LoadSchema(&ast.Source{Input: sdl})
	if err != nil {
		t.Fatal(err)
	}
	onField := func(name string, edit func(a *commandspec.Arg)) func(m *commandgen.Model, c *commandspec.Command) error {
		return func(_ *commandgen.Model, c *commandspec.Command) error {
			for _, a := range c.Args {
				if a.Name == name {
					edit(a)
				}
			}
			return nil
		}
	}
	for variant, edit := range map[string]func(m *commandgen.Model, c *commandspec.Command) error{
		"as generated": func(*commandgen.Model, *commandspec.Command) error { return nil },
		"no whole flag": func(_ *commandgen.Model, c *commandspec.Command) error {
			c.Args = slices.DeleteFunc(c.Args, func(a *commandspec.Arg) bool { return a.Kind == commandspec.ArgObject })
			return nil
		},
		"the object's default not shown": onField("opts", func(a *commandspec.Arg) { a.Default = nil }),
		"the object's default a hook's": onField("opts", func(a *commandspec.Arg) {
			a.Default = map[string]any{"days": 9, "deep": map[string]any{"tag": "h"}}
			if a.Type == "Must" {
				a.Default = map[string]any{"days": 9, "must": 2}
			}
		}),
		"a field's default a hook's": onField("opts.days", func(a *commandspec.Arg) { a.Default = 9 }),
		"a nested default a hook's":  onField("opts.deep.tag", func(a *commandspec.Arg) { a.Default = "h" }),
		"a value fills a field": func(m *commandgen.Model, c *commandspec.Command) error {
			if c.Name == "list" {
				return nil
			}
			return m.Fill(c, "opts.days", "days")
		},
		"other switches": func(m *commandgen.Model, c *commandspec.Command) error {
			for _, a := range c.Args {
				switch a.Name {
				case "opts.force":
					a.Invert = &commandspec.Invert{Flag: "keep"}
				case "opts.mode":
					a.Bool = &commandspec.BoolMap{Flag: "on", True: "on", False: "off"}
				case "opts.note":
					a.File = true
				}
			}
			return nil
		},
	} {
		for levels := 1; levels <= 2; levels++ {
			t.Run(fmt.Sprintf("%s, %d levels", variant, levels), func(t *testing.T) {
				t.Parallel()
				list := genListWith(t, sdl, commandgen.Config{InputObjects: commandgen.InputObjects{Flatten: &levels, Prefix: true}}, hook(func(m *commandgen.Model) error {
					m.App.Name = "acme"
					m.Values = map[string]*commandspec.Value{"days": {Flag: commandspec.Ptr("value-days"), Default: commandspec.Ptr("9")}}
					for _, c := range m.Commands {
						if c.Field == "a" {
							continue
						}
						if err := edit(m, c); err != nil {
							return err
						}
					}
					return nil
				}))
				for _, name := range sortedKeys(objectDefaults) {
					checkObjectDefaults(t, schema, list, name, strings.HasSuffix(variant, "not shown"))
				}
			})
		}
	}
}

// checkObjectDefaults runs one command of the test above with nothing and
// with each of its flags, and compares the pages with what a server does.
func checkObjectDefaults(t *testing.T, schema *ast.Schema, list []byte, name string, hidden bool) {
	t.Helper()
	e := newEnv(t, list)
	message, when, seen := "", "", map[string]any(nil)
	e.edit = func(l *commandspec.List) {
		if c := l.Command(name); message != "" {
			c.Confirm = &commandspec.Confirm{Message: message, When: when}
		} else {
			c.Confirm = &commandspec.Confirm{If: func(vars map[string]any) bool { seen = vars; return false }}
		}
	}
	var d struct{ Command struct{ Flags []saidDefault } }
	if err := json.Unmarshal([]byte(e.run("", "describe", "--json", name).stdout), &d); err != nil {
		t.Fatal(err)
	}
	help := e.run("", name, "--help").stdout
	page := llmsSection(e.run("", "describe", "--llms").stdout, "acme", name)
	// A default of null is no object: a field's default counts once there is one.
	arg := schema.Mutation.Fields.ForName(name).Arguments.ForName("opts")
	bare := arg.DefaultValue == nil || arg.DefaultValue.Kind == ast.NullValue
	at := func(args []string) string { return fmt.Sprintf("%s(opts: %s) %q", name, objectDefaults[name], args) }

	runs := [][]string{nil}
	hasWhole, hasDays := false, false
	for _, f := range d.Command.Flags {
		hasDays = hasDays || f.Arg == "opts.days"
		switch f.Arg {
		case "opts":
			hasWhole = true
			runs = append(runs, []string{"--" + f.Flag + `={}`}, []string{"--" + f.Flag + `={"note":"w"}`}, []string{"--" + f.Flag + `={"deep":{}}`}, []string{"--" + f.Flag + `={"bare":{"tag":"w"}}`})
		case "opts.days", "opts.must", "opts.deep.n", "opts.bare.n":
			runs = append(runs, []string{"--" + f.Flag + "=3"})
		case "opts.dir":
			runs = append(runs, []string{"--" + f.Flag + "=DESC"})
		case "opts.force", "opts.mode":
			runs = append(runs, []string{"--" + f.Flag + "=true"}, []string{"--" + f.Flag + "=false"})
		case "opts.note":
			runs = append(runs, []string{"--" + f.Flag + "=-"})
		case "opts.id", "opts.tags", "opts.deep.tag", "opts.bare.tag":
			runs = append(runs, []string{"--" + f.Flag + "=g"})
		}
	}
	if hasWhole && hasDays {
		runs = append(runs, []string{"--opts-json={}", "--opts-days=3"})
	}
	for _, args := range runs {
		byJSON := slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "--opts-json") })
		message, seen = "", nil
		r := e.run("piped", append([]string{name, "--dry-run"}, args...)...)
		if r.code == commandspec.ExitUsage && (name == "needed" || name == "required") {
			continue // the schema requires a field these flags do not give
		}
		if r.code != 0 {
			t.Errorf("%s: exit %d %s", at(args), r.code, r.stderr)
			continue
		}
		var got struct{ Variables map[string]any }
		if err := json.Unmarshal([]byte(r.stdout), &got); err != nil {
			t.Fatal(err)
		}
		opts, sent := got.Variables["opts"]
		if !sent {
			opts = commandspec.PlainValue(arg.DefaultValue)
		}
		server := plainJSON(t, map[string]any{"opts": acting(schema, arg.Type, opts)}).(map[string]any)
		if said := plainJSON(t, seen); !reflect.DeepEqual(said, server) && (sent || arg.DefaultValue != nil) {
			t.Errorf("%s: the condition reads %v, the server acts on %v", at(args), said, server)
		}
		for _, f := range d.Command.Flags {
			if !strings.HasPrefix(f.Arg, "opts") || pathOf(got.Variables, f.Arg) != nil {
				continue // no argument of the object, or sent
			}
			claim := f.applies(got.Variables, byJSON)
			v, said := claim.value(f)
			real := pathOf(server, f.Arg)
			switch parent, _ := pathOf(server, parentName(f.Arg)).(map[string]any); {
			case f.Arg != "opts" && parent == nil && bare && claim.When == "":
				continue // it counts once its object is given
			case hidden && f.Arg == "opts":
				continue
			case said && f.Arg == "opts":
				v = plainJSON(t, acting(schema, arg.Type, v))
			case said && strings.HasSuffix(f.Arg, ".id"):
				v = fmt.Sprint(v)
			}
			if !reflect.DeepEqual(v, real) {
				t.Errorf("%s: describe says --%s is %v, the server acts on %v: %+v", at(args), f.Flag, v, real, f)
			}
		}
		if name == "list" {
			continue
		}
		// The question and its jq condition read the same.
		want, _ := json.Marshal(server["opts"])
		message, when = "days {opts.days}", fmt.Sprintf(".opts == %s", want)
		if r := e.run("piped", append([]string{name, "--dry-run"}, args...)...); server["opts"] != nil {
			days := "(none)"
			if v := pathOf(server, "opts.days"); v != nil {
				days = fmt.Sprint(v)
			}
			var q struct{ Confirm string }
			_ = json.Unmarshal([]byte(r.stdout), &q)
			if q.Confirm != "days "+days && (days != "(none)" || q.Confirm != "days null" && q.Confirm != "days <nil>") {
				t.Errorf("%s: the question is %q, the server acts on days %s: %s", at(args), q.Confirm, days, r.stderr)
			}
		}
	}
	// Help and llms.txt say in words what describe says.
	for _, f := range d.Command.Flags {
		if !strings.HasPrefix(f.Arg, "opts") {
			continue
		}
		var words []string
		text := func(d saidDefault) string {
			raw := d.Default
			if raw == nil {
				raw = d.ArgDefault
			}
			var s string
			if json.Unmarshal(raw, &s) == nil {
				return s
			}
			return string(raw)
		}
		if len(f.Default) > 0 {
			words = append(words, "default "+text(f))
		} else if len(f.ArgDefault) > 0 {
			words = append(words, text(f)+" when left out")
		} else if len(f.DefaultWhen) > 0 {
			words = append(words, "no default")
		}
		for _, w := range f.DefaultWhen {
			switch v := text(w); {
			case w.ByJSON:
				words = append(words, "once JSON gives "+w.When+" without it")
			case v == "":
				words = append(words, "or none once another field of "+w.When+" is given")
			default:
				words = append(words, "or "+v+" once another field of "+w.When+" is given")
			}
		}
		if f.ReplacedByFields {
			words = append(words, "which any field flag replaces")
		}
		for where, text := range map[string]string{"help": help, "llms.txt": page} {
			line := ""
			for _, l := range strings.Split(text, "\n") {
				if strings.Contains(l, "--"+f.Flag+" ") || strings.Contains(l, "--"+f.Flag+"`") {
					line = l
				}
			}
			for _, w := range words {
				if !strings.Contains(line, w) {
					t.Errorf("%s: %s of --%s does not say %q: %s", at(nil), where, f.Flag, w, line)
				}
			}
			if len(words) == 0 && strings.Contains(line, "default ") {
				t.Errorf("%s: %s of --%s says a default describe does not: %s", at(nil), where, f.Flag, line)
			}
		}
	}
}

func parentName(name string) string { return name[:max(strings.LastIndex(name, "."), 0)] }

// plainJSON is v as JSON reads it back.
func plainJSON(t *testing.T, v any) any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}
