// Package air is blind test 9's radio: networks the key knows, stations by their
// slug, and the jobs a tester did from llms.txt alone.
package air

import (
	"errors"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/hooks"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// Lists are the one command list of the app.
func Lists() []harness.List {
	return []harness.List{{
		Config: hooks.Config(2, map[string]string{"DateTime": commandspec.ArgTime, "Date": commandspec.ArgDate, "JSON": commandspec.ArgJSON}),
		Opts:   []commandgen.Option{commandgen.Hook(fills), commandgen.Hook(names), commandgen.Hook(secrets), commandgen.Hook(paging)},
	}}
}

// fills has every network from the key and every station from its slug, which
// the app's --network and --station give.
func fills(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "air", Summary: "Radio networks, stations and shows"}
	m.RootFlags = []string{"network", "station"}
	m.Field("createShow").Arg("input.minutes").Default = 60
	err := errors.Join(
		m.Document("KeyNetwork", "{ currentNetwork { id } }"), m.Document("Myself", "{ me { id } }"),
		m.Document("FindStation", "query($network: ID!, $station: String!) { stationBySlug(networkId: $network, slug: $station) { id } }"),
		m.FillAll("networkId", "NetworkID"), m.Fill(m.Field("createShow"), "input.stationId", "StationID"),
		m.Fill(m.Field("quota"), "season", "Season"), m.Fill(m.Field("hostShow"), "hostId", "MyID"),
	)
	m.Field("quota").Arg("season").Flag = "season"
	m.Field("createShow").Arg("input.genre").Default = "TALK" // the fill of stationId sends input every time
	for _, c := range m.Commands {
		if a := c.Arg("stationId"); a != nil {
			err = errors.Join(err, m.Fill(c, "stationId", "StationID"))
			a.Flag = "station-id"
		}
	}
	hooks.Add(m, "whereami", "Print the network and the station", commandspec.CustomSpec{}).Output = &commandspec.CommandOutput{}
	return err
}

func names(m *commandgen.Model) error {
	errs := hooks.Renames(m, map[string]string{
		"currentNetwork": "network current", "stationBySlug": "station get", "listenerStats": "station stats", "quota": "network quota", "lastEpisode": "episode last",
		"scheduleEpisode": "episode schedule", "importPlaylist": "station import", "copyShow": "show copy", "purgeEpisodes": "episode purge", "hostShow": "show host",
		"linkPartner": "network link", "me": "me", "setStreamKey": "station set-key", "setMuted": "station mute", "setPriorities": "episode prioritize", "searchShows": "show search",
	})
	for field, word := range map[string]string{
		"show": "id", "updateShow": "id", "deleteShow": "id", "hostShow": "id", "copyShow": "id", "searchShows": "text", "setPriorities": "ids...", "network": "id", "stationBySlug": "slug",
	} {
		errs = append(errs, m.Positional(m.Field(field), word))
	}
	return errors.Join(errs...)
}
func secrets(m *commandgen.Model) error {
	m.Secrets.Fields = []string{"Show.streamKey"}
	m.Field("deleteShow").Confirm = &commandspec.Confirm{Message: "Delete show {id} of network {network}?", With: map[string]string{"network": "NetworkID"}}
	m.Field("purgeEpisodes").Confirm = &commandspec.Confirm{Message: "Purge episodes older than {opts.days} days of {station}?", If: "BelowAWeek", With: map[string]string{"station": "StationSlug"}}
	m.Field("setStreamKey").Arg("key").Secret = true
	m.Field("linkPartner").Arg("login.phrase").Secret = true
	m.Field("importPlaylist").Arg("data").File = true
	m.Errors.Exact = map[string]int{"SHOW_LOCKED": 6, "KEY_EXPIRED": 70, "42": 6}
	m.Errors.Segment = map[string]int{"NOT_FOUND": 5}
	m.Errors.Prefix = map[string]int{"AUTH": 3, "AUTH_ROLE": 4, "LIMIT.": 7}
	m.Errors.Exits = map[string]string{"70": "key_expired"}
	return nil
}

func paging(m *commandgen.Model) error {
	m.Field("setMuted").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap}
	return errors.Join(
		m.Page(m.Field("stations"), commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset"}),
		m.Page(m.Field("shows"), commandspec.PagingSpec{Style: commandspec.PagingRelay, Limit: "first", Cursor: "after", Items: "nodes"}),
		m.Page(m.Field("episodes"), commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "page", Limit: "perPage", Items: "items", TotalPages: "totalPages"}),
	)
}
