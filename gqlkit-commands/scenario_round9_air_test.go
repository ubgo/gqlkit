package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The words air hides: a show's stream key, and what a person types.
const (
	round9Stream = "cedar-lantern"
	round9Typed  = "maple-river"
)

// round9AirScenarios are air, tester A's main app: two scopes (a network and
// a station by its slug), optional arguments with defaults at every level,
// and three paging styles.
func round9AirScenarios() []*scenario {
	return []*scenario{{
		name: "round9-air", app: "air",
		cfg: round7Config(2, map[string]string{"DateTime": commandspec.ArgTime, "Date": commandspec.ArgDate, "JSON": commandspec.ArgJSON}),
		opts: []commandgen.Option{
			commandgen.Hook(round9AirValues), commandgen.Hook(round9AirNames), commandgen.Hook(round9AirSecrets), commandgen.Hook(round9AirPaging), commandgen.Hook(round9AirCustom),
		},
		options:    round9AirOptions,
		setup:      round9AirSetup,
		resolve:    round9AirResolve,
		inSecrets:  map[string]string{"typed": round9Typed},
		outSecrets: map[string]string{"stream": round9Stream},
		token:      "tok-sentinel-r9a",
		steps:      slices.Concat(round9AirFindings(), round9AirJobs(), round9AirRuns()),
	}}
}

func round9AirValues(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "air", Summary: "Radio networks, stations and shows"}
	m.Values = map[string]*commandspec.Value{
		"network": {Flag: commandspec.Ptr("network"), Short: "w", Doc: "network id (default: the API key's)", Fallback: &commandspec.Fallback{Query: "{ currentNetwork { id } }", Pick: ".currentNetwork.id"}},
		"station": {Flag: commandspec.Ptr("station"), Short: "s", Doc: "station slug"},
		"season":  {Flag: commandspec.Ptr("season"), Default: commandspec.Ptr("2026"), Doc: "season"},
		"me":      {Flag: commandspec.Ptr(""), Doc: "the signed-in user"},
	}
	m.Arguments = map[string]*commandspec.ListBinding{"stationId": {Resolve: &commandspec.Resolve{
		Uses:  []string{"network", "station"},
		Query: "query($network: ID!, $station: String!) { stationBySlug(networkId: $network, slug: $station) { id } }",
		Pick:  ".stationBySlug.id", NotFound: "no station {station} in network {network}",
	}}}
	err := m.FillAll("networkId", "network")
	for _, c := range m.Commands {
		if a := c.Arg("stationId"); a != nil {
			a.Source, a.HiddenFlag = &commandspec.ArgSource{Resolve: "stationId"}, true
		}
	}
	show := m.Field("createShow")
	show.Arg("input.stationId").Source = &commandspec.ArgSource{Resolve: "stationId"}
	show.Arg("input.minutes").Default, show.Arg("input.minutes").SendDefault = 60, true
	return errors.Join(err, m.Fill(m.Field("quota"), "season", "season"), m.Fill(m.Field("hostShow"), "hostId", "me"))
}

