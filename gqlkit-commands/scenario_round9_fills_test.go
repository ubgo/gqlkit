package commands

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// round9FillsScenarios are fills: what fills an argument, and what becomes
// of a value's flag that is typed. It joins tester A's programs k1, k4, k5,
// k11, k12, k19, k23, k28, k35 and k43 with B's t9 to t11 and shop.
func round9FillsScenarios() []*scenario {
	return []*scenario{{
		name: "round9-fills", app: "fills",
		opts: []commandgen.Option{commandgen.Hook(round9FillsValues), commandgen.Hook(round9FillsStations), commandgen.Hook(round9FillsOthers), commandgen.Hook(round9FillsOrgs)},
		options: func(o *Options, r *scenRun) {
			o.Value = func(_ context.Context, _ *cobra.Command, name string) (string, bool, error) {
				switch v, ok := r.env["APP_"+name]; v {
				case "offline":
					return "", false, ErrDryRun
				case "locked":
					return "half", true, errors.New("the store is locked")
				case "signed-out":
					return "", false, Exit(3, "unauthenticated", "sign in first")
				default:
					return v, ok, nil
				}
			}
		},
		setup: func(a *App, _ *scenRun) {
			a.Handle("vals", func(c *Ctx) error {
				for _, name := range c.Args {
					v, source, err := c.Value(name)
					if err != nil {
						return err
					}
					_, _ = fmt.Fprintln(c.Stdout, name, v, source)
				}
				return nil
			})
		},
		resolve: round9FillsResolve(),
		token:   "tok-sentinel-r9f",
		probes:  round9FillsProbes(),
		steps:   slices.Concat(round9FillsObjects(), round9FillsFlags(), round9FillsUnread(), round9FillsAsked(), round9FillsRuns()),
	}}
}

func round9FillsValues(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "fills", Summary: "What fills an argument"}
	asked := func(query, pick string) *commandspec.Fallback {
		return &commandspec.Fallback{Query: query, Pick: pick}
	}
	m.Values = map[string]*commandspec.Value{
		"org":     {Doc: "the organization", Fallback: asked("{ me { id } }", ".me.id")},
		"team":    {Doc: "the team", Fallback: asked("query($org: ID!) { t: teamOf(org: $org) { id } }", ".t.id")},
		"crew":    {Doc: "the crew", Fallback: asked("query($org: ID) { c: crewOf(org: $org) { id } }", ".c.id")},
		"owner":   {Doc: "the owner", Fallback: asked("{ me { id } }", ".me.id")},
		"slug":    {Doc: "project slug"},
		"station": {Doc: "the station"},
		"zone":    {Doc: "the zone"},
		"how":     {Doc: "how to write"},
		"live":    {Doc: "whether to write"},
		"text":    {Doc: "the text"},
		"target":  {Doc: "where to", Default: commandspec.Ptr("main")},
	}
	m.Arguments = map[string]*commandspec.ListBinding{
		"project":   {Resolve: &commandspec.Resolve{Uses: []string{"team", "slug"}, Query: "query($team: ID!, $slug: String!) { projectOf(team: $team, slug: $slug) { id } }", Pick: ".projectOf.id", NotFound: "no {slug}"}},
		"stationId": {Resolve: &commandspec.Resolve{Uses: []string{"station"}, Query: "query($station: String!) { stationBySlug(slug: $station) { id } }", Pick: ".stationBySlug.id"}},
		"owner":     {Resolve: &commandspec.Resolve{Uses: []string{"text"}, Query: "query($text: String!) { ownerOf(text: $text) { id } }", Pick: ".ownerOf.id"}},
		"byTarget":  {Resolve: &commandspec.Resolve{Uses: []string{"target"}, Query: "query($target: String!) { stationBySlug(slug: $target) { id } }", Pick: ".stationBySlug.id"}},
	}
	return errors.Join(m.FillAll("org", "org"), m.FillAll("team", "team"), m.FillAll("crew", "crew"), m.Fill(m.Field("pair"), "owner", "owner"))
}

