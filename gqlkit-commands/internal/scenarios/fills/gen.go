// Package fills is blind test 9's app of what fills an argument: the app's
// settings, lookups through lookups, and each command's own way.
package fills

import (
	"errors"
	"strings"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
	"github.com/vektah/gqlparser/v2/ast"
)

// Lists are the one command list of the app.
func Lists() []harness.List {
	return []harness.List{{Opts: []commandgen.Option{
		commandgen.FilterArgs(func(op *commandgen.Operation, a *ast.ArgumentDefinition) bool {
			return op.Name != "saveBare" || a.Name != "org"
		}),
		commandgen.Hook(lookups), commandgen.Hook(stations), commandgen.Hook(orgs),
	}}}
}

// lookups fill the org of the key, the team and the crew of that org, and a
// project of that team.
func lookups(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "fills", Summary: "What fills an argument"}
	m.RootFlags = []string{"org", "slug", "target", "team"}
	errs := []error{
		m.Document("Myself", "{ me { id } }"), m.Document("OrgTeam", "query($org: ID!) { t: teamOf(org: $org) { id } }"), m.Document("OrgCrew", "query($org: ID) { c: crewOf(org: $org) { id } }"),
		m.Document("TeamProject", "query($team: ID!, $slug: String!) { projectOf(team: $team, slug: $slug) { id } }"), m.Document("Station", "query($slug: String!) { stationBySlug(slug: $slug) { id } }"),
		m.FillAll("team", "TeamID"), m.FillAll("crew", "CrewID"), m.FillAll("project", "ProjectID"), m.Fill(m.Field("pair"), "owner", "MyID"),
	}
	// These are the API's own lookups, which have flags of the app's names.
	for _, field := range []string{"me", "teamOf", "crewOf", "projectOf", "stationBySlug", "ownerOf"} {
		m.Remove(m.Field(field))
	}
	return errors.Join(errs...)
}

// stations are fields of objects the app fills, beside a flag.
func stations(m *commandgen.Model) error {
	var errs []error
	for field, arg := range map[string]string{"makeShow": "input.stationId", "makeShowReq": "input.stationId", "makeShowOpt": "input.stationId", "atStation": "stationId", "atStationOpt": "stationId"} {
		code := "StationID"
		if strings.HasPrefix(field, "at") {
			code = "StationOrHD"
		}
		errs = append(errs, m.Fill(m.Field(field), arg, code))
		m.Field(field).Arg(arg).Flag = "station"
	}
	for _, field := range []string{"delZone", "manyZone"} {
		errs = append(errs, m.Fill(m.Field(field), "zone", "Zone"))
		m.Field(field).Arg("zone").Flag = "zone"
	}
	m.Field("sw").Arg("mode").Bool = &commandspec.BoolMap{Flag: "replace", True: "replace", False: "merge"}
	m.Field("sw").Arg("apply").Invert = &commandspec.Invert{Flag: "preview"}
	return errors.Join(append(errs, m.Positional(m.Field("zoneWord"), "zone"))...)
}

// orgs are the ways to fill a command's org otherwise than the others'.
func orgs(m *commandgen.Model) error {
	var errs []error
	for _, c := range m.Commands {
		if c.Arg("org") == nil {
			continue
		}
		switch c.Field {
		case "signIn", "saveOwn":
			c.Arg("org").Flag = "org-id"
		case "moveUser", "saveNext":
			errs = append(errs, m.Fill(c, "org", "Target"))
		case "saveFound":
			errs = append(errs, m.Fill(c, "org", "TargetStation"))
		default:
			errs = append(errs, m.Fill(c, "org", "OrgID"))
		}
	}
	return errors.Join(errs...)
}
