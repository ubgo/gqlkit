package commands

import (
	"errors"
	"slices"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// round9TellsKinds are the queries whose argument a value of the same name
// fills, one of each kind.
var round9TellsKinds = []string{"whole", "yes", "power", "time", "day", "json", "texts", "powers", "parts", "body", "color"}

// round9TellsScenarios are tells: what help, describe, llms.txt and
// completion say of a flag. It joins tester A's k29, k34, k41, k42 and k46.
func round9TellsScenarios() []*scenario {
	return []*scenario{{
		name: "round9-tells", app: "tells",
		cfg:     round7Config(0, map[string]string{"Time": commandspec.ArgTime, "Date": commandspec.ArgDate, "JSON": commandspec.ArgJSON}),
		opts:    []commandgen.Option{commandgen.Hook(round9TellsHook)},
		resolve: round7Fake("round9-tells", nil),
		token:   "tok-sentinel-r9t",
		probes:  round9TellsProbes(),
		steps:   slices.Concat(round9TellsValues(), round9TellsPaths(), round9TellsNames()),
	}}
}

func round9TellsHook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "tells", Summary: "What a flag's text says"}
	m.Values = map[string]*commandspec.Value{
		"org":    {Short: "o", Default: commandspec.Ptr("main")},
		"format": {Flag: commandspec.Ptr("json")},
	}
	names := map[string]string{"between": "between", "labels": "labels", "login": "login", "all": "all", "widget": "widget", "makeSite": "make-site", "drop": "drop"}
	m.Field("body").Arg("a").File = true
	m.Field("color").Arg("a").Choices = []string{"red", "blue"}
	var errs []error
	for _, kind := range round9TellsKinds {
		names[kind] = kind
		m.Values["v-"+kind] = &commandspec.Value{}
		errs = append(errs, m.Fill(m.Field(kind), "a", "v-"+kind))
	}
	return errors.Join(append(append(errs, round7Renames(m, names)...), m.FillAll("org", "org"), m.Fill(m.Field("labels"), "format", "format"))...)
}

func round9TellsProbes() []scenProbe {
	notes := func(note string, reports []string, hook func(m *commandgen.Model) error) scenProbe {
		return scenProbe{note: note, builds: true, reports: reports, opts: []commandgen.Option{commandgen.Hook(hook)}, report: func(res *commandgen.Result, err error) string {
			if err != nil {
				return "error: " + err.Error()
			}
			var text string
			for _, n := range res.Summary.Notes {
				text += n + "\n"
			}
			return text
		}}
	}
	return []scenProbe{
		notes("K29: a value named as the runner's switch", []string{"value org", "--json"}, func(m *commandgen.Model) error {
			m.Values["org"].Flag, m.Values["org"].Short = commandspec.Ptr("json"), ""
			return nil
		}),
		notes("K29: an argument's own short form", []string{"-o", "widget"}, func(m *commandgen.Model) error {
			m.Values["org"].Short, m.Field("widget").Arg("id").Short = "", "o"
			return nil
		}),
		notes("K21: a value for two kinds", []string{"v-day"}, func(m *commandgen.Model) error {
			return errors.Join(m.Fill(m.Field("between"), "from", "v-day"), m.Fill(m.Field("between"), "to", "v-day"))
		}),
	}
}