func round9FillsStations(m *commandgen.Model) error {
	for field, arg := range map[string]string{"makeShow": "input.stationId", "makeShowReq": "input.stationId", "makeShowOpt": "input.stationId", "atStation": "stationId", "atStationOpt": "stationId"} {
		m.Field(field).Arg(arg).Source = &commandspec.ArgSource{Value: "station"}
	}
	// A default beside a source counts for a required argument too.
	for field, arg := range map[string]string{"makeShowReq": "input.stationId", "atStation": "stationId", "atStationOpt": "stationId"} {
		m.Field(field).Arg(arg).Default, m.Field(field).Arg(arg).SendDefault = "hd", true
	}
	for _, field := range []string{"list", "one", "rm"} {
		m.Field(field).Arg("project").Source = &commandspec.ArgSource{Resolve: "project"}
	}
	return nil
}

func round9FillsOthers(m *commandgen.Model) error {
	for _, field := range []string{"delZone", "manyZone", "zoneWord"} {
		m.Field(field).Arg("zone").Source = &commandspec.ArgSource{Value: "zone"}
	}
	mode, apply := m.Field("sw").Arg("mode"), m.Field("sw").Arg("apply")
	mode.Bool, mode.Source = &commandspec.BoolMap{Flag: "replace", True: "replace", False: "merge"}, &commandspec.ArgSource{Value: "how"}
	apply.Invert, apply.Source = &commandspec.Invert{Flag: "preview"}, &commandspec.ArgSource{Value: "live"}
	m.Field("post").Arg("body").File, m.Field("post").Arg("body").Source = true, &commandspec.ArgSource{Value: "text"}
	m.Field("post").Arg("owner").Source = &commandspec.ArgSource{Resolve: "owner"}
	keep := m.Field("keep")
	for _, a := range []*commandspec.Arg{keep.Arg("n"), keep.Arg("s"), keep.Arg("l"), keep.Whole("in"), keep.Arg("in.y")} {
		a.SendDefault = true
	}
	round8Adds(m, "vals", "Say what the values are", commandspec.CustomSpec{MoreArgs: true}).Values = []string{"org", "team", "crew", "slug"}
	return m.Positional(m.Field("zoneWord"), "zone")
}

// round9FillsOrgs are the ways the guide and the go doc give to fill a
// command's org otherwise, after FillAll filled each command's.
func round9FillsOrgs(m *commandgen.Model) error {
	org := func(field string) *commandspec.Arg { return m.Field(field).Arg("org") }
	org("signIn").Source = nil
	org("saveNext").Source = &commandspec.ArgSource{Value: "target"}
	org("saveFound").Source = &commandspec.ArgSource{Resolve: "byTarget"}
	org("saveOwn").Source, org("saveOwn").Flag = nil, "org-id"
	bare := m.Field("saveBare")
	bare.Args = slices.DeleteFunc(bare.Args, func(a *commandspec.Arg) bool { return a.Name == "org" })
	return m.Fill(m.Field("moveUser"), "org", "target")
}

// round9FillsResolve is the made-up server: the key's org is o1, and an id
// is named after what it was asked by.
func round9FillsResolve() func(c *scenCall) any {
	fake := round7Fake("round9-fills", nil)
	return func(c *scenCall) any {
		named := func(parts ...string) any { return obj{"id": strings.Join(parts, "-")} }
		switch c.Field {
		case "me":
			return named("o1")
		case "teamOf":
			return named("t", argStr(c.Args, "org"))
		case "crewOf":
			return named("c", argStr(c.Args, "org"))
		case "projectOf":
			return named("p", argStr(c.Args, "team"), argStr(c.Args, "slug"))
		case "stationBySlug":
			return named("st", argStr(c.Args, "slug"))
		case "ownerOf":
			return named("u", fmt.Sprint(len(argStr(c.Args, "text"))))
		}
		return fake(c)
	}
}
