package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandgen"
	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// The harbor's hidden values: a vessel's bridge code, a person's pin and a
// boarding pass's phrase.
const (
	round6Bridge = "willow-bark"
	round6Pin    = "thistle-down"
	round6Pass   = "amber-finch"
)

// round6HarborConfig is the generator config of both apps.
func round6HarborConfig() commandgen.Config {
	return commandgen.Config{
		Naming:  commandgen.Naming{Command: commandgen.GroupVerb()},
		Scalars: map[string]string{"DateTime": commandspec.ArgTime, "Date": commandspec.ArgDate, "JSON": commandspec.ArgJSON, "BigInt": commandspec.ArgInt},
	}
}

// round6HarborScenarios are harbor, the whole desk, and harbor-bench, where
// one setting stands for each finding.
func round6HarborScenarios() []*scenario {
	secrets := map[string]string{"bridge": round6Bridge, "pin": round6Pin, "pass": round6Pass, "door": round6Door}
	desk := &scenario{
		name: "round6-harbor", app: "harbor", cfg: round6HarborConfig(),
		opts: []commandgen.Option{
			commandgen.Filter(func(op *commandgen.Operation) bool { return op.Name != "node" }),
			commandgen.Hook(round6HarborHook),
		},
		flags: map[string]FlagName{
			commandspec.FlagYes: {Everywhere: true}, commandspec.FlagDryRun: {Short: "n"}, commandspec.FlagJQ: {Name: "query"},
		},
		clashPrefix: "run-",
		root: func(root *cobra.Command) {
			root.AddCommand(&cobra.Command{Use: "whoami", Short: "The app's own", RunE: func(c *cobra.Command, _ []string) error {
				_, err := fmt.Fprintln(c.OutOrStdout(), "me")
				return err
			}})
		},
		edit: func(l *commandspec.List) {
			l.Command("vessel delete").Confirm.If = func(vars map[string]any) bool { force, _ := vars["force"].(bool); return force }
			c := l.Command("vessel scrap")
			c.Output.Columns = append(c.Output.Columns, commandspec.ColumnFromFunc("TAGS", func(row map[string]any) string {
				tags, _ := row["tags"].([]any)
				return strings.Repeat("*", len(tags))
			}))
		},
		setup:      round6HarborSetup,
		resolve:    round6HarborResolve,
		inSecrets:  map[string]string{"heron": round6Heron},
		outSecrets: secrets,
		token:      "tok-sentinel-r6h",
		steps:      round6HarborSteps(),
	}
	bench := &scenario{
		name: "round6-harbor-bench", dir: "round6-harbor", app: "harbor", cfg: round6HarborConfig(),
		opts:       []commandgen.Option{commandgen.Hook(round6BenchHook)},
		setup:      round6BenchSetup,
		options:    round6BenchOptions,
		resolve:    round6HarborResolve,
		inSecrets:  map[string]string{"heron": round6Heron},
		outSecrets: secrets,
		token:      "tok-sentinel-r6b",
		probes:     round6HarborProbes(),
		steps:      slices.Concat(round6BenchFindings(), round6BenchRuns(), round6BenchMounts()),
	}
	return []*scenario{desk, bench}
}

