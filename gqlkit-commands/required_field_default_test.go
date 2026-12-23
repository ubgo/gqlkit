package commands

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Blind test 7, I1: help, describe and llms.txt said "required when oc is
// given" of `cols: [C!]! = []`, a field the schema gives a default (an
// empty list read as no default), and the call without it ran. Every kind of
// default on a non-null field, beside a field with none, under an optional,
// a required and a defaulted argument and object, with the whole object's
// flag or without, and with the default taken out of the help by a hook:
// giving what the pages say is required is enough, and leaving out any of
// it is refused before anything is sent.
func TestRequiredFieldsWithDefaultsSayWhatRuns(t *testing.T) {
	matrix(t)
	t.Parallel()
	defaults := map[string]string{"n": `[[Int!]!]! = [[]]`, "big": `BigInt! = 99999999999999999999`, "tiny": `Float! = 1e-999`}
	for k, v := range servedKinds {
		if v.typ != "Deep" && v.typ != "[Deep!]" { // no flag of their own
			defaults[k] = strings.TrimSuffix(v.typ, "!") + "! = " + v.def
		}
	}
	var fields strings.Builder
	for _, k := range slices.Sorted(maps.Keys(defaults)) {
		fmt.Fprintf(&fields, " %s: %s", k, defaults[k])
	}
	sdl := `scalar BigInt scalar JSON enum Genre { FICTION HISTORY }
input In { name: String must: Int!` + fields.String() + ` }
input Top { name: String opt: In req: In! def: In! = {must: 1} }
input Alone { def: In! = {must: 1} name: String }
type Query { a: Int }
type Mutation { may(in: In): Boolean must(in: In!): Boolean preset(in: In! = {must: 1}): Boolean
mayTop(in: Top): Boolean mustTop(in: Top!): Boolean presetTop(in: Top! = {req: {must: 1}}): Boolean alone(in: Alone!): Boolean }`
	commands := []string{"may", "must", "preset", "may-top", "must-top", "preset-top", "alone"}
	musts := map[string]string{
		"may in.must": "false in", "must in.must": "true ", "preset in.must": "false in", "alone in.def.must": "false in.def",
		"may-top in.opt.must": "false in.opt", "may-top in.req.must": "false in", "may-top in.def.must": "false in.def",
		"must-top in.opt.must": "false in.opt", "must-top in.req.must": "true ", "must-top in.def.must": "false in.def",
		"preset-top in.opt.must": "false in.opt", "preset-top in.req.must": "false in", "preset-top in.def.must": "false in.def",
	}
	levels := 2
	for variant, edit := range map[string]func(c *commandspec.Command){
		"as generated": func(*commandspec.Command) {},
		"no whole flag": func(c *commandspec.Command) {
			c.Args = slices.DeleteFunc(c.Args, func(a *commandspec.Arg) bool { return a.Kind == commandspec.ArgObject })
		},
		"defaults not shown": func(c *commandspec.Command) {
			for _, a := range c.Args {
				a.Default = nil
			}
		},
	} {
		list := genListWith(t, sdl, commandgen.Config{
			Scalars:      map[string]string{"BigInt": commandspec.ArgInt, "JSON": commandspec.ArgJSON},
			InputObjects: commandgen.InputObjects{Flatten: &levels, Prefix: true},
			Naming:       commandgen.Naming{Command: func(op *commandgen.Operation) string { return commandspec.Kebab(op.Name) }},
		}, hook(func(m *commandgen.Model) error {
			m.App.Name = "acme"
			for _, c := range m.Commands {
				if c.Field != "a" {
					edit(c)
				}
			}
			return nil
		}))
		e := newEnv(t, list)
		page := e.run("", "describe", "--llms").stdout
		for _, name := range commands {
			var d struct {
				Command struct {
					Flags []struct {
						Flag, Arg, RequiredWhen string
						Required                bool
					}
				}
			}
			if err := json.Unmarshal([]byte(e.run("", "describe", "--json", name).stdout), &d); err != nil {
				t.Fatal(err)
			}
			// What the schema needs of the one field with no default.
			for _, f := range d.Command.Flags {
				if want, ok := musts[name+" "+f.Arg]; variant != "no whole flag" && ok && want != fmt.Sprint(f.Required, " ", f.RequiredWhen) {
					t.Errorf("%s, %s: --%s: required %v, when %q; want %s", variant, name, f.Flag, f.Required, f.RequiredWhen, want)
				}
			}
			help, section := e.run("", name, "--help").stdout, llmsSection(page, "acme", name)
			when := map[string][]string{} // the flags said to be required, by the object they go with
			triggers := map[string]string{"": ""}
			for _, f := range d.Command.Flags {
				if above, ok := strings.CutSuffix(f.Arg, ".name"); ok {
					triggers[above] = "--" + f.Flag + "=n"
				}
				says := "required"
				switch {
				case f.Required:
					when[""] = append(when[""], f.Flag)
				case f.RequiredWhen != "":
					when[f.RequiredWhen] = append(when[f.RequiredWhen], f.Flag)
					says += " when " + f.RequiredWhen + " is given"
				default:
					continue
				}
				for where, text := range map[string]string{"help": help, "llms.txt": section} {
					if !slices.ContainsFunc(strings.Split(text, "\n"), func(l string) bool { return strings.Contains(l, "--"+f.Flag) && strings.Contains(l, says) }) {
						t.Errorf("%s, %s: %s does not say --%s is %s", variant, name, where, f.Flag, says)
					}
				}
			}
			for above, trigger := range triggers {
				// Every object above the one given is given too.
				var need []string
				for w, flags := range when {
					if w == "" || w == above || strings.HasPrefix(above, w+".") {
						need = append(need, flags...)
					}
				}
				run := func(without string) result {
					args := []string{name}
					if trigger != "" {
						args = append(args, trigger)
					}
					for _, f := range need {
						switch {
						case f == without:
						case f == "in-json": // "this flag or its field flags"
							args = append(args, "--in-json={}")
						default:
							args = append(args, "--"+f+"=1")
						}
					}
					e.fake.reqs = nil
					return e.run("", append(args, "--dry-run")...)
				}
				if r := run(""); r.code != 0 {
					t.Errorf("%s, %s with %q: %v is said to be enough: exit %d %s", variant, name, above, need, r.code, r.stderr)
				}
				for _, f := range need {
					if f == "in-json" && trigger != "" {
						continue // the field flag gives the object
					}
					if r := run(f); r.code != commandspec.ExitUsage {
						t.Errorf("%s, %s with %q: --%s is said to be required; without it exit %d %s", variant, name, above, f, r.code, r.stderr)
					}
				}
			}
		}
	}
}
