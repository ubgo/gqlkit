package air_test

import (
	"fmt"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/fake"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// Stream is a show's stream key, which the answers hide.
const (
	Stream = "cedar-lantern"
)

// Resolve is the made-up server: network net1 has 25 shows of four
// genres, 12 stations and 13 episodes.
func Resolve(c *harness.Call) any {
	if raw, ok := harness.RawMode(c); ok {
		return raw
	}
	id := fake.Str(c.Args, "id")
	switch c.Field {
	case "me":
		return harness.Obj{"id": "u7", "name": "Dana", "email": "dana@example.com"}
	case "currentNetwork":
		return harness.Obj{"id": "net1", "name": "North Net"}
	case "network":
		return harness.Obj{"id": id, "name": "Net " + id}
	case "stationBySlug":
		slug := fake.Str(c.Args, "slug")
		if slug != "north" && slug != "south" {
			return nil
		}
		return harness.Obj{"id": "st_" + slug, "slug": slug, "name": "Radio " + slug, "city": "Oslo"}
	case "stations":
		return fake.Window(fake.Many(12, func(i int) any {
			return harness.Obj{"id": fmt.Sprintf("st%d", i-1), "slug": fmt.Sprintf("s%d", i-1), "name": fmt.Sprintf("S %d", i-1), "city": "Oslo"}
		}), fake.Int(c.Args, "offset", 0), fake.Int(c.Args, "limit", 20))
	case "shows":
		return shows(c.Args)
	case "episodes":
		n := fake.Int(c.Args, "perPage", 5)
		rows := fake.Many(13, func(i int) any {
			return harness.Obj{"id": fmt.Sprintf("ep%d", i), "number": i, "title": fmt.Sprintf("Ep %d", i)}
		})
		return harness.Obj{"items": fake.Window(rows, (fake.Int(c.Args, "page", 1)-1)*n, n), "total": 13, "totalPages": (13 + n - 1) / n, "warnings": []any{"slow"}}
	case "show", "updateShow", "copyShow", "hostShow":
		if id == "sh99" {
			return nil
		}
		show := theShow(id, 1)
		if host := fake.Str(c.Args, "hostId"); host != "" {
			show["host"] = harness.Obj{"id": host, "name": "Dana"}
		}
		return show
	case "createShow":
		return theShow("sh26", 26)
	case "deleteShow", "setMuted", "setStreamKey", "linkPartner":
		return true
	case "purgeEpisodes":
		opts, _ := c.Args["opts"].(map[string]any)
		return fake.Int(opts, "days", -1)
	case "setPriorities":
		ids, _ := c.Args["ids"].([]any)
		return fake.Many(len(ids), func(i int) any { return harness.Obj{"id": ids[i-1], "number": i} })
	case "scheduleEpisode":
		return harness.Obj{"ok": true, "episode": harness.Obj{"id": "ep14", "number": 14}, "problems": nil}
	case "importPlaylist":
		return 3
	case "quota":
		return 40
	case "listenerStats":
		return harness.Obj{"total": 5, "peak": 1.5, "byGenre": []any{}}
	}
	return nil
}

func theShow(id string, i int) harness.Obj {
	return harness.Obj{
		"id": id, "title": fmt.Sprintf("Show %d", i), "genre": []string{"NEWS", "JAZZ", "ROCK", "TALK"}[i%4], "minutes": 30 + i,
		"host": nil, "streamKey": Stream, "airsAt": "2026-12-01T10:00:00Z",
	}
}

// shows is a page of the shows; odd ones are of the south station.
func shows(args map[string]any) any {
	var all []any
	for i := range 25 {
		show := theShow(fmt.Sprintf("sh%d", i+1), i+1)
		station := []string{"st_south", "st_north"}[i%2]
		if at := fake.Str(args, "stationId"); at != "" && at != station {
			continue
		}
		if genre := fake.Str(args, "genre"); genre != "" && genre != show["genre"] {
			continue
		}
		all = append(all, show)
	}
	from := 0
	_, _ = fmt.Sscanf(fake.Str(args, "after"), "c%d", &from)
	page := fake.Window(all, from, fake.Int(args, "first", 10))
	end := from + len(page)
	return harness.Obj{"nodes": page, "totalCount": len(all), "pageInfo": harness.Obj{"hasNextPage": end < len(all), "endCursor": fmt.Sprintf("c%d", end)}}
}