func round6HarborHook(m *commandgen.Model) error {
	m.App = commandspec.App{Name: "harbor", Summary: "Harbor desk"}
	m.Groups = map[string][]string{"vessel": {"v", "ship"}}
	m.GroupSummaries = map[string]string{"vessel": "Schiffe: list, read, change"}
	m.Secrets.Fields = []string{"Setting.value", "BoardingPass.phrase", "Asset.bridgeCode", "Person.pin"}
	m.Secrets.When = map[string]string{"Setting.value": "secret"}
	m.Errors.Exact = map[string]int{"vessel.gone": 5, "KEY_EXPIRED": 70}
	m.Errors.Segment = map[string]int{"CONFLICT": 6}
	m.Errors.Prefix = map[string]int{"auth.": 3, "auth.role.": 4}
	m.Errors.Exits = map[string]string{"70": "key_expired", "71": "tide_low"}
	m.Errors.Messages = map[string]string{"KEY_EXPIRED": "Sign in again ({message})"}
	m.Output.Formats = map[string]*commandspec.Format{
		"ids":   {Kind: commandspec.FormatLines, Path: ".id"},
		"card":  {Kind: commandspec.FormatTemplate, Text: "{{range .}}<{{.id}}>\n{{end}}"},
		"shout": {Kind: commandspec.FormatGo},
	}
	m.Values["harbor"] = &commandspec.Value{Flag: commandspec.Ptr("harbor"), Short: "H", Doc: "harbor id", Fallback: &commandspec.Fallback{Query: "{ me { id } }", Pick: ".me.id"}}
	m.Values["slug"] = &commandspec.Value{Flag: commandspec.Ptr("slug"), Doc: "berth slug"}
	m.Arguments = map[string]*commandspec.ListBinding{"berthId": {Resolve: &commandspec.Resolve{
		Uses: []string{"slug"}, Query: "query($slug: String!) { harborBySlug(slug: $slug) { id } }", Pick: ".harborBySlug.id", NotFound: "no berth {slug}",
	}}}
	m.Hooks.Before = []commandspec.HookRef{{Hook: "audit", Commands: []string{"*", "!me get"}}}
	m.Hooks.After = []commandspec.HookRef{{Hook: "stamp", Commands: []string{"vessel *"}}}
	m.Add(&commandspec.Command{
		Name: "vessel board", Kind: commandspec.KindCustom, Summary: "People and vessels", Values: []string{"harbor"},
		Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Positional: []string{"vesselId"}, MoreArgs: true, Flags: map[string]*commandspec.CustomFlag{
			"every": {Type: commandspec.CustomFlagDuration, Doc: "how often"}, "tier": {Type: commandspec.CustomFlagString, Doc: "tier", Choices: []string{"gold", "silver"}, Short: "t"},
			"names": {Type: commandspec.CustomFlagList, Doc: "names"}, "count": {Type: commandspec.CustomFlagInt, Doc: "count", Required: true},
		}},
	})
	return errors.Join(m.FillAll("harborId", "harbor"), round6HarborPages(m, "manifest list"), round6HarborCommands(m))
}

// round6HarborPages switches on the four paging styles.
func round6HarborPages(m *commandgen.Model, manifests string) error {
	m.Field("manifests").Name = manifests
	return errors.Join(
		m.Page(m.Field("vessels"), commandspec.PagingSpec{Style: commandspec.PagingRelay, Max: 2}),
		m.Page(m.Field("berths"), commandspec.PagingSpec{Style: commandspec.PagingOffset}),
		m.Page(m.Field("crew"), commandspec.PagingSpec{Style: commandspec.PagingCursor}),
		m.Page(m.Field("manifests"), commandspec.PagingSpec{Style: commandspec.PagingPage, Page: "pageNo", Limit: "pageSize", TotalPages: ".totalPages", Items: ".rows"}),
	)
}

func round6HarborCommands(m *commandgen.Model) error {
	edit := func(field string, words []string, f func(c *commandspec.Command)) error {
		return m.Edit(field, func(c *commandspec.Command) error {
			f(c)
			if words == nil {
				return nil
			}
			return m.Positional(c, words...)
		})
	}
	return errors.Join(
		// A second name of one word: H13's had two, which cannot run.
		edit("vessel", []string{"id"}, func(c *commandspec.Command) { c.Aliases = []string{"show"} }),
		edit("deleteVessel", []string{"id"}, func(c *commandspec.Command) {
			c.Confirm = &commandspec.Confirm{Message: "Delete {id}?", Match: "id"}
			c.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeWrap}
		}),
		edit("scrapVessels", []string{"ids..."}, func(c *commandspec.Command) {
			c.Name = "vessel scrap"
			c.Confirm = &commandspec.Confirm{Message: "Scrap {ids} because {reason}?"}
			c.Output = &commandspec.CommandOutput{Columns: commandspec.Columns("id", "NAME=.label")}
		}),
		edit("setSetting", []string{"key"}, func(c *commandspec.Command) {
			c.Arg("value").Secret = true
			c.Arg("mode").Bool = &commandspec.BoolMap{Flag: "replace", True: "replace", False: "merge"}
			c.Arg("apply").Invert = &commandspec.Invert{Flag: "preview"}
		}),
		edit("importManifest", []string{"csv"}, func(c *commandspec.Command) { c.Arg("csv").File = true }),
		edit("login", nil, func(c *commandspec.Command) {
			c.Arg("input.knock").Secret = true
			c.Secrets, c.Sensitive = commandspec.SecretsShow, true
		}),
		edit("setPin", nil, func(c *commandspec.Command) { c.Arg("pin").Secret = true }),
		edit("moveVessel", []string{"vesselId"}, func(c *commandspec.Command) {
			a := c.Arg("berthId")
			a.Source, a.HiddenFlag = &commandspec.ArgSource{Resolve: "berthId"}, true
			c.Values = append(c.Values, "slug")
		}),
		edit("voyage", nil, func(c *commandspec.Command) { c.Custom = &commandspec.CustomSpec{Mode: commandspec.ModeReplace} }),
		edit("settings", nil, func(c *commandspec.Command) {
			c.Output = &commandspec.CommandOutput{Default: "env", FormatFlag: "format", FormatShort: "f", Define: map[string]*commandspec.Format{
				"env": {Kind: commandspec.FormatKeyValue, Key: "key", Value: "value"}, "sh": {Kind: commandspec.FormatKeyValue, Key: ".key", Value: ".value", Style: commandspec.KVShell},
			}}
		}),
	)
}