func round9AirNames(m *commandgen.Model) error {
	errs := round7Renames(m, map[string]string{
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

func round9AirSecrets(m *commandgen.Model) error {
	m.Secrets.Fields = []string{"Show.streamKey"}
	m.Field("deleteShow").Confirm = &commandspec.Confirm{Message: "Delete show {id} of network {network}?"}
	m.Field("purgeEpisodes").Confirm = &commandspec.Confirm{Message: "Purge episodes older than {days} days of {station}?", When: ".opts.days < 7"}
	m.Field("setStreamKey").Arg("key").Secret = true
	m.Field("linkPartner").Arg("login.password").Secret = true
	m.Field("importPlaylist").Arg("data").File = true
	m.Errors.Exact = map[string]int{"SHOW_LOCKED": 6, "KEY_EXPIRED": 70, "42": 6}
	m.Errors.Segment = map[string]int{"NOT_FOUND": 5}
	m.Errors.Prefix = map[string]int{"AUTH": 3, "AUTH_ROLE": 4, "LIMIT.": 7}
	m.Errors.Exits = map[string]string{"70": "key_expired"}
	m.Errors.Messages = map[string]string{"SHOW_LOCKED": "the show is locked: {message}", "KEY_EXPIRED": "sign in again"}
	return nil
}

func round9AirPaging(m *commandgen.Model) error {
	return errors.Join(
		m.Page(m.Field("stations"), commandspec.PagingSpec{Style: commandspec.PagingOffset}),
		m.Page(m.Field("shows"), commandspec.PagingSpec{Style: commandspec.PagingRelay}),
		m.Page(m.Field("episodes"), commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "page", Limit: "perPage", Items: ".items", TotalPages: ".totalPages"}),
	)
}

func round9AirCustom(m *commandgen.Model) error {
	round8Adds(m, "whereami", "Print the network, station and season and where each came from", commandspec.CustomSpec{}).Values = []string{"network", "station", "season"}
	round8Adds(m, "call", "Call a generated command with JSON variables", commandspec.CustomSpec{Positional: []string{"command", "vars"}, Flags: map[string]*commandspec.CustomFlag{
		"every": {Type: commandspec.CustomFlagBool, Doc: "every page"},
	}}).Values = []string{"network", "station"}
	m.Field("setMuted").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap}
	m.Field("copyShow").Custom = &commandspec.CustomSpec{Mode: commandspec.ModeReplace}
	return nil
}

// round9AirOptions answers values from the environment, and "me" from the
// API.
func round9AirOptions(o *Options, r *scenRun) {
	o.Value = func(ctx context.Context, _ *cobra.Command, name string) (string, bool, error) {
		if name != "me" {
			v, ok := r.env["AIR_"+name]
			return v, ok && (v != "" || name == "station"), nil
		}
		data, err := Query(ctx, "{ me { id } }", nil)
		if err != nil {
			return "", false, err
		}
		var a struct{ Me struct{ ID string } }
		err = json.Unmarshal(data, &a)
		return a.Me.ID, true, err
	}
}

func round9AirSetup(a *App, _ *scenRun) {
	a.Handle("whereami", func(c *Ctx) error {
		out := map[string][]string{}
		for _, name := range []string{"network", "station", "season"} {
			v, source, err := c.Value(name)
			if err != nil {
				return err
			}
			out[name] = []string{v, source}
		}
		return c.Print(out)
	})
	printed := func(c *Ctx, call func(string, map[string]any) (*Result, error), name string, vars map[string]any) error {
		res, err := call(name, vars)
		if err != nil || res == nil {
			return err
		}
		return c.Print(res)
	}
	a.Handle("call", func(c *Ctx) error {
		var vars map[string]any
		if err := json.Unmarshal([]byte(c.Args[1]), &vars); err != nil {
			return err
		}
		if c.Flags.Bool("every") {
			return printed(c, c.CallAll, c.Args[0], vars)
		}
		return printed(c, c.Call, c.Args[0], vars)
	})
	a.Handle("show copy", func(c *Ctx) error { return printed(c, c.Call, "show copy", nil) })
	a.Wrap("station mute", func(_ *Ctx, next func() (*Result, error)) (*Result, error) { return next() })
}

// round9AirResolve is the made-up server: network net1 has 25 shows of four
// genres, 12 stations and 13 episodes.
func round9AirResolve(c *scenCall) any {
	if raw, ok := round6Raw(c); ok {
		return raw
	}
	id := argStr(c.Args, "id")
	switch c.Field {
	case "me":
		return obj{"id": "u7", "name": "Dana", "email": "dana@example.com"}
	case "currentNetwork":
		return obj{"id": "net1", "name": "North Net"}
	case "network":
		return obj{"id": id, "name": "Net " + id}
	case "stationBySlug":
		slug := argStr(c.Args, "slug")
		if slug != "north" && slug != "south" {
			return nil
		}
		return obj{"id": "st_" + slug, "slug": slug, "name": "Radio " + slug, "city": "Oslo"}
	case "stations":
		return window(round9Rows(12, func(i int) any {
			return obj{"id": fmt.Sprintf("st%d", i-1), "slug": fmt.Sprintf("s%d", i-1), "name": fmt.Sprintf("S %d", i-1), "city": "Oslo"}
		}), argInt(c.Args, "offset", 0), argInt(c.Args, "limit", 20))
	case "shows":
		return round9Shows(c.Args)
	case "episodes":
		n := argInt(c.Args, "perPage", 5)
		rows := round9Rows(13, func(i int) any {
			return obj{"id": fmt.Sprintf("ep%d", i), "number": i, "title": fmt.Sprintf("Ep %d", i)}
		})
		return obj{"items": window(rows, (argInt(c.Args, "page", 1)-1)*n, n), "total": 13, "totalPages": (13 + n - 1) / n, "warnings": []any{"slow"}}
	case "show", "updateShow", "copyShow", "hostShow":
		if id == "sh99" {
			return nil
		}
		show := round9Show(id, 1)
		if host := argStr(c.Args, "hostId"); host != "" {
			show["host"] = obj{"id": host, "name": "Dana"}
		}
		return show
	case "createShow":
		return round9Show("sh26", 26)
	case "deleteShow", "setMuted", "setStreamKey", "linkPartner":
		return true
	case "purgeEpisodes":
		opts, _ := c.Args["opts"].(map[string]any)
		return argInt(opts, "days", -1)
	case "setPriorities":
		ids, _ := c.Args["ids"].([]any)
		return round9Rows(len(ids), func(i int) any { return obj{"id": ids[i-1], "number": i} })
	case "scheduleEpisode":
		return obj{"ok": true, "episode": obj{"id": "ep14", "number": 14}, "problems": nil}
	case "importPlaylist":
		return 3
	case "quota":
		return 40
	case "listenerStats":
		return obj{"total": 5, "peak": 1.5, "byGenre": []any{}}
	}
	return nil
}

// round9Rows are n rows, counted from 1.
func round9Rows(n int, row func(i int) any) []any {
	rows := make([]any, n)
	for i := range rows {
		rows[i] = row(i + 1)
	}
	return rows
}

func round9Show(id string, i int) obj {
	return obj{
		"id": id, "title": fmt.Sprintf("Show %d", i), "genre": []string{"NEWS", "JAZZ", "ROCK", "TALK"}[i%4], "minutes": 30 + i,
		"host": nil, "streamKey": round9Stream, "airsAt": "2026-12-01T10:00:00Z",
	}
}

// round9Shows is a page of the shows; odd ones are of the south station.
func round9Shows(args map[string]any) any {
	var all []any
	for i := range 25 {
		show := round9Show(fmt.Sprintf("sh%d", i+1), i+1)
		station := []string{"st_south", "st_north"}[i%2]
		if at := argStr(args, "stationId"); at != "" && at != station {
			continue
		}
		if genre := argStr(args, "genre"); genre != "" && genre != show["genre"] {
			continue
		}
		all = append(all, show)
	}
	from := 0
	_, _ = fmt.Sscanf(argStr(args, "after"), "c%d", &from)
	page := window(all, from, argInt(args, "first", 10))
	end := from + len(page)
	return obj{"nodes": page, "totalCount": len(all), "pageInfo": obj{"hasNextPage": end < len(all), "endCursor": fmt.Sprintf("c%d", end)}}
}
