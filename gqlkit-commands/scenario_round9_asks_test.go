package commands

import (
	"errors"
	"slices"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// round9Purge is a document of the author's own, whose variables have
// other defaults than the schema's arguments.
const round9Purge = "mutation X($id: ID!, $n: Int = 9, $on: Boolean = false, $org: ID) { purge(id: $id, n: $n, on: $on, org: $org) }"

// round9AsksScenarios are asks: what a question says, when it is asked and
// what a run without a flag sends, by help, describe, the dry run and the
// run. It joins tester A's k14, k17, k33, k67 and k68 with B's t29.
func round9AsksScenarios() []*scenario {
	return []*scenario{{
		name: "round9-asks", app: "asks",
		cfg:       round7Config(2, map[string]string{"Long": commandspec.ArgInt}),
		opts:      []commandgen.Option{commandgen.Hook(round9AsksHook)},
		resolve:   round7Fake("round9-asks", nil),
		inSecrets: map[string]string{"given": round9Typed},
		token:     "tok-sentinel-r9q",
		probes:    round9AsksProbes(),
		steps:     slices.Concat(round9AsksUnsure(), round9AsksDocument(), round9AsksDefaults(), round9AsksRuns(), round9AsksTyped()),
	}}
}

func round9AsksHook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "asks", Summary: "What a question says"}
	m.Values = map[string]*commandspec.Value{
		"slug": {},
		"org":  {Fallback: &commandspec.Fallback{Query: "{ me { id } }", Pick: ".me.id"}},
		"team": {},
	}
	m.Arguments = map[string]*commandspec.ListBinding{"o": {Resolve: &commandspec.Resolve{Uses: []string{"slug"}, Query: "query($slug: String!) { by(slug: $slug) { id } }", Pick: ".by.id"}}}
	errs := round7Renames(m, map[string]string{"rm": "rm", "purge": "purge", "keep": "keep", "wipe": "wipe", "planFree": "plan free", "planSet": "plan set", "planNeeds": "plan needs", "planWhole": "plan whole", "tune": "tune", "tuneBare": "tune-bare"})

	rm := m.Field("rm")
	rm.Arg("id").Source = &commandspec.ArgSource{Resolve: "o"}
	rm.Arg("i.org").Source, rm.Arg("i.org").Flag = &commandspec.ArgSource{Value: "org"}, ""

	purge := m.Field("purge")
	purge.Document = round9Purge
	purge.Confirm = &commandspec.Confirm{Message: "purge {id} n {n} on {on} org {org}?", When: ".n > 5"}
	errs = append(errs, m.Fill(purge, "org", "team"))

	keep := m.Field("keep")
	keep.Arg("password").Secret, keep.Arg("in.pin").Secret, keep.Arg("body").File = true, true, true

	for _, field := range []string{"planFree", "planSet", "planNeeds", "planWhole"} {
		c, at := m.Field(field), ""
		if field == "planWhole" {
			at = "o."
		}
		c.Arg(at + "apply").Invert = &commandspec.Invert{Flag: "preview"}
		c.Arg(at + "mode").Bool = &commandspec.BoolMap{Flag: "replace", True: "REPLACE", False: "MERGE"}
		c.Confirm = &commandspec.Confirm{Message: "apply {" + at + "apply} mode {" + at + "mode}?"}
	}
	for _, field := range []string{"tune", "tuneBare"} {
		m.Field(field).Confirm = &commandspec.Confirm{Message: "n {in.n} wide {in.scope.wide} name {in.name}?"}
	}
	return errors.Join(errs...)
}

func round9AsksProbes() []scenProbe {
	asks := func(note, fails, field string, c commandspec.Confirm) scenProbe {
		return scenProbe{note: note, fails: fails, opts: []commandgen.Option{commandgen.Hook(func(m *commandgen.Model) error { m.Field(field).Confirm = &c; return nil })}}
	}
	return []scenProbe{
		asks("ok: a secret to type back", "password", "keep", commandspec.Confirm{Message: "Keep?", Match: "password"}),
		asks("ok: a question that names nothing", "nope", "keep", commandspec.Confirm{Message: "{nope}?"}),
		{note: "ok: a document without a variable the command has", fails: "purge", opts: []commandgen.Option{commandgen.Hook(func(m *commandgen.Model) error {
			m.Field("purge").Document = "mutation X($id: ID!, $on: Boolean, $org: ID) { purge(id: $id, n: 100, on: $on, org: $org) }"
			return nil
		})}},
	}
}