func round6HarborSetup(a *App, r *scenRun) {
	audit := func(word string, show func(h *HookCtx) any) Hook {
		return func(h *HookCtx) error {
			if r.getenv("AUDIT") != "1" {
				return nil
			}
			b, err := json.Marshal(show(h))
			if err == nil {
				_, err = fmt.Fprintln(r.stderr, word, h.Command, string(b))
			}
			return err
		}
	}
	a.Hook("audit", audit("audit", func(h *HookCtx) any { return h.Variables }))
	a.Hook("stamp", audit("stamp", func(h *HookCtx) any { return h.Data }))
	a.Format("shout", func(w io.Writer, d any) error {
		b, err := json.Marshal(d)
		if err == nil {
			_, err = fmt.Fprintf(w, "!!%s\n", b)
		}
		return err
	})
	a.Wrap("vessel delete", func(c *Ctx, next func() (*Result, error)) (*Result, error) {
		if !c.DryRun() {
			_, _ = fmt.Fprintln(c.Stderr, "deleting", c.Args)
		}
		return next()
	})
	a.Handle("voyage get", func(c *Ctx) error {
		res, err := c.Call("voyage get", nil)
		if err != nil || res == nil {
			return err
		}
		return c.Print(res)
	})
	a.Handle("vessel board", func(c *Ctx) error {
		id, source, err := c.Value("harbor")
		if err != nil {
			return err
		}
		return c.Print(map[string]any{
			"args": c.Args, "harbor": id, "src": source, "every": c.Flags.Duration("every").String(), "tier": c.Flags.String("tier"),
			"names": c.Flags.Strings("names"), "count": c.Flags.Int("count"), "now": c.Now().Format(time.RFC3339),
		})
	})
}

// round6HarborPeople and the functions after it are the server's data.
func round6HarborPeople(i int) obj {
	return obj{"__typename": "Person", "id": fmt.Sprint("m", i), "name": fmt.Sprint("Mate ", i), "email": fmt.Sprintf("mate%d@example.com", i), "pin": round6Pin}
}

func round6HarborBerth(i int) obj {
	return obj{"__typename": "Berth", "id": fmt.Sprint("b", i), "number": i, "free": i%2 == 0, "pricePerDay": json.Number(fmt.Sprintf("10.%d0", i)), "grid": []any{[]any{1, 2}}}
}

func round6HarborVessel(id string, i int) obj {
	return obj{
		"__typename": "Vessel", "id": id, "label": fmt.Sprint("Möwe ", i), "bridgeCode": round6Bridge, "state": "MOORED", "lengthM": json.Number("12.50"), "tonnage": json.Number(fmt.Sprintf("900719925474099%d", i)),
		"builtOn": "2020-01-02", "updatedAt": "2026-12-20T10:00:00Z", "captain": round6HarborPeople(i), "berth": round6HarborBerth(i), "tags": []any{"a", "b"}, "meta": obj{"k": i},
	}
}

func round6HarborMany(n int, item func(i int) obj) []any {
	out := make([]any, n)
	for i := range out {
		out[i] = item(i + 1)
	}
	return out
}

