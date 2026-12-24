package commands

import (
	"encoding/json"
	"errors"
	"slices"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// round9KindsScenarios are kinds: how one value is read, by whatever way it
// comes. A command named ...By is filled by the value v, ...Found by a
// lookup and ...Fell by a fallback. It joins tester B's t1, t4, t18, t27,
// p1b and p15 with A's k24, k49 and k50.
func round9KindsScenarios() []*scenario {
	return []*scenario{{
		name: "round9-kinds", app: "kinds",
		cfg: commandgen.Config{Scalars: map[string]string{"JSON": commandspec.ArgJSON, "Long": commandspec.ArgInt, "Time": commandspec.ArgTime, "Day": commandspec.ArgDate}},
		opts: []commandgen.Option{
			commandgen.Hook(round9KindsHook),
		},
		options: func(o *Options, r *scenRun) { o.Value = round9EnvValue(r) },
		resolve: round7Fake("round9-kinds", nil),
		token:   "tok-sentinel-r9k",
		probes:  round9KindsProbes(),
		steps:   slices.Concat(round9KindsLists(), round9KindsJSON(), round9KindsNumbers(), round9KindsLines(), round9KindsRuns()),
	}}
}

func round9KindsHook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "kinds", Summary: "How a value is read"}
	const look = "{ look }"
	m.Values = map[string]*commandspec.Value{
		"v":    {Doc: "any value"},
		"fell": {Flag: commandspec.Ptr(""), Fallback: &commandspec.Fallback{Query: look, Pick: ".look"}},
	}
	m.Arguments = map[string]*commandspec.ListBinding{"found": {Resolve: &commandspec.Resolve{Query: look, Pick: ".look"}}}
	for _, field := range []string{"setJsonFound", "setRateFound"} {
		m.Field(field).Arg("f").Source = &commandspec.ArgSource{Resolve: "found"}
	}
	rate := m.Field("setRate").Arg("f")
	rate.Default, rate.SendDefault = "9007199254740993", true
	rates := m.Field("setRates").Arg("f")
	rates.Default, rates.SendDefault = []any{[]any{json.Number("9007199254740993"), json.Number("0.1000000000000000055511")}}, true
	errs := round7Renames(m, map[string]string{"crates": "crate list", "createCrate": "crate create", "users": "user list", "importUser": "user import", "widgets": "widget list", "widget": "widget get", "deleteWidget": "widget delete"})
	for _, field := range []string{"setGridBy", "setShadesBy", "setAnyBy", "setCellsBy", "setWordBy", "setJsonBy"} {
		errs = append(errs, m.Fill(m.Field(field), "f", "v"))
	}
	m.Field("deleteWidget").Confirm = &commandspec.Confirm{Message: "Delete {id}?"}
	return errors.Join(append(errs, m.Fill(m.Field("setJsonFell"), "f", "fell"), m.Positional(m.Field("deleteWidget"), "id"))...)
}

func round9KindsProbes() []scenProbe {
	arg := func(note, field, name, fails string, set func(a *commandspec.Arg)) scenProbe {
		return scenProbe{note: note, fails: fails, opts: []commandgen.Option{commandgen.Hook(func(m *commandgen.Model) error { set(m.Field(field).Arg(name)); return nil })}}
	}
	byDefault := func(v any) func(a *commandspec.Arg) { return func(a *commandspec.Arg) { a.Default = v } }
	return []scenProbe{
		arg("K56: a decimal for a list of lists of Int", "setGrid", "f", "5.0", byDefault("5.0")),
		{note: "K51: a value's default that fits no argument", fails: "v", opts: []commandgen.Option{commandgen.Hook(func(m *commandgen.Model) error {
			for _, field := range []string{"setShadesBy", "setAnyBy", "setCellsBy", "setWordBy", "setJsonBy"} {
				m.Remove(m.Field(field))
			}
			m.Values["v"].Default = commandspec.Ptr(`[["x"]]`)
			return nil
		})}},
		arg("K9, K68: an age as a page once showed it", "find", "at", "7d (a week ago), +7d (a week ahead)", byDefault("7d ago")),
		arg("K18: Required taken off", "setGrid", "f", "f", func(a *commandspec.Arg) { a.Required = false }),
		arg("ok: a default out of the enum", "widgets", "color", "GREEN", byDefault("GREEN")),
		arg("ok: a word for a number", "widgets", "first", "ten", byDefault("ten")),
		arg("ok: a switch on an enum that sends no value of it", "widgets", "color", "GREEN", func(a *commandspec.Arg) { a.Bool = &commandspec.BoolMap{Flag: "red", True: "RED", False: "GREEN"} }),
	}
}