// round6HarborLists answers the paged fields: six vessels, five berths,
// people and manifests. Its mode loop repeats a cursor.
func round6HarborLists(c *scenCall) any {
	switch c.Field {
	case "vessels":
		all := round6HarborMany(6, func(i int) obj { return round6HarborVessel(fmt.Sprint("v", i), i) })
		start, _ := strconv.Atoi(strings.TrimPrefix(argStr(c.Args, "after"), "c"))
		items := window(all, start, argInt(c.Args, "first", 3))
		end := fmt.Sprint("c", start+len(items))
		if c.Mode == "loop" && start+len(items) == len(all) {
			end = "c2"
		}
		edges := []any{}
		for _, it := range items {
			edges = append(edges, obj{"cursor": it.(obj)["id"], "node": it})
		}
		return obj{"edges": edges, "totalCount": len(all), "pageInfo": obj{"hasNextPage": c.Mode == "loop" || start+len(items) < len(all), "endCursor": end}}
	case "berths":
		return window(round6HarborMany(5, round6HarborBerth), argInt(c.Args, "offset", 0), argInt(c.Args, "limit", 20))
	case "crew":
		all := round6HarborMany(5, round6HarborPeople)
		start, _ := strconv.Atoi(strings.TrimPrefix(argStr(c.Args, "cursor"), "c"))
		items := window(all, start, argInt(c.Args, "limit", 2))
		var next any
		if start+len(items) < len(all) {
			next = fmt.Sprint("c", start+len(items))
		}
		return obj{"items": items, "nextCursor": next, "total": len(all)}
	}
	all := round6HarborMany(5, func(i int) obj { return obj{"id": fmt.Sprint("f", i), "code": fmt.Sprint("F-", i), "hazardous": false} })
	size, page := argInt(c.Args, "pageSize", 10), argInt(c.Args, "pageNo", 1)
	return obj{"rows": window(all, (page-1)*size, size), "totalPages": (len(all) + size - 1) / size, "page": page}
}

func round6HarborResolve(c *scenCall) any {
	if raw, ok := round6Raw(c); ok {
		return raw
	}
	if mode, code, _ := strings.Cut(c.Mode, " "); mode == "refuse" {
		return scenErr("the harbor says no", code)
	}
	id := argStr(c.Args, "id")
	switch c.Field {
	case "vessels", "berths", "crew", "manifests":
		return round6HarborLists(c)
	case "vessel":
		return round6HarborVessel(id, 1)
	case "createVessel":
		return round6HarborVessel("v7", 7)
	case "asset":
		return round6HarborVessel(id, 1)
	case "moveVessel", "assignCaptain":
		return round6HarborVessel(argStr(c.Args, "vesselId"), 1)
	case "scrapVessels":
		ids, _ := c.Args["ids"].([]any)
		return round6HarborMany(len(ids), func(i int) obj { return round6HarborVessel(fmt.Sprint(ids[i-1]), i) })
	case "deleteVessel", "setPin":
		return true
	case "berth":
		return round6HarborBerth(1)
	case "harborBySlug":
		if argStr(c.Args, "slug") != "north" {
			return nil
		}
		return round6HarborBerth(3)
	case "me":
		return round6HarborPeople(1)
	case "voyage":
		return obj{"id": id, "from": "Kiel", "to": "Oslo", "departsAt": "2026-12-24T08:00:00Z", "vessel": round6HarborVessel("v1", 1), "legs": []any{obj{"order": 1, "port": "Kiel"}}}
	case "settings":
		return []any{obj{"key": "HOST", "value": "h.example.com", "secret": false}, obj{"key": "DOOR", "value": round6Door, "secret": true}}
	case "setSetting":
		return obj{"key": c.Args["key"], "value": round6Door, "secret": true}
	case "boardingPasses":
		return []any{obj{"id": "p1", "name": "gate", "phrase": round6Pass, "createdAt": "2026-12-20T10:00:00Z"}}
	case "login":
		return obj{"id": "p2", "name": "login", "phrase": round6Pass, "createdAt": "2026-12-20T10:00:00Z"}
	case "importManifest", "closeHarbor", "deleteSetting":
		return obj{"ok": true, "id": "r1"}
	case "weather":
		return obj{"tempC": json.Number("4.50"), "wind": 3, "text": "Regen", "at": "2026-12-23T00:00:00Z"}
	case "func":
		return argInt(c.Args, "range", 0)
	case "count":
		return c.Vars["min"]
	case "setMeta":
		return c.Vars["meta"]
	case "case":
		return argStr(c.Args, "case")
	case "ping", "describe", "help", "report":
		return c.Field
	}
	return nil
}
